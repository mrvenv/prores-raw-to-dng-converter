package gui

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/cdng"
	"rawconv/internal/convert"
	"rawconv/internal/media"
)

// dngExt is the extension of a frame, which stands for its whole folder.
const dngExt = ".dng"

// Sizes of a row of the clip list.
const (
	// rowBarHeight makes a clip's progress bar a thin line.
	rowBarHeight = 4
	// rowLineOverlap pulls the lines of a row together: each label brings
	// its own padding.
	rowLineOverlap = -14
)

// clipList is the list of clips; Delete removes the selected one.
type clipList struct {
	widget.List
	onDelete func()
	// onKey gets every other key first and reports whether it used it.
	onKey func(*fyne.KeyEvent) bool
}

// TypedKey implements fyne.Focusable.
func (l *clipList) TypedKey(e *fyne.KeyEvent) {
	if e.Name == fyne.KeyDelete || e.Name == fyne.KeyBackspace {
		l.onDelete()
		return
	}
	if l.onKey(e) {
		return
	}
	l.List.TypedKey(e)
}

// newClipList is the list of u.clips. Selecting a clip previews it, by
// mouse or with the arrow keys.
func (u *ui) newClipList() *clipList {
	l := &clipList{onDelete: u.removeSelected, onKey: u.preview.timeline.typed}
	l.Length = func() int { u.mu.Lock(); defer u.mu.Unlock(); return len(u.clips) }
	l.CreateItem = func() fyne.CanvasObject { return newClipRow() }
	l.UpdateItem = func(id widget.ListItemID, o fyne.CanvasObject) {
		u.mu.Lock()
		defer u.mu.Unlock()
		if id < len(u.clips) {
			o.(*clipRow).show(u.clips[id], u.clipSize(u.clips[id]), u.clips[id].convertible(u.selectedFormat()))
		}
	}
	l.OnSelected = u.selectClip
	l.OnHighlighted = l.Select
	l.ExtendBaseWidget(l)
	return l
}

// clipRow shows a clip: its name, what it is, and its size or how its
// conversion goes.
type clipRow struct {
	widget.BaseWidget
	name, info, status *widget.Label
	bar                *widget.ProgressBar
}

func newClipRow() *clipRow {
	r := &clipRow{name: widget.NewLabel(""), info: widget.NewLabel(""), status: widget.NewLabel(""), bar: newThinBar()}
	r.name.TextStyle.Bold = true
	r.info.SizeName, r.status.SizeName = theme.SizeNameCaptionText, theme.SizeNameCaptionText
	for _, l := range []*widget.Label{r.name, r.info, r.status} {
		l.Truncation = fyne.TextTruncateEllipsis
	}
	r.ExtendBaseWidget(r)
	return r
}

// CreateRenderer implements fyne.Widget.
func (r *clipRow) CreateRenderer() fyne.WidgetRenderer {
	lines := container.New(layout.NewCustomPaddedVBoxLayout(rowLineOverlap), r.name, r.info, r.status)
	return widget.NewSimpleRenderer(container.NewBorder(nil, container.New(fixedHeight(rowBarHeight), r.bar), nil, nil, lines))
}

// show fills the row with c, which is expected to take size bytes, or 0
// when that is not known. convertible is false if the chosen format cannot
// be made from it.
func (r *clipRow) show(c *clip, size int64, convertible bool) {
	r.name.SetText(filepath.Base(c.path))
	r.info.SetText(clipInfo(c.probe, c.part))
	r.status.Importance = widget.MediumImportance
	status := c.status
	switch {
	case status == statusQueued && c.probe != nil && !convertible:
		status = statusWrongFormat
		r.status.Importance = widget.WarningImportance
	case status == statusQueued && size > 0:
		status = fmt.Sprintf(rowSizeFormat, convert.FormatSize(c.sourceSize), convert.FormatSize(size))
	case status == statusDone:
		r.status.Importance = widget.SuccessImportance
	case strings.HasPrefix(status, statusError):
		r.status.Importance = widget.DangerImportance
	}
	r.status.SetText(status)
	r.bar.SetValue(c.progress)
	if c.converting {
		r.bar.Show()
	} else {
		r.bar.Hide()
	}
}

// convertible reports whether c can be converted to f. It is false until c
// was read.
func (c *clip) convertible(f convert.Format) bool {
	return c.probe != nil && f.Accepts(*c.probe) == nil
}

// clipInfo is the resolution, frame rate and length of a clip and the part to
// convert, or nothing before it was read.
func clipInfo(p *media.Probe, part media.Range) string {
	if p == nil {
		return ""
	}
	info := fmt.Sprintf(rowResolutionFormat, p.Width, p.Height)
	if p.FrameRateD > 0 {
		rate := float64(p.FrameRateN) / float64(p.FrameRateD)
		info += fmt.Sprintf(rowRateFormat, rate)
	}
	if p.Duration > 0 {
		info += rowSeparator + convert.FormatDuration(time.Duration(p.Duration*float64(time.Second)))
	}
	if !part.IsWhole() {
		info += fmt.Sprintf(rowPartFormat, part.Frames(p.Frames), p.Frames)
	}
	return info
}

// selectClip previews clip id.
func (u *ui) selectClip(id widget.ListItemID) {
	u.mu.Lock()
	if id >= len(u.clips) {
		u.mu.Unlock()
		return
	}
	u.selected = u.clips[id]
	u.mu.Unlock()
	u.preview.open(u.selected.path)
}

// selectedPart is what to convert of the clip in the preview.
func (u *ui) selectedPart() media.Range {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.selected == nil {
		return media.Range{}
	}
	return u.selected.part
}

// setSelectedPart changes selectedPart, but not while converting: the clip
// may be the one being read.
func (u *ui) setSelectedPart(r media.Range) {
	if u.busy || u.selected == nil {
		return
	}
	u.mu.Lock()
	if u.selected.part != r {
		u.selected.part = r
		u.selected.status, u.selected.progress = statusQueued, 0 // another result than the last one
	}
	u.mu.Unlock()
	u.updateEstimate()
	u.syncPreview()
}

// clipsAdded shows clips that addPath queued. Call it on the UI thread.
func (u *ui) clipsAdded() {
	u.chooseFormat()
	u.refreshList()
	u.probeClips()
	if u.selected == nil {
		u.selectNear(0)
	}
}

// chooseFormat switches to ProRes RAW when the list holds only CinemaDNG
// clips, as nothing else can be made from them.
func (u *ui) chooseFormat() {
	u.mu.Lock()
	onlyDNG := len(u.clips) > 0 && !slices.ContainsFunc(u.clips, func(c *clip) bool { return isClip(c.path) })
	u.mu.Unlock()
	if onlyDNG {
		u.format.SetSelected(convert.FormatProResRAW.Label())
	}
}

// selectNear selects clip id, or the last one if there are fewer, or none.
func (u *ui) selectNear(id int) {
	u.list.UnselectAll()
	u.selected = nil
	u.mu.Lock()
	count := len(u.clips)
	u.mu.Unlock()
	if count == 0 {
		u.preview.clear()
		return
	}
	u.list.Select(min(id, count-1))
}

// removeSelected takes the selected clip off the list; its file stays.
func (u *ui) removeSelected() {
	if u.busy || u.selected == nil {
		return
	}
	u.mu.Lock()
	id := slices.Index(u.clips, u.selected)
	u.clips = slices.Delete(slices.Clone(u.clips), id, id+1)
	u.mu.Unlock()
	u.refreshList()
	u.selectNear(id)
	u.updateEstimate()
}

// clearClips empties the list.
func (u *ui) clearClips() {
	u.mu.Lock()
	u.clips = nil
	u.mu.Unlock()
	u.refreshList()
	u.selectNear(0)
	u.updateEstimate()
}

// refreshList redraws the clip list after clips were added or removed,
// showing the drop hint only while it is empty, and offers the tuning that
// works on them. Call it on the UI thread.
func (u *ui) refreshList() {
	u.mu.Lock()
	empty := len(u.clips) == 0
	u.mu.Unlock()
	u.syncTuning()
	if empty {
		u.hint.Show()
	} else {
		u.hint.Hide()
	}
	u.list.Refresh()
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
	src := u.source()
	go func() {
		for _, c := range todo {
			p, err := src.ProbeFile(context.Background(), c.path)
			var size int64
			if err == nil {
				size, _, err = convert.SourceState(c.path)
			}
			if err != nil {
				u.logf(probeErrorFormat, filepath.Base(c.path), err)
				continue
			}
			u.mu.Lock()
			c.probe, c.sourceSize = &p, size
			u.mu.Unlock()
			fyne.Do(u.updateEstimate)
		}
		fyne.Do(u.measureSizes)
	}()
}

func isClip(p string) bool {
	return slices.Contains(clipExtensions, strings.ToLower(filepath.Ext(p))) &&
		!strings.HasPrefix(filepath.Base(p), appleDoublePrefix)
}

// addPath queues a clip, or every clip under a folder: movies, and folders
// of DNG frames. Unreadable paths are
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
			if d.IsDir() && cdng.IsClip(path) {
				files = append(files, path)
				return filepath.SkipDir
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
	} else if dir := filepath.Dir(p); strings.EqualFold(filepath.Ext(p), dngExt) && cdng.IsClip(dir) {
		files = []string{dir} // one frame stands for its clip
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

// clipFilterExtensions lists clipExtensions in both cases, as the file
// dialog filter matches case-sensitively.
func clipFilterExtensions() []string {
	var exts []string
	for _, e := range clipExtensions {
		exts = append(exts, e, strings.ToUpper(e))
	}
	return exts
}

func (u *ui) update(c *clip, status string, progress float64) {
	u.mu.Lock()
	c.status, c.progress = status, progress
	u.mu.Unlock()
	fyne.Do(func() { u.list.Refresh() })
}
