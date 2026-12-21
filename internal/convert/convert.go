// Package convert turns a ProRes RAW clip into a CinemaDNG sequence, or into
// a smaller ProRes RAW clip (recompress.go).
package convert

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rawconv/internal/color"
	"rawconv/internal/disk"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/prr"
	"rawconv/internal/transrate"
)

// outDirPerm is the permission of the created output folder.
const outDirPerm = 0o755

// bytesPerSensel is the size of a bayer_rggb16le sample.
const bytesPerSensel = 2

// Options controls a conversion.
type Options struct {
	OutDir string
	// Format is what to write. Audio, Compression and ExposureOffset are for
	// CinemaDNG only.
	Format Format
	// Target is the size to aim at with FormatProResRAW.
	Target transrate.Target
	// Texture (psy-RD) and Noise (Poisson-Gaussian noise model) say what to
	// spend the size on, in percent of their usual strength: 0 is off, the
	// most are MaxTexture and MaxNoise. TextureApplies and NoiseApplies tell
	// where they have an effect.
	Texture, Noise int
	// Range is the part of the clip to convert, Crop the part of the
	// picture.
	Range media.Range
	Crop  Crop

	Audio   bool
	Workers int // parallel DNG writers, or tiles worked on; 0 = auto
	// Compression selects how DNG frames are stored.
	Compression dng.Compression
	// ExposureOffset is the user's own correction in stops, added to the
	// automatic exposure; see MaxExposureOffset.
	ExposureOffset float64
	// Force converts again even when the same conversion is already
	// finished (FinishedFrames); without it the clip is skipped.
	Force    bool
	Progress func(done, total int)
	Log      func(string)
}

// The strengths of Options.Texture and Noise, in percent.
const (
	UsualStrength = 100
	MaxTexture    = 200
	MaxNoise      = 100
)

// Errors that tell why a conversion failed, for errors.Is.
var (
	// ErrNotProResRAW: the clip has another codec.
	ErrNotProResRAW = errors.New("not ProRes RAW")
	// ErrDecode: the frame stream ended early.
	ErrDecode = errors.New("decoding frame")
)

// Result summarises a conversion. After an error it holds what was known
// by then.
type Result struct {
	// Probe and Camera describe the clip.
	Probe  media.Probe
	Camera CameraInfo
	OutDir string
	Frames int
	// Skipped: the output was already there, nothing was converted and
	// Color and Header are empty.
	Skipped bool
	Color   color.Info
	Header  prr.Header
}

func (o Options) logf(format string, a ...any) {
	if o.Log != nil {
		o.Log(fmt.Sprintf(format, a...))
	}
}

// Separators in output names: "<clip>_<compression>", with a ratio's ":"
// spelled "to" because macOS Finder shows ":" as "/" and Windows forbids it.
const (
	nameSeparator      = "_"
	ratioSeparator     = ":"
	pathRatioSeparator = "to"
)

// OutputName is the name of the folder, frames and WAV made from input
// with compression c: "clip_12bit", "clip_3to1". Keeping the compression in
// the frame names too keeps versions of one clip apart in Resolve's bins.
func OutputName(input string, c dng.Compression) string {
	return clipName(input) + nameSeparator + strings.ReplaceAll(c.String(), ratioSeparator, pathRatioSeparator)
}

// Convert converts input into its own folder inside opt.OutDir.
func Convert(ctx context.Context, src media.Source, input string, opt Options) (Result, error) {
	var res Result
	if err := opt.Validate(); err != nil {
		return res, err
	}
	probe, err := src.ProbeFile(ctx, input)
	if err != nil {
		return res, err
	}
	camera := cameraInfoFromProbe(probe)
	res.Probe, res.Camera = probe, camera
	if err := opt.Format.Accepts(probe); err != nil {
		return res, fmt.Errorf("%s: %w", filepath.Base(input), err)
	}
	part, ok := opt.Range.Of(probe.Frames)
	if !ok {
		return res, fmt.Errorf("%s: %w: it has %d frames", filepath.Base(input), errOutside, probe.Frames)
	}
	opt.Range = part
	base := opt.outputName(input)
	outDir := filepath.Join(opt.OutDir, base)
	if !opt.Force {
		if n := FinishedFrames(input, probe, opt); n > 0 {
			opt.logf("%s: already converted with these settings, skipped", filepath.Base(input))
			res.OutDir, res.Frames, res.Skipped = outDir, n, true
			return res, nil
		}
	}
	if err := os.MkdirAll(outDir, outDirPerm); err != nil {
		return res, fmt.Errorf("create output folder: %w", err)
	}
	res.OutDir = outDir
	if err := writeMetadata(outDir, input, probe, nil); err != nil {
		return res, fmt.Errorf("write metadata: %w", err)
	}
	opt.logf("%s", camera.Summary())
	if opt.Format == FormatProResRAW {
		err = recompress(ctx, input, opt, &res)
	} else {
		err = writeSequence(ctx, src, input, opt, &res)
	}
	return res, err
}

// warnIfFull logs a warning when the output disk has less room than size.
func (o Options) warnIfFull(size int64) {
	free, err := disk.Free(o.OutDir)
	if err != nil {
		o.logf("warning: %v", err) // the conversion may still fit
		return
	}
	if size > free {
		o.logf("warning: the output disk has only %s free", FormatSize(free))
	}
}
