// Command rawconv-cli converts ProRes RAW clips to CinemaDNG or to smaller
// ProRes RAW, and CinemaDNG clips to ProRes RAW, from the terminal.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"time"

	"rawconv/internal/cdng"
	"rawconv/internal/convert"
	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/transrate"
	"rawconv/internal/version"
)

// Exit codes.
const (
	exitConversionFailed = 1
	exitBadUsage         = 2
)

const (
	usageLine = "usage: rawconv-cli [flags] clip [clip2 ...]\n\nA clip is a ProRes RAW movie or, with -format prores-raw, a folder of CinemaDNG frames."
	// progressInterval limits how often the progress line is redrawn.
	progressInterval = 500 * time.Millisecond
	// progressLineFormat redraws the line in place; the trailing spaces
	// clear what a longer previous line left behind.
	progressLineFormat = "\r  %s    "
	doneFormat         = "done: %d frames -> %s (%s, %.1f fps)\n"
	passthroughFormat  = "passthrough: every coefficient of %d tiles is unchanged; %d tiles are the same byte for byte\n"
)

// Flags that belong to one output format.
const (
	formatFlag      = "format"
	ratioFlag       = "target-ratio"
	sizeFlag        = "target-size"
	profileFlag     = "profile"
	psyFlag         = "psy-rd"
	noiseFlag       = "noise-aware"
	compressionFlag = "compression"
	exposureFlag    = "exposure"
	firstFlag       = "first"
	framesFlag      = "frames"
	cropFlag        = "crop"
	audioFlag       = "audio"
)

// defaultRatio is the target of ProRes RAW output when none is given.
const defaultRatio = 0.5

// settings are the parsed flags.
type settings struct {
	showVersion, passthrough bool
	options                  convert.Options
	clips                    []string
}

func main() {
	s, err := parseFlags(flag.CommandLine, os.Args[1:])
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(exitBadUsage)
	}
	if s.showVersion {
		fmt.Println("rawconv-cli", version.Version)
		return
	}
	if len(s.clips) == 0 {
		flag.Usage()
		os.Exit(exitBadUsage)
	}
	if !run(s) {
		os.Exit(exitConversionFailed)
	}
}

// parseFlags reads args. fs exits by itself on a flag it does not know when
// it is flag.CommandLine.
func parseFlags(fs *flag.FlagSet, args []string) (settings, error) {
	var s settings
	o := &s.options
	fs.BoolVar(&s.showVersion, "version", false, "print the version and exit")
	fs.StringVar(&o.OutDir, "o", ".", "output directory")
	fs.IntVar(&o.Workers, "j", 0, "parallel workers (0 = auto)")
	fs.BoolVar(&o.Force, "force", false, "convert again even if the clip is already converted with the same settings")
	format := fs.String(formatFlag, convert.FormatCinemaDNG.String(), "output format: dng (CinemaDNG) or prores-raw (the same clip, smaller)")

	fs.BoolVar(&o.Audio, audioFlag, true, "extract audio to WAV (dng only; prores-raw always keeps the audio)")
	fs.IntVar(&o.Range.First, firstFlag, 0, "leave out the first N frames")
	fs.IntVar(&o.Range.Count, framesFlag, 0, "convert only N frames, 0 = all that are left")
	crop := fs.String(cropFlag, "", "keep a part of the picture: an aspect ratio such as 16:9, or WxH+X+Y in sensels; cut along the tiles of the clip")
	compression := fs.String(compressionFlag, dng.LosslessJPEG12.String(),
		"DNG compression: none, lossless (16-bit lossless JPEG), 12bit (visually lossless), 3:1, 5:1, 8:1, or resolve-3:1 ... resolve-16:1 (lossy DCT, DaVinci Resolve only)")
	fs.Float64Var(&o.ExposureOffset, exposureFlag, 0, fmt.Sprintf("make clips brighter (+) or darker (-) than the automatic exposure, in stops, -%d to %d (dng only)", convert.MaxExposureOffset, convert.MaxExposureOffset))

	ratio := fs.Float64(ratioFlag, defaultRatio, "size of each clip as a part of the source, over 0 and up to 1 (prores-raw only)")
	size := fs.String(sizeFlag, "", "size of each clip, such as 30G or 800M (prores-raw only)")
	profile := fs.String(profileFlag, "", "standard: the usual bitrate of ProRes RAW that is not HQ; lossless: copy the frames, for -first, -frames and -crop (prores-raw only)")
	fs.IntVar(&o.Texture, psyFlag, 0, "strength in percent, 0 to 200, 100 being the usual: spend more of the size on texture and grain that would vanish (prores-raw, or a resolve-* compression)")
	fs.IntVar(&o.Noise, noiseFlag, 0, "strength in percent, 0 to 100, 100 being the usual: spend less of the size on what the sensor's noise hides (dng with 12bit or a ratio, or CinemaDNG clips to prores-raw)")
	fs.BoolVar(&s.passthrough, "passthrough-test", false, "write nothing; check that the ProRes RAW transcoder reproduces every coefficient of the clips")
	fs.Usage = func() {
		fmt.Fprintln(fs.Output(), usageLine)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return s, err
	}
	s.clips = fs.Args()

	var err error
	if o.Compression, err = dng.ParseCompression(*compression); err != nil {
		return s, err
	}
	if o.Format, err = convert.ParseFormat(*format); err != nil {
		return s, err
	}
	if *crop != "" {
		if o.Crop, err = convert.ParseCrop(*crop); err != nil {
			return s, err
		}
	}
	given := map[string]bool{}
	fs.Visit(func(f *flag.Flag) { given[f.Name] = true })
	if err := checkFormatFlags(o.Format, given); err != nil {
		return s, err
	}
	if o.Format == convert.FormatProResRAW {
		if o.Target, err = target(given, *ratio, *size, *profile); err != nil {
			return s, err
		}
	}
	return s, o.Validate()
}

// checkFormatFlags refuses flags that the format would ignore.
func checkFormatFlags(f convert.Format, given map[string]bool) error {
	wrong := []string{ratioFlag, sizeFlag, profileFlag}
	other := convert.FormatProResRAW
	if f == convert.FormatProResRAW {
		wrong = []string{compressionFlag, exposureFlag, audioFlag}
		other = convert.FormatCinemaDNG
	}
	for _, name := range wrong {
		if given[name] {
			return fmt.Errorf("-%s only works with -%s %s", name, formatFlag, other)
		}
	}
	return nil
}

// target is the size asked for by the one target flag that was given.
func target(given map[string]bool, ratio float64, size, profile string) (transrate.Target, error) {
	count := 0
	for _, name := range []string{ratioFlag, sizeFlag, profileFlag} {
		if given[name] {
			count++
		}
	}
	switch {
	case count > 1:
		return transrate.Target{}, fmt.Errorf("use only one of -%s, -%s and -%s", ratioFlag, sizeFlag, profileFlag)
	case given[sizeFlag]:
		return transrate.ParseSize(size)
	case given[profileFlag]:
		switch profile {
		case transrate.StandardName:
			return transrate.Standard(), nil
		case transrate.LosslessName:
			return transrate.Lossless(), nil
		}
		return transrate.Target{}, fmt.Errorf("unknown profile %q; there are %s and %s", profile, transrate.StandardName, transrate.LosslessName)
	default:
		return transrate.Ratio(ratio)
	}
}

// run handles every clip and reports whether all of them worked.
func run(s settings) bool {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	work := passthrough
	if !s.passthrough {
		tools, err := ffmpeg.Find(ctx)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return false
		}
		fmt.Println("using", tools.FFmpeg, "-", tools.Version)
		work = func(ctx context.Context, clip string, opt convert.Options) error {
			return convertClip(ctx, tools, clip, opt)
		}
	}
	var failed []error
	for _, clip := range s.clips {
		opt := s.options
		p := &progressLine{start: time.Now()}
		opt.Log, opt.Progress = p.log, p.update
		if err := work(ctx, clip, opt); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", clip, err)
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...) == nil
}

func convertClip(ctx context.Context, tools ffmpeg.Tools, clip string, opt convert.Options) error {
	start := time.Now()
	res, err := convert.Convert(ctx, cdng.Source{Movies: tools}, clip, opt)
	fmt.Println()
	if err != nil || res.Skipped { // Convert has logged that it skipped
		return err
	}
	elapsed := time.Since(start)
	fmt.Printf(doneFormat, res.Frames, res.OutDir, convert.FormatDuration(elapsed), float64(res.Frames)/elapsed.Seconds())
	return nil
}

func passthrough(ctx context.Context, clip string, opt convert.Options) error {
	fmt.Println(clip)
	p, err := convert.CheckPassthrough(ctx, clip, opt)
	fmt.Println()
	if err != nil {
		return err
	}
	fmt.Printf(passthroughFormat, p.Tiles, p.SameBytes)
	return nil
}

// progressLine shows the progress of a clip on one line, redrawn in place,
// with log lines above it.
type progressLine struct {
	start, last time.Time
	// drawn: the cursor is at the end of the line.
	drawn bool
}

func (p *progressLine) update(done, total int) {
	if time.Since(p.last) > progressInterval || done == total {
		p.last, p.drawn = time.Now(), true
		fmt.Printf(progressLineFormat, convert.Progress{Done: done, Total: total, Elapsed: time.Since(p.start)})
	}
}

func (p *progressLine) log(line string) {
	if p.drawn {
		fmt.Println()
		p.drawn = false
	}
	fmt.Println(line)
}
