// Package gui is the desktop app's window, built with Fyne. It holds no
// format or pipeline logic: that is in internal/convert.
package gui

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/cdng"
	"rawconv/internal/convert"
	"rawconv/internal/disk"
	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/gui/native"
	"rawconv/internal/media"
	"rawconv/internal/telemetry"
	"rawconv/internal/transrate"
	"rawconv/internal/version"
)

// Preference keys.
const (
	prefCompression = "compression" // the chosen dng.Compression, as its String
	prefOutDir      = "outDir"
	prefFormat      = "format" // the chosen convert.Format, as its String
	prefTarget      = "target" // the size field, as typed
	prefKeepTexture = "keepTexture"
	prefNoiseAware  = "noiseAware"
	prefTexture     = "textureStrength" // in percent, like prefNoise
	prefNoise       = "noiseStrength"
	prefCrop        = "crop"       // the chosen convert.Crop, as its String
	prefStatistics  = "statistics" // statisticsOn, statisticsOff, or "" before the user has answered
	prefListWidth   = "listWidth"
	prefLogHeight   = "logHeight"
)

// Window and widget sizes.
const (
	// windowWidth and windowHeight are for systems where native.FillScreen does
	// nothing.
	windowWidth  = 1280
	windowHeight = 800
	// listWidth and logHeight are the sizes before the user drags them.
	listWidth = 300
	logHeight = 190
	// settingsWidth has room for the widest settings of any format, so the
	// column keeps its width when the format changes.
	settingsWidth   = 340
	logRowsVisible  = 3
	totalBarHeight  = 6
	percent         = 100
	progressRefresh = 200 * time.Millisecond
)

// UI text.
const (
	appID               = "com.rawconv.app" // must match ID in FyneApp.toml
	windowTitleFormat   = "ProRes Raw to DNG Converter %s"
	lookingForFFmpeg    = "Looking for ffmpeg…"
	dropHint            = "Drop ProRes RAW clips, CinemaDNG folders or whole cards here"
	addClipsLabel       = "Clips…"
	addFolderLabel      = "Folder…"
	removeLabel         = "Remove"
	clearLabel          = "Clear"
	chooseLabel         = "Choose…"
	openLabel           = "Open"
	outputLabel         = "Save to"
	audioLabel          = "Extract audio (WAV)"
	compressionLabel    = "Compression"
	exposureLabel       = "Exposure"
	formatLabel         = "Convert to"
	targetLabel         = "Size of each clip"
	targetHint          = "50% or 30 GB"
	keepTextureLabel    = "Preserve texture (psy-RD)"
	noiseAwareLabel     = "Noise-aware (Poisson-Gauss)"
	cropLabel           = "Crop"
	cropNone            = "Whole picture"
	targetErrorTitle    = "Size of each clip"
	targetErrorFormat   = "%v.\n\nType a part of the source, such as 50%%, a size, such as 30 GB, standard for the usual bitrate of ProRes RAW that is not HQ, or lossless to copy the frames as they are."
	exposureAuto        = "Automatic"
	exposureOneFormat   = "%+.0f stop"
	exposureFormat      = "%+.0f stops"
	convertLabel        = "Convert"
	cancelLabel         = "Cancel"
	noOutputTitle       = "Output"
	noOutputMessage     = "Choose an output folder first."
	defaultOutSubdir    = "CinemaDNG"
	moviesDir           = "Movies"
	appleDoublePrefix   = "._" // macOS resource-fork files next to clips on non-HFS volumes
	statusQueued        = "queued"
	statusConverting    = "converting…"
	statusDone          = "done"
	statusCancelled     = "cancelled"
	statusError         = "error"
	clipFailedFormat    = statusError + ": %v"
	clipDoneFormat      = "✓ %s → %s (%d frames in %s, %.1f fps)"
	clipErrorFormat     = "ERROR %s: %v"
	statusWrongFormat   = "choose ProRes RAW to convert it"
	statusSkipped       = "already converted"
	finishedFormat      = "finished: %d of %d clips converted in %s"
	skippedFormat       = ", %d already done"
	notifyTitle         = "Conversion finished"
	notifyFormat        = "%d of %d clips ready"
	noFolderFormat      = "%s does not exist yet. It is created by the first conversion."
	spaceTitle          = "Not enough space"
	spaceFormat         = "The clips need about %s, but the output disk has only %s free.\n\nConvert anyway?"
	estimateFormat      = "%s → ≈ %s\n%d %s"
	estimateMeasuring   = "Measuring the size…"
	unmeasuredFormat    = " (+%d not measured yet)"
	clipWord            = "clip"
	clipsWord           = "clips"
	probeErrorFormat    = "cannot read %s: %v"
	ffmpegFoundFormat   = "ffmpeg: %s  (%s)"
	ffmpegMissingIcon   = "⚠ "
	readyStatus         = "Ready"
	overallFormat       = "%.0f%% · clip %d of %d · %s"
	rowSizeFormat       = "%s → ≈ %s"
	rowResolutionFormat = "%d×%d"
	rowRateFormat       = " · %.4g fps"
	rowSeparator        = " · "
	rowPartFormat       = " · %d of %d frames"
)

// clipExtensions are the containers ProRes RAW is recorded in.
var clipExtensions = []string{".mov", ".mp4"}

// targetPresets are the sizes offered for ProRes RAW; any other can be typed.
var targetPresets = []string{"70%", defaultTarget, "35%", transrate.StandardName, transrate.LosslessName}

const defaultTarget = "50%"

func formatLabels() []string {
	labels := make([]string, len(convert.Formats))
	for i, f := range convert.Formats {
		labels[i] = f.Label()
	}
	return labels
}

// formatByLabel maps a select label back to its format; unknown labels are
// CinemaDNG.
func formatByLabel(label string) convert.Format {
	for _, f := range convert.Formats {
		if f.Label() == label {
			return f
		}
	}
	return convert.FormatCinemaDNG
}

func compressionLabels() []string {
	labels := make([]string, len(dng.Compressions))
	for i, c := range dng.Compressions {
		labels[i] = c.Label()
	}
	return labels
}

// exposureStops are the corrections the exposure menu offers, in its order;
// 0 is automatic.
var exposureStops = []float64{0, 1, 2, 3, 4, -1, -2, -3, -4}

func exposureLabels() []string {
	labels := make([]string, len(exposureStops))
	for i, stops := range exposureStops {
		labels[i] = exposureText(stops)
	}
	return labels
}

func exposureText(stops float64) string {
	switch stops {
	case 0:
		return exposureAuto
	case 1, -1:
		return fmt.Sprintf(exposureOneFormat, stops)
	default:
		return fmt.Sprintf(exposureFormat, stops)
	}
}

// exposureByLabel maps a select label back to its stops; unknown labels are
// automatic.
func exposureByLabel(label string) float64 {
	for _, stops := range exposureStops {
		if exposureText(stops) == label {
			return stops
		}
	}
	return 0
}

// compressionByLabel maps a select label back to its mode; unknown labels
// fall back to the default.
func compressionByLabel(label string) dng.Compression {
	for _, c := range dng.Compressions {
		if c.Label() == label {
			return c
		}
	}
	return dng.LosslessJPEG12
}

type clip struct {
	path     string
	status   string
	progress float64
	// converting is whether the clip is being converted now.
	converting bool
	// probe is filled in the background once ffmpeg is found, for the size
	// estimate; nil until then or when the clip cannot be read.
	probe *media.Probe
	// sourceSize is the size of the file, known once probe is.
	sourceSize int64
	// part is what to convert of the clip.
	part media.Range
	// frameBytes is the size of a CinemaDNG frame per setting, measured in
	// the background by measureSizes; 0 when it could not be measured.
	frameBytes map[dngSetting]int64
}

// dngSetting is what the size of a CinemaDNG frame depends on.
type dngSetting struct {
	compression    dng.Compression
	texture, noise int // in percent
}

func newDNGSetting(o convert.Options) dngSetting {
	return dngSetting{o.Compression, o.Texture, o.Noise}
}

// options are those of a conversion with s.
func (s dngSetting) options() convert.Options {
	return convert.Options{Compression: s.compression, Texture: s.texture, Noise: s.noise}
}

type ui struct {
	app   fyne.App
	win   fyne.Window
	mu    sync.Mutex
	clips []*clip
	list  *clipList
	// selected is the clip in the preview, or nil.
	selected *clip
	// hint invites dropping clips; it shows only while the list is empty,
	// since the list's rows do not cover it.
	hint   *widget.Label
	outDir *widget.Entry
	// format offers convert.Formats by Label. Below it show either
	// dngSettings or rawSettings.
	format                   *widget.RadioGroup
	dngSettings, rawSettings *fyne.Container
	// settings is the column that holds all of them.
	settings *fyne.Container
	// target is the size to make ProRes RAW clips, as transrate.ParseTarget
	// reads it.
	target *widget.SelectEntry
	// keepTexture and noiseAware are the options of the same name. They are
	// disabled, and do not count, where they would change nothing.
	keepTexture, noiseAware *strengthControl
	audio                   *widget.Check
	// compression offers dng.Compressions by Label; the choice persists
	// under prefCompression as the mode's String.
	compression *widget.Select
	// crop offers convert.Crops by String, after cropNone.
	crop *widget.Select
	// exposure offers exposureStops, added to the automatic exposure of
	// every clip. The choice is not remembered: it suits the clips at hand
	// and would spoil the next ones unnoticed.
	exposure *widget.Select
	// estimate shows the expected size of the whole list in the chosen
	// compression.
	estimate     *widget.Label
	start        *widget.Button
	cancel       *widget.Button
	addBtn       *widget.Button
	addFolderBtn *widget.Button
	removeBtn    *widget.Button
	clearBtn     *widget.Button
	// listSplit and logSplit hold the sizes the user gives the list and the
	// log.
	listSplit, logSplit *keptSplit
	// picker is the open file dialog, or nil.
	picker *dialog.FileDialog
	// pickerOverlay is what the canvas shows for picker.
	pickerOverlay fyne.CanvasObject
	total         *widget.ProgressBar
	logBox        *widget.Entry
	status        *widget.Label

	tools   ffmpeg.Tools
	toolErr error
	// busy is whether a conversion is running.
	busy bool
	// stopMeasuring ends the running measureSizes, or is nil; measuring lets
	// one run at a time.
	stopMeasuring context.CancelFunc
	measuring     sync.Mutex
	// preview shows the selected clip.
	preview *previewPane
	stop    context.CancelFunc

	// statistics sends usage events, if the user agreed (statistics.go);
	// sending counts those on their way.
	statistics     telemetry.Client
	sending        sync.WaitGroup
	statisticsItem *fyne.MenuItem
}

// Run shows the window and returns when it closes.
func Run() {
	a := app.NewWithID(appID)
	u := &ui{app: a, win: a.NewWindow(fmt.Sprintf(windowTitleFormat, version.Version)), statistics: telemetry.New()}
	u.build()
	u.win.Resize(fyne.NewSize(windowWidth, windowHeight))
	go u.detectFFmpeg()
	a.Lifecycle().SetOnStarted(func() {
		native.FillScreen(u.win)
		native.WatchPinch(u.preview.view.pinched)
		native.WatchEscape(u.win, u.escapePicker)
		u.askStatistics()
	})
	a.Lifecycle().SetOnStopped(u.saveLayout)
	u.win.ShowAndRun()
	u.sending.Wait() // at most telemetry.SendTimeout
}

// selectedFormat is CinemaDNG while the window is still being built.
func (u *ui) selectedFormat() convert.Format {
	if u.format == nil {
		return convert.FormatCinemaDNG
	}
	return formatByLabel(u.format.Selected)
}

// syncPreview passes the menus' choices on to the preview.
func (u *ui) syncPreview() { u.preview.follow() }

// openOutDir shows the output folder in the system's file manager.
func (u *ui) openOutDir() {
	dir := strings.TrimSpace(u.outDir.Text)
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		dialog.ShowInformation(noOutputTitle, fmt.Sprintf(noFolderFormat, dir), u.win)
		return
	}
	link, err := fileURL(dir)
	if err == nil {
		err = u.app.OpenURL(link)
	}
	if err != nil {
		u.logf("open %s: %v", dir, err)
	}
}

// fileURL is the file:// address of path. A Windows path starts with a
// drive letter, which needs a slash before it.
func fileURL(path string) (*url.URL, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	slashed := filepath.ToSlash(abs)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	return &url.URL{Scheme: "file", Path: slashed}, nil
}

// defaultOutDir is ~/Movies/CinemaDNG, or CinemaDNG in the working
// directory when the home directory is unknown.
func defaultOutDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return defaultOutSubdir
	}
	return filepath.Join(home, moviesDir, defaultOutSubdir)
}

func (u *ui) logf(format string, a ...any) {
	line := fmt.Sprintf(format, a...)
	fyne.Do(func() {
		u.logBox.Append(line + "\n")
		u.logBox.CursorRow = strings.Count(u.logBox.Text, "\n")
	})
}

// source reads the clips of the list.
func (u *ui) source() media.Source { return cdng.Source{Movies: u.tools} }

func (u *ui) detectFFmpeg() {
	t, err := ffmpeg.Find(context.Background())
	fyne.Do(func() {
		u.tools, u.toolErr = t, err
		if err != nil {
			u.status.SetText(ffmpegMissingIcon + err.Error())
			return
		}
		u.status.SetText(readyStatus)
		u.logf(ffmpegFoundFormat, t.FFmpeg, t.Version)
		u.start.Enable()
		u.probeClips()
		if u.selected != nil {
			u.preview.open(u.selected.path)
		}
	})
}

// run converts the whole list, after asking when the disk looks too small.
// Clips already converted with the same settings are skipped by Convert; to
// redo one, its output folder is deleted, so the app has no setting for
// Options.Force.
func (u *ui) run() {
	out := strings.TrimSpace(u.outDir.Text)
	if out == "" {
		dialog.ShowInformation(noOutputTitle, noOutputMessage, u.win)
		return
	}
	u.mu.Lock()
	queue := slices.Clone(u.clips)
	u.mu.Unlock()
	if len(queue) == 0 {
		return
	}
	opt, err := u.options(out)
	if err != nil {
		dialog.ShowInformation(targetErrorTitle, fmt.Sprintf(targetErrorFormat, err), u.win)
		return
	}
	need := u.spaceNeeded(queue, opt)
	free, err := disk.Free(out)
	if err != nil {
		u.logf("%v", err) // not knowing is no reason to refuse
	}
	if err != nil || need <= free {
		u.convertAll(queue, opt)
		return
	}
	message := fmt.Sprintf(spaceFormat, convert.FormatSize(need), convert.FormatSize(free))
	dialog.ShowConfirm(spaceTitle, message, func(anyway bool) {
		if anyway {
			u.convertAll(queue, opt)
		}
	}, u.win)
}

// options are the chosen settings for converting into out. The error is
// about the size typed for ProRes RAW.
func (u *ui) options(out string) (convert.Options, error) {
	opt := convert.Options{OutDir: out, Format: u.selectedFormat(), Log: func(s string) { u.logf("%s", s) }}
	opt.Texture, opt.Noise = u.keepTexture.percent(), u.noiseAware.percent()
	opt.Crop = u.selectedCrop()
	if opt.Format == convert.FormatProResRAW {
		var err error
		opt.Target, err = transrate.ParseTarget(u.target.Text)
		return opt, err
	}
	opt.Audio, opt.Compression = u.audio.Checked, compressionByLabel(u.compression.Selected)
	opt.ExposureOffset = exposureByLabel(u.exposure.Selected)
	return opt, nil
}

// selectedCrop is the chosen part of the picture.
func (u *ui) selectedCrop() convert.Crop {
	crop, err := convert.ParseCrop(u.crop.Selected)
	if err != nil {
		return convert.Crop{} // cropNone
	}
	return crop
}

// spaceNeeded is about how much converting queue will write. Clips that
// are finished or not measured yet are left out.
func (u *ui) spaceNeeded(queue []*clip, opt convert.Options) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	var need int64
	for _, c := range queue {
		opt.Range = c.part
		if c.probe == nil || convert.FinishedFrames(c.path, *c.probe, opt) > 0 {
			continue
		}
		if opt.Format == convert.FormatProResRAW {
			need += convert.EstimateProResRAW(*c.probe, c.sourceSize, opt)
			continue
		}
		frameBytes := c.frameBytes[newDNGSetting(opt)]
		if frameBytes == 0 {
			frameBytes = opt.Compression.EstimatedFrameBytes(c.probe.Width, c.probe.Height)
		}
		need += convert.EstimateSize(*c.probe, frameBytes, opt)
	}
	return need
}

// convertAll converts queue in the background. Call it on the UI thread.
func (u *ui) convertAll(queue []*clip, opt convert.Options) {
	u.mu.Lock()
	for _, c := range queue {
		c.status, c.progress = statusQueued, 0
	}
	u.mu.Unlock()
	u.list.Refresh()
	ctx, cancel := context.WithCancel(context.Background())
	u.stop = cancel
	u.setBusy(true)
	u.total.SetValue(0)

	go func() {
		defer cancel()
		converted, skipped := 0, 0
		start := time.Now()
		for i, c := range queue {
			if ctx.Err() != nil {
				break
			}
			res, err := u.convertClip(ctx, c, opt, func(part float64, state string) {
				overall := (float64(i) + part) / float64(len(queue))
				fyne.Do(func() {
					u.total.SetValue(overall)
					u.status.SetText(fmt.Sprintf(overallFormat, percent*overall, i+1, len(queue), state))
				})
			})
			switch {
			case err != nil: // convertClip has shown it
			case res.Skipped:
				skipped++
			default:
				converted++
			}
		}
		cancelled := ctx.Err() != nil
		summary := fmt.Sprintf(finishedFormat, converted, len(queue), convert.FormatDuration(time.Since(start)))
		if skipped > 0 {
			summary += fmt.Sprintf(skippedFormat, skipped)
		}
		fyne.Do(func() {
			u.setBusy(false)
			u.status.SetText(summary)
			if !cancelled {
				u.total.SetValue(1)
				u.app.SendNotification(fyne.NewNotification(notifyTitle, fmt.Sprintf(notifyFormat, converted+skipped, len(queue))))
			}
		})
		u.logf("%s", summary)
	}()
}

// convertClip converts c, shows its state in the list and reports the part
// done, 0..1, and that state to progress.
func (u *ui) convertClip(ctx context.Context, c *clip, opt convert.Options, progress func(part float64, state string)) (convert.Result, error) {
	u.setConverting(c, true)
	defer u.setConverting(c, false)
	u.mu.Lock()
	opt.Range = c.part
	u.mu.Unlock()
	u.update(c, statusConverting, 0)
	progress(0, statusConverting)
	start := time.Now()
	var last time.Time
	part := 0.0
	opt.Progress = func(done, total int) {
		if time.Since(last) < progressRefresh && done != total {
			return
		}
		last = time.Now()
		if total > 0 {
			part = float64(done) / float64(total)
		}
		state := convert.Progress{Done: done, Total: total, Elapsed: time.Since(start)}.String()
		u.update(c, state, part)
		progress(part, state)
	}
	res, err := convert.Convert(ctx, u.source(), c.path, opt)
	if ctx.Err() == nil && !res.Skipped {
		u.sendStatistics(telemetry.NewConversion(res, err, opt, time.Since(start)))
	}
	switch {
	case err != nil && ctx.Err() != nil:
		u.update(c, statusCancelled, part)
	case err != nil:
		u.update(c, fmt.Sprintf(clipFailedFormat, err), part)
		u.logf(clipErrorFormat, filepath.Base(c.path), err)
	case res.Skipped:
		u.update(c, statusSkipped, 1)
		progress(1, statusSkipped)
	default:
		elapsed := time.Since(start)
		u.update(c, statusDone, 1)
		u.logf(clipDoneFormat, filepath.Base(c.path), res.OutDir,
			res.Frames, convert.FormatDuration(elapsed), float64(res.Frames)/elapsed.Seconds())
	}
	return res, err
}

func (u *ui) setConverting(c *clip, converting bool) {
	u.mu.Lock()
	c.converting = converting
	u.mu.Unlock()
	fyne.Do(func() { u.list.Refresh() })
}
