// Command rawconv is a desktop app that converts ProRes RAW clips into
// CinemaDNG sequences for DaVinci Resolve, or into smaller ProRes RAW clips.
package main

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
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/storage"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
	"rawconv/internal/disk"
	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/telemetry"
	"rawconv/internal/transrate"
	"rawconv/internal/version"
)

// Preference keys.
const (
	prefCompression = "compression" // the chosen dng.Compression, as its String
	prefOutDir      = "outDir"
	prefFormat      = "format"     // the chosen convert.Format, as its String
	prefTarget      = "target"     // the size field, as typed
	prefStatistics  = "statistics" // statisticsOn, statisticsOff, or "" before the user has answered
)

// Window and widget sizes.
const (
	windowWidth     = 820
	windowHeight    = 640
	logRowsVisible  = 6
	progressRefresh = 200 * time.Millisecond
	// targetWidth is the width of the size field, which would otherwise be
	// too narrow to read.
	targetWidth = 150
)

// UI text.
const (
	appID             = "com.rawconv.app" // must match ID in FyneApp.toml
	windowTitleFormat = "ProRes Raw to DNG Converter %s"
	lookingForFFmpeg  = "Looking for ffmpeg…"
	dropHint          = "Drop .mov files or folders here"
	addClipsLabel     = "Add clips…"
	addFolderLabel    = "Add folder…"
	clearLabel        = "Clear"
	chooseLabel       = "Choose…"
	openLabel         = "Open"
	outputLabel       = "Output:"
	audioLabel        = "Extract audio (WAV)"
	compressionLabel  = "Compression:"
	exposureLabel     = "Exposure:"
	formatLabel       = "Format:"
	targetLabel       = "Size of each clip:"
	targetHint        = "50% or 30 GB"
	targetErrorTitle  = "Size of each clip"
	targetErrorFormat = "%v.\n\nType a part of the source, such as 50%%, a size, such as 30 GB, or standard for the usual bitrate of ProRes RAW that is not HQ."
	exposureAuto      = "Automatic"
	exposureOneFormat = "%+.0f stop"
	exposureFormat    = "%+.0f stops"
	convertLabel      = "Convert"
	cancelLabel       = "Cancel"
	noOutputTitle     = "Output"
	noOutputMessage   = "Choose an output folder first."
	defaultOutSubdir  = "CinemaDNG"
	moviesDir         = "Movies"
	appleDoublePrefix = "._" // macOS resource-fork files next to clips on non-HFS volumes
	statusQueued      = "queued"
	statusConverting  = "converting…"
	statusDone        = "done"
	statusCancelled   = "cancelled"
	statusError       = "error"
	clipDoneFormat    = "✓ %s → %s (%d frames in %s, %.1f fps)"
	clipErrorFormat   = "ERROR %s: %v"
	statusSkipped     = "already converted"
	finishedFormat    = "finished: %d of %d clips converted in %s"
	skippedFormat     = ", %d already done"
	notifyTitle       = "Conversion finished"
	notifyFormat      = "%d of %d clips ready"
	noFolderFormat    = "%s does not exist yet. It is created by the first conversion."
	spaceTitle        = "Not enough space"
	spaceFormat       = "The clips need about %s, but the output disk has only %s free.\n\nConvert anyway?"
	estimateFormat    = "Total ≈ %s for %d %s"
	estimateMeasuring = "Measuring the size…"
	unmeasuredFormat  = " (+%d not measured yet)"
	clipWord          = "clip"
	clipsWord         = "clips"
	probeErrorFormat  = "cannot read %s: %v"
	ffmpegFoundFormat = "ffmpeg: %s  (%s)"
	ffmpegMissingIcon = "⚠ "
	placeholderName   = "clip"
	placeholderStatus = "status"
)

// clipExtensions are the containers ProRes RAW is recorded in.
var clipExtensions = []string{".mov", ".mp4"}

// targetPresets are the sizes offered for ProRes RAW; any other can be typed.
var targetPresets = []string{"70%", defaultTarget, "35%", transrate.StandardName}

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

// widestLabel is the label that takes the most room as regular text.
func widestLabel(labels []string) string {
	widest := ""
	var width float32
	for _, l := range labels {
		if w := fyne.MeasureText(l, theme.TextSize(), fyne.TextStyle{}).Width; w > width {
			widest, width = l, w
		}
	}
	return widest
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
	// probe is filled in the background once ffmpeg is found, for the size
	// estimate; nil until then or when the clip cannot be read.
	probe *ffmpeg.Probe
	// sourceSize is the size of the file, known once probe is.
	sourceSize int64
	// frameBytes is the size of a frame per compression, measured in the
	// background by measureSizes; 0 when it could not be measured.
	frameBytes map[dng.Compression]int64
}

type ui struct {
	app   fyne.App
	win   fyne.Window
	mu    sync.Mutex
	clips []*clip
	list  *widget.List
	// hint invites dropping clips; it shows only while the list is empty,
	// since the list's rows do not cover it.
	hint   *widget.Label
	outDir *widget.Entry
	// format offers convert.Formats by Label. Below it show either
	// dngSettings or rawSettings.
	format                   *widget.Select
	dngSettings, rawSettings *fyne.Container
	// target is the size to make ProRes RAW clips, as transrate.ParseTarget
	// reads it.
	target *widget.SelectEntry
	audio  *widget.Check
	// compression offers dng.Compressions by Label; the choice persists
	// under prefCompression as the mode's String.
	compression *widget.Select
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
	clearBtn     *widget.Button
	total        *widget.ProgressBar
	logBox       *widget.Entry
	status       *widget.Label

	tools   ffmpeg.Tools
	toolErr error
	// busy is whether a conversion is running.
	busy bool
	// stopMeasuring ends the running measureSizes, or is nil; measuring lets
	// one run at a time.
	stopMeasuring context.CancelFunc
	measuring     sync.Mutex
	// preview is the open preview window, or nil.
	preview *previewWindow
	stop    context.CancelFunc

	// statistics sends usage events, if the user agreed (statistics.go);
	// sending counts those on their way.
	statistics     telemetry.Client
	sending        sync.WaitGroup
	statisticsItem *fyne.MenuItem
}

func main() {
	a := app.NewWithID(appID)
	u := &ui{app: a, win: a.NewWindow(fmt.Sprintf(windowTitleFormat, version.Version)), statistics: telemetry.New()}
	u.build()
	u.win.Resize(fyne.NewSize(windowWidth, windowHeight))
	go u.detectFFmpeg()
	a.Lifecycle().SetOnStarted(u.askStatistics)
	u.win.ShowAndRun()
	u.sending.Wait() // at most telemetry.SendTimeout
}

func (u *ui) build() {
	u.status = widget.NewLabel(lookingForFFmpeg)
	u.status.Wrapping = fyne.TextWrapWord

	u.list = widget.NewList(
		func() int { u.mu.Lock(); defer u.mu.Unlock(); return len(u.clips) },
		func() fyne.CanvasObject {
			name := widget.NewLabel(placeholderName)
			name.Truncation = fyne.TextTruncateEllipsis
			status := container.NewHBox(widget.NewLabel(placeholderStatus), widget.NewButton(previewLabel, nil))
			return container.NewVBox(container.NewBorder(nil, nil, nil, status, name), widget.NewProgressBar())
		},
		func(id widget.ListItemID, o fyne.CanvasObject) {
			u.mu.Lock()
			if id >= len(u.clips) {
				u.mu.Unlock()
				return
			}
			c := *u.clips[id]
			u.mu.Unlock()
			box := o.(*fyne.Container)
			row := box.Objects[0].(*fyne.Container)
			row.Objects[0].(*widget.Label).SetText(filepath.Base(c.path))
			status := row.Objects[1].(*fyne.Container)
			status.Objects[0].(*widget.Label).SetText(c.status)
			status.Objects[1].(*widget.Button).OnTapped = func() { u.openPreview(c.path) }
			box.Objects[1].(*widget.ProgressBar).SetValue(c.progress)
		},
	)
	// A row's button opens its preview; selecting the row does nothing.
	u.list.OnSelected = func(widget.ListItemID) { u.list.UnselectAll() }

	u.addBtn = widget.NewButton(addClipsLabel, u.addFiles)
	u.addFolderBtn = widget.NewButton(addFolderLabel, u.addFolder)
	u.clearBtn = widget.NewButton(clearLabel, func() {
		u.mu.Lock()
		u.clips = nil
		u.mu.Unlock()
		u.refreshList()
		u.updateEstimate()
	})

	u.outDir = widget.NewEntry()
	u.outDir.SetText(u.app.Preferences().StringWithFallback(prefOutDir, defaultOutDir()))
	u.outDir.OnChanged = func(s string) { u.app.Preferences().SetString(prefOutDir, s) }
	browse := widget.NewButton(chooseLabel, func() {
		d := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
			if err == nil && l != nil {
				u.outDir.SetText(l.Path())
			}
		}, u.win)
		if l, err := storage.ListerForURI(storage.NewFileURI(u.outDir.Text)); err == nil {
			d.SetLocation(l)
		}
		d.Show()
	})
	open := widget.NewButton(openLabel, u.openOutDir)
	u.audio = widget.NewCheck(audioLabel, nil)
	u.audio.SetChecked(true)
	u.estimate = widget.NewLabel("")
	u.compression = widget.NewSelect(compressionLabels(), func(label string) {
		u.app.Preferences().SetString(prefCompression, compressionByLabel(label).String())
		u.updateEstimate()
		u.measureSizes()
		u.syncPreview()
	})
	// A Select is only as wide as its placeholder and cuts longer options
	// off. The placeholder itself never shows: a mode is always selected.
	u.compression.PlaceHolder = widestLabel(u.compression.Options)
	saved, err := dng.ParseCompression(u.app.Preferences().StringWithFallback(prefCompression, dng.LosslessJPEG12.String()))
	if err != nil {
		saved = dng.LosslessJPEG12 // stale or hand-edited preference
	}
	u.compression.SetSelected(saved.Label())

	u.exposure = widget.NewSelect(exposureLabels(), func(string) { u.syncPreview() })
	u.exposure.PlaceHolder = widestLabel(u.exposure.Options)
	u.exposure.SetSelected(exposureAuto)

	format := u.buildFormat()

	u.start = widget.NewButton(convertLabel, u.run)
	u.start.Importance = widget.HighImportance
	u.start.Disable()
	u.cancel = widget.NewButton(cancelLabel, func() {
		if u.stop != nil {
			u.stop()
		}
	})
	u.cancel.Disable()
	u.total = widget.NewProgressBar()

	u.logBox = widget.NewMultiLineEntry()
	u.logBox.Wrapping = fyne.TextWrapWord
	u.logBox.SetMinRowsVisible(logRowsVisible)

	top := container.NewVBox(
		u.status,
		container.NewHBox(u.addBtn, u.addFolderBtn, u.clearBtn),
	)
	u.hint = widget.NewLabel(dropHint)
	u.hint.Alignment = fyne.TextAlignCenter
	listArea := container.NewStack(container.NewCenter(u.hint), u.list)
	bottom := container.NewVBox(
		container.NewBorder(nil, nil, widget.NewLabel(outputLabel), container.NewHBox(browse, open), u.outDir),
		container.NewHBox(widget.NewLabel(formatLabel), format, u.estimate, layout.NewSpacer(), u.cancel, u.start),
		container.NewStack(u.dngSettings, u.rawSettings),
		u.total,
		u.logBox,
		widget.NewSeparator(),
		u.supportFooter(),
	)
	u.win.SetContent(container.NewPadded(container.NewBorder(top, bottom, nil, nil, listArea)))
	u.addStatisticsMenu()

	u.win.SetOnDropped(func(_ fyne.Position, uris []fyne.URI) {
		for _, uri := range uris {
			u.addPath(uri.Path())
		}
		u.refreshList()
		u.probeClips()
	})
}

// buildFormat makes the format menu and the settings of each format. The
// other menus must exist already.
func (u *ui) buildFormat() fyne.CanvasObject {
	prefs := u.app.Preferences()
	u.target = widget.NewSelectEntry(targetPresets)
	u.target.SetPlaceHolder(targetHint)
	u.target.SetText(prefs.StringWithFallback(prefTarget, defaultTarget))
	u.target.OnChanged = func(s string) {
		prefs.SetString(prefTarget, s)
		u.updateEstimate()
		u.syncPreview()
	}
	u.dngSettings = container.NewHBox(widget.NewLabel(compressionLabel), u.compression,
		widget.NewLabel(exposureLabel), u.exposure, u.audio)
	u.rawSettings = targetSettings(u.target)

	u.format = widget.NewSelect(formatLabels(), func(label string) {
		prefs.SetString(prefFormat, formatByLabel(label).String())
		showFor(u.selectedFormat(), u.dngSettings, u.rawSettings)
		u.updateEstimate()
		u.measureSizes()
		u.syncPreview()
	})
	u.format.PlaceHolder = widestLabel(u.format.Options)
	saved, err := convert.ParseFormat(prefs.String(prefFormat))
	if err != nil {
		saved = convert.FormatCinemaDNG // not chosen yet, or a hand-edited preference
	}
	u.format.SetSelected(saved.Label())
	return u.format
}

// targetSettings puts the size field in a row with its label.
func targetSettings(target *widget.SelectEntry) *fyne.Container {
	size := fyne.NewSize(targetWidth, target.MinSize().Height)
	return container.NewHBox(widget.NewLabel(targetLabel), container.NewGridWrap(size, target))
}

// showFor shows the settings of format f and hides the other ones. Both must
// be in one Stack: it lays out hidden ones too, so they are in place when
// they show.
func showFor(f convert.Format, forDNG, forProResRAW fyne.CanvasObject) {
	if f == convert.FormatProResRAW {
		forDNG.Hide()
		forProResRAW.Show()
		return
	}
	forProResRAW.Hide()
	forDNG.Show()
}

// selectedFormat is CinemaDNG while the window is still being built.
func (u *ui) selectedFormat() convert.Format {
	if u.format == nil {
		return convert.FormatCinemaDNG
	}
	return formatByLabel(u.format.Selected)
}

// syncPreview passes the menus' choices on to the open preview.
func (u *ui) syncPreview() {
	if u.preview != nil {
		u.preview.follow()
	}
}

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

// refreshList redraws the clip list after clips were added or removed,
// showing the drop hint only while it is empty. Call it on the UI thread.
func (u *ui) refreshList() {
	u.mu.Lock()
	empty := len(u.clips) == 0
	u.mu.Unlock()
	if empty {
		u.hint.Show()
	} else {
		u.hint.Hide()
	}
	u.list.Refresh()
}

// updateEstimate shows the expected size of the whole list, every measured
// clip together, in the chosen compression. Call it on the UI thread.
func (u *ui) updateEstimate() {
	if u.selectedFormat() == convert.FormatProResRAW {
		u.estimateProResRAW()
		return
	}
	compression := compressionByLabel(u.compression.Selected)
	var total int64
	measured, unmeasured := 0, 0
	measuring := false
	u.mu.Lock()
	for _, c := range u.clips {
		frameBytes, tried := c.frameBytes[compression]
		if frameBytes == 0 {
			unmeasured++
			measuring = measuring || c.probe != nil && !tried
			continue
		}
		measured++
		total += convert.EstimateSize(*c.probe, frameBytes, 0)
	}
	u.mu.Unlock()
	if total == 0 {
		text := ""
		if measuring {
			text = estimateMeasuring
		}
		u.estimate.SetText(text)
		return
	}
	u.showEstimate(total, measured, unmeasured)
}

// estimateProResRAW is updateEstimate for ProRes RAW, whose size follows
// from the target: nothing has to be measured.
func (u *ui) estimateProResRAW() {
	target, err := transrate.ParseTarget(u.target.Text)
	if err != nil {
		u.estimate.SetText("") // still being typed; run explains it
		return
	}
	var total int64
	known, unknown := 0, 0
	u.mu.Lock()
	for _, c := range u.clips {
		if c.probe == nil {
			unknown++
			continue
		}
		known++
		total += convert.EstimateProResRAW(*c.probe, c.sourceSize, target)
	}
	u.mu.Unlock()
	if known == 0 {
		u.estimate.SetText("")
		return
	}
	u.showEstimate(total, known, unknown)
}

// showEstimate shows the size of measured clips together.
func (u *ui) showEstimate(total int64, measured, unmeasured int) {
	noun := clipsWord
	if measured == 1 {
		noun = clipWord
	}
	text := fmt.Sprintf(estimateFormat, convert.FormatSize(total), measured, noun)
	if unmeasured > 0 {
		text += fmt.Sprintf(unmeasuredFormat, unmeasured)
	}
	u.estimate.SetText(text)
}

// measureSizes compresses the first frame of every clip with the chosen
// compression, in the background, for the size estimate: how far a clip can
// be compressed depends on its noise. It replaces the run before it and
// leaves the processor to a running conversion. Call it on the UI thread.
func (u *ui) measureSizes() {
	if u.stopMeasuring != nil {
		u.stopMeasuring()
		u.stopMeasuring = nil
	}
	if u.busy || u.toolErr != nil || u.tools.FFmpeg == "" || u.selectedFormat() == convert.FormatProResRAW {
		return
	}
	compression := compressionByLabel(u.compression.Selected)
	u.mu.Lock()
	var todo []*clip
	for _, c := range u.clips {
		if _, tried := c.frameBytes[compression]; c.probe != nil && !tried {
			todo = append(todo, c)
		}
	}
	u.mu.Unlock()
	ctx, cancel := context.WithCancel(context.Background())
	u.stopMeasuring = cancel
	tools := u.tools
	go func() {
		defer cancel()
		u.measuring.Lock()
		defer u.measuring.Unlock()
		for _, c := range todo {
			frameBytes, err := measureFrame(ctx, tools, c.path, compression)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				u.logf(probeErrorFormat, filepath.Base(c.path), err)
			}
			u.mu.Lock()
			if c.frameBytes == nil {
				c.frameBytes = map[dng.Compression]int64{}
			}
			c.frameBytes[compression] = frameBytes
			u.mu.Unlock()
			fyne.Do(u.updateEstimate)
		}
	}()
}

// measureFrame is the size of the first frame of the clip at path.
func measureFrame(ctx context.Context, src convert.Source, path string, c dng.Compression) (int64, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	p, err := convert.LoadPreview(ctx, src, path)
	if err != nil {
		return 0, err
	}
	return p.FrameBytes(c)
}

// probeClips reads the size and frame count of every clip not measured
// yet, in the background, and refreshes the estimate and the exposure menu
// as each one arrives.
// Call it on the UI thread, once ffmpeg is found.
func (u *ui) probeClips() {
	if u.toolErr != nil || u.tools.FFprobe == "" {
		return
	}
	u.mu.Lock()
	var todo []*clip
	for _, c := range u.clips {
		if c.probe == nil {
			todo = append(todo, c)
		}
	}
	u.mu.Unlock()
	tools := u.tools
	go func() {
		for _, c := range todo {
			p, err := tools.ProbeFile(context.Background(), c.path)
			var file os.FileInfo
			if err == nil {
				file, err = os.Stat(c.path)
			}
			if err != nil {
				u.logf(probeErrorFormat, filepath.Base(c.path), err)
				continue
			}
			u.mu.Lock()
			c.probe, c.sourceSize = &p, file.Size()
			u.mu.Unlock()
			fyne.Do(u.updateEstimate)
		}
		fyne.Do(u.measureSizes)
	}()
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

func (u *ui) detectFFmpeg() {
	t, err := ffmpeg.Find(context.Background())
	fyne.Do(func() {
		u.tools, u.toolErr = t, err
		if err != nil {
			u.status.SetText(ffmpegMissingIcon + err.Error())
			return
		}
		u.status.SetText(fmt.Sprintf(ffmpegFoundFormat, t.FFmpeg, t.Version))
		u.start.Enable()
		u.probeClips()
	})
}

func isClip(p string) bool {
	return slices.Contains(clipExtensions, strings.ToLower(filepath.Ext(p))) &&
		!strings.HasPrefix(filepath.Base(p), appleDoublePrefix)
}

// addPath queues a clip, or every clip under a folder. Unreadable paths are
// logged, not fatal: the rest of a dropped batch still gets queued.
func (u *ui) addPath(p string) {
	st, err := os.Stat(p)
	if err != nil {
		u.logf("skip %s: %v", p, err)
		return
	}
	var files []string
	if st.IsDir() {
		err := filepath.WalkDir(p, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				u.logf("skip %s: %v", path, err)
				return nil
			}
			if !d.IsDir() && isClip(path) {
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			u.logf("scan %s: %v", p, err)
		}
	} else if isClip(p) {
		files = []string{p}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
outer:
	for _, f := range files {
		for _, c := range u.clips {
			if c.path == f {
				continue outer
			}
		}
		u.clips = append(u.clips, &clip{path: f, status: statusQueued})
	}
}

func (u *ui) addFiles() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		// Only the path is needed; the file was opened read-only, so a
		// close error loses nothing.
		_ = r.Close()
		u.addPath(r.URI().Path())
		u.refreshList()
		u.probeClips()
	}, u.win)
	d.SetFilter(storage.NewExtensionFileFilter(clipFilterExtensions()))
	d.Show()
}

// clipFilterExtensions lists clipExtensions in both cases, as the file
// dialog filter matches case-sensitively.
func clipFilterExtensions() []string {
	var exts []string
	for _, e := range clipExtensions {
		exts = append(exts, e, strings.ToUpper(e))
	}
	return exts
}

func (u *ui) addFolder() {
	dialog.ShowFolderOpen(func(l fyne.ListableURI, err error) {
		if err == nil && l != nil {
			u.addPath(l.Path())
			u.refreshList()
			u.probeClips()
		}
	}, u.win)
}

func (u *ui) setBusy(busy bool) {
	u.busy = busy
	u.measureSizes() // stops while converting, and goes on afterwards
	listButtons := []*widget.Button{u.addBtn, u.addFolderBtn, u.clearBtn}
	if busy {
		u.start.Disable()
		for _, b := range listButtons {
			b.Disable()
		}
		u.cancel.Enable()
		return
	}
	if u.toolErr == nil {
		u.start.Enable()
	}
	for _, b := range listButtons {
		b.Enable()
	}
	u.cancel.Disable()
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
	if opt.Format == convert.FormatProResRAW {
		var err error
		opt.Target, err = transrate.ParseTarget(u.target.Text)
		return opt, err
	}
	opt.Audio, opt.Compression = u.audio.Checked, compressionByLabel(u.compression.Selected)
	opt.ExposureOffset = exposureByLabel(u.exposure.Selected)
	return opt, nil
}

// spaceNeeded is about how much converting queue will write. Clips that
// are finished or not measured yet are left out.
func (u *ui) spaceNeeded(queue []*clip, opt convert.Options) int64 {
	u.mu.Lock()
	defer u.mu.Unlock()
	var need int64
	for _, c := range queue {
		if c.probe == nil || convert.FinishedFrames(c.path, *c.probe, opt) > 0 {
			continue
		}
		if opt.Format == convert.FormatProResRAW {
			need += convert.EstimateProResRAW(*c.probe, c.sourceSize, opt.Target)
			continue
		}
		frameBytes := c.frameBytes[opt.Compression]
		if frameBytes == 0 {
			frameBytes = opt.Compression.EstimatedFrameBytes(c.probe.Width, c.probe.Height)
		}
		need += convert.EstimateSize(*c.probe, frameBytes, opt.MaxFrames)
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
			res, err := u.convertClip(ctx, c, opt, func(part float64) {
				overall := (float64(i) + part) / float64(len(queue))
				fyne.Do(func() { u.total.SetValue(overall) })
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
		fyne.Do(func() {
			u.setBusy(false)
			if !cancelled {
				u.total.SetValue(1)
				u.app.SendNotification(fyne.NewNotification(notifyTitle, fmt.Sprintf(notifyFormat, converted+skipped, len(queue))))
			}
		})
		summary := fmt.Sprintf(finishedFormat, converted, len(queue), convert.FormatDuration(time.Since(start)))
		if skipped > 0 {
			summary += fmt.Sprintf(skippedFormat, skipped)
		}
		u.logf("%s", summary)
	}()
}

// convertClip converts c, shows its state in the list and reports the part
// done, 0..1, to progress.
func (u *ui) convertClip(ctx context.Context, c *clip, opt convert.Options, progress func(float64)) (convert.Result, error) {
	u.update(c, statusConverting, 0)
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
		u.update(c, convert.Progress{Done: done, Total: total, Elapsed: time.Since(start)}.String(), part)
		progress(part)
	}
	res, err := convert.Convert(ctx, u.tools, c.path, opt)
	if ctx.Err() == nil && !res.Skipped {
		u.sendStatistics(telemetry.NewConversion(res, err, opt, time.Since(start)))
	}
	switch {
	case err != nil && ctx.Err() != nil:
		u.update(c, statusCancelled, part)
	case err != nil:
		u.update(c, statusError, part)
		u.logf(clipErrorFormat, filepath.Base(c.path), err)
	case res.Skipped:
		u.update(c, statusSkipped, 1)
		progress(1)
	default:
		elapsed := time.Since(start)
		u.update(c, statusDone, 1)
		u.logf(clipDoneFormat, filepath.Base(c.path), res.OutDir,
			res.Frames, convert.FormatDuration(elapsed), float64(res.Frames)/elapsed.Seconds())
	}
	return res, err
}

func (u *ui) update(c *clip, status string, progress float64) {
	u.mu.Lock()
	c.status, c.progress = status, progress
	u.mu.Unlock()
	fyne.Do(func() { u.list.Refresh() })
}
