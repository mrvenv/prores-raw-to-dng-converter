package gui

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/prr"
	"rawconv/internal/transrate"
)

// Preview sizes.
const (
	previewMinWidth  = 480
	previewMinHeight = 270
	// splitGrab is how near the split a drag has to start to move it
	// instead of the zoomed picture.
	splitGrab = 24
	// splitLine is the width of the line on the split.
	splitLine = 2
	// splitStart puts the split in the middle.
	splitStart = 0.5
	// scrollZoomRate is how fast scrolling zooms: one notch of a mouse wheel
	// is about 10 units, which makes some 10%.
	scrollZoomRate = 0.01
	// zoomKeys are the modifiers that make scrolling zoom instead of move.
	zoomKeys = fyne.KeyModifierShift | fyne.KeyModifierControl | fyne.KeyModifierSuper
)

// Preview text.
const (
	previewLoading     = "Reading the first frame…"
	previewOriginal    = "Original"
	previewCalculating = "Calculating…"
	previewSizeFormat  = "%s, %.1f MB a frame"
	previewErrorFormat = "cannot preview: %v"
	previewLimited     = " (limited by noise)"
	previewCoarsest    = " (cannot get smaller)"
	previewNote        = "Colours are close to the result, but DaVinci Resolve may show them differently."
	bytesPerMB         = 1e6
	centreOfFrame      = 0.5
	zoomFitLabel       = "Fit"
	zoomPercentFormat  = "%.0f%%"
	zoomOneToOneLabel  = "100%"
	zoomTwoTimesLabel  = "200%"
	zoomTwoTimes       = 2
	zoomOneToOne       = 1
	zoomFit            = 0 // convert.View's "whole frame"
)

// previewZoom is a zoom of convert.View and its name.
type previewZoom struct {
	label string
	zoom  float64
}

// previewZooms are the zooms the preview offers, in its order.
var previewZooms = []previewZoom{{zoomFitLabel, zoomFit}, {zoomOneToOneLabel, zoomOneToOne}, {zoomTwoTimesLabel, zoomTwoTimes}}

// previewPane compares a frame of the selected clip with what the chosen
// settings leave of it.
type previewPane struct {
	u       *ui
	view    *previewView
	name    *widget.Label
	result  *widget.Label
	note    *widget.Label
	content *fyne.Container
	// timeline picks the frame of the clip to show.
	timeline *timeline

	preview *convert.Preview // nil until loaded
	cancel  context.CancelFunc
	// calculated is the setting last passed to calculate, and stop ends
	// that calculation.
	calculated previewSetting
	stop       context.CancelFunc
	// latest numbers the compression requests; a result of an older one is
	// dropped. calculating lets one run at a time, as each takes every core
	// and a few hundred megabytes.
	latest      atomic.Int64
	calculating sync.Mutex
	// work counts the running calculations. Nothing waits for them when
	// another clip is selected: their result is dropped.
	work sync.WaitGroup
}

// previewSetting is what decides how the right side looks.
type previewSetting struct {
	format     convert.Format
	dngSetting                  // the tuning is for ProRes RAW too
	target     transrate.Target // for ProRes RAW
	// part and crop change what a target size leaves for a frame.
	part media.Range
	crop convert.Crop
}

// restore is what the setting leaves of the frame.
func (s previewSetting) restore(ctx context.Context, p *convert.Preview) (convert.RestoredFrame, error) {
	opt := s.options()
	opt.Crop = s.crop
	if s.format == convert.FormatProResRAW {
		opt.Format, opt.Target, opt.Range = s.format, s.target, s.part
		return p.RestoreProResRAW(ctx, opt)
	}
	return p.Restore(opt)
}

func (s previewSetting) label() string {
	if s.format == convert.FormatProResRAW {
		return s.target.String()
	}
	return s.compression.Label()
}

// limitedNote says why the frame is larger than asked for.
func (s previewSetting) limitedNote() string {
	if s.format == convert.FormatProResRAW {
		return previewCoarsest
	}
	return previewLimited
}

// previewSetting is the chosen one. The error is about the size
// typed for ProRes RAW.
func (u *ui) previewSetting() (previewSetting, error) {
	opt, err := u.options("")
	return previewSetting{opt.Format, newDNGSetting(opt), opt.Target, u.preview.timeline.chosen(), opt.Crop}, err
}

func newPreviewPane(u *ui) *previewPane {
	p := &previewPane{
		u: u, calculated: previewSetting{format: noFormat}, cancel: func() {},
		view: newPreviewView(), name: widget.NewLabel(""), result: widget.NewLabel(""), note: widget.NewLabel(""),
	}
	p.timeline = newTimeline(p)
	p.name.TextStyle.Bold = true
	p.note.SizeName = theme.SizeNameCaptionText
	p.result.Alignment = fyne.TextAlignTrailing
	for _, l := range []*widget.Label{p.name, p.result, p.note} {
		l.Truncation = fyne.TextTruncateEllipsis
	}
	captions := container.NewBorder(nil, nil, widget.NewLabel(previewOriginal), nil, p.result)
	p.content = container.NewPadded(container.NewBorder(
		container.NewBorder(nil, nil, nil, p.zoomButtons(), p.name),
		container.NewVBox(captions, p.timeline.content, p.note), nil, nil, p.view))
	p.content.Hide() // until there is a clip
	return p
}

// zoomButtons offers previewZooms, with the chosen one highlighted, and shows
// any other zoom as a percentage.
func (p *previewPane) zoomButtons() fyne.CanvasObject {
	percentage := widget.NewLabel("")
	row := container.NewHBox(percentage)
	buttons := make([]*widget.Button, len(previewZooms))
	for i, z := range previewZooms {
		buttons[i] = widget.NewButton(z.label, func() { p.view.setZoom(z.zoom) })
		row.Add(buttons[i])
	}
	p.view.onZoom = func(zoom float64) {
		preset := false
		for i, z := range previewZooms {
			importance := widget.MediumImportance
			if z.zoom == zoom {
				importance, preset = widget.HighImportance, true
			}
			if buttons[i].Importance != importance {
				buttons[i].Importance = importance
				buttons[i].Refresh()
			}
		}
		text := ""
		if !preset {
			text = fmt.Sprintf(zoomPercentFormat, percent*zoom)
		}
		percentage.SetText(text)
	}
	p.view.setZoom(zoomFit)
	return row
}

// open shows the first frame of the clip at path instead of the one before.
// Until ffmpeg is found it shows only the name. Call it on the UI thread.
func (p *previewPane) open(path string) {
	p.clear()
	p.name.SetText(filepath.Base(path))
	p.content.Show()
	if p.u.toolErr != nil || p.u.tools.FFmpeg == "" {
		return
	}
	p.note.SetText(previewLoading)
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	src := p.u.source()
	go func() {
		preview, err := convert.LoadPreview(ctx, src, path)
		var player *convert.Player
		var playerErr error
		if err == nil {
			player, playerErr = preview.OpenPlayer()
		}
		fyne.Do(func() {
			if ctx.Err() != nil { // another clip was selected
				if player != nil {
					_ = player.Close() // only read, so nothing can be lost
				}
				return
			}
			if player != nil {
				p.timeline.open(player)
			}
			p.loaded(preview, err)
			if playerErr != nil {
				p.note.SetText(fmt.Sprintf(noTimelineFormat, playerErr))
			}
		})
	}()
}

// clear shows no clip.
func (p *previewPane) clear() {
	p.cancel()
	p.timeline.close()
	p.stopCalculating()
	p.preview = nil
	p.view.setPreview(nil)
	p.view.setRestored(nil)
	p.result.SetText("")
	p.note.SetText("")
	p.content.Hide()
}

// loaded shows the frame, or why there is none.
func (p *previewPane) loaded(preview *convert.Preview, err error) {
	if err != nil {
		p.note.SetText(fmt.Sprintf(previewErrorFormat, err))
		return
	}
	p.note.SetText(previewNote)
	p.showFrame(preview)
}

// showFrame shows preview, another frame of the clip, next to what the
// settings leave of it.
func (p *previewPane) showFrame(preview *convert.Preview) {
	p.stopCalculating()
	p.preview = preview
	p.view.setPreview(preview)
	p.follow()
}

// isShowing reports whether all of the frame is shown, not a draft.
func (p *previewPane) isShowing(frame int) bool {
	return p.view.view.Draft == nil && p.preview != nil && p.preview.Frame() == frame
}

// showDraft shows d until the next showFrame.
func (p *previewPane) showDraft(d *prr.Draft) {
	if p.preview == nil {
		return
	}
	p.stopCalculating()
	p.result.SetText("")
	p.view.setDraft(d)
}

// fail says why a frame cannot be shown.
func (p *previewPane) fail(err error) { p.note.SetText(fmt.Sprintf(previewErrorFormat, err)) }

// follow takes over the settings' choices.
func (p *previewPane) follow() {
	if p.preview == nil {
		return // loaded calls it again
	}
	p.view.setCrop(p.u.selectedCrop())
	exposure := 0.0 // ProRes RAW keeps the clip's own
	if p.u.selectedFormat() == convert.FormatCinemaDNG {
		exposure = exposureByLabel(p.u.exposure.Selected)
	}
	p.view.setExposure(exposure)
	if p.view.view.Draft != nil {
		return // showFrame calls it again
	}
	setting, err := p.u.previewSetting()
	if err != nil {
		p.show(setting, convert.RestoredFrame{}, err)
		return
	}
	if p.calculated != setting {
		p.calculate(setting)
	}
}

// calculate compresses the loaded frame in the background and shows the
// result.
func (p *previewPane) calculate(setting previewSetting) {
	p.stopCalculating()
	ctx, cancel := context.WithCancel(context.Background())
	p.calculated, p.stop = setting, cancel
	request, preview := p.latest.Load(), p.preview
	p.view.setRestored(nil)
	p.result.SetText(previewCalculating)
	p.work.Add(1)
	go func() {
		defer p.work.Done()
		defer cancel()
		p.calculating.Lock()
		defer p.calculating.Unlock()
		if p.latest.Load() != request {
			return
		}
		restored, err := setting.restore(ctx, preview)
		fyne.Do(func() {
			if p.latest.Load() == request {
				p.show(setting, restored, err)
			}
		})
	}()
}

// stopCalculating ends a running calculation or, where that is not
// possible, drops its result.
func (p *previewPane) stopCalculating() {
	p.latest.Add(1)
	if p.stop != nil {
		p.stop()
	}
	p.calculated = previewSetting{format: noFormat}
}

// noFormat is no convert.Format: nothing has been calculated.
const noFormat convert.Format = -1

// show shows what setting leaves of the frame, or why that is not known.
func (p *previewPane) show(setting previewSetting, restored convert.RestoredFrame, err error) {
	if err != nil {
		p.stopCalculating()
		p.view.setRestored(nil)
		p.result.SetText(fmt.Sprintf(previewErrorFormat, err))
		return
	}
	text := fmt.Sprintf(previewSizeFormat, setting.label(), float64(restored.Size)/bytesPerMB)
	if restored.Limited {
		text += setting.limitedNote()
	}
	p.result.SetText(text)
	p.view.setRestored(&restored.Restored)
}

// previewView draws the frame. Dragging moves the split, or, away from it,
// the zoomed picture.
type previewView struct {
	widget.BaseWidget
	raster  *canvas.Raster
	preview *convert.Preview
	view    convert.View
	// pixelWidth and pixelHeight are the size last drawn, in screen pixels.
	pixelWidth, pixelHeight int
	drag                    dragTarget
	// overSplit is whether the pointer is close enough to grab the split.
	overSplit bool
	// pointer is where the pointer is, if it is over the widget (hovered).
	pointer fyne.Position
	hovered bool
	// onZoom is told every new zoom.
	onZoom func(zoom float64)
}

// dragTarget is what the current drag moves.
type dragTarget int

const (
	dragNone dragTarget = iota
	dragSplit
	dragPicture
)

func newPreviewView() *previewView {
	v := &previewView{view: convert.View{Split: splitStart, CenterX: centreOfFrame, CenterY: centreOfFrame}}
	v.raster = canvas.NewRaster(v.draw)
	v.ExtendBaseWidget(v)
	return v
}

// CreateRenderer implements fyne.Widget.
func (v *previewView) CreateRenderer() fyne.WidgetRenderer {
	return widget.NewSimpleRenderer(v.raster)
}

// MinSize implements fyne.Widget.
func (v *previewView) MinSize() fyne.Size { return fyne.NewSize(previewMinWidth, previewMinHeight) }

func (v *previewView) draw(w, h int) image.Image {
	v.pixelWidth, v.pixelHeight = w, h
	if v.preview == nil {
		return image.NewRGBA(image.Rect(0, 0, w, h))
	}
	img := v.preview.Render(w, h, v.view)
	if v.view.Draft != nil {
		return img // the same on both sides
	}
	split := int(v.view.Split * float64(w))
	line := image.Rect(split-splitLine/2, 0, split+splitLine/2, h).Intersect(img.Rect)
	for y := line.Min.Y; y < line.Max.Y; y++ {
		row := img.Pix[img.PixOffset(line.Min.X, y):img.PixOffset(line.Max.X, y)]
		for i := range row {
			row[i] = math.MaxUint8 // white
		}
	}
	return img
}

// Dragged implements fyne.Draggable.
func (v *previewView) Dragged(e *fyne.DragEvent) {
	width := v.Size().Width
	if v.preview == nil || width <= 0 {
		return
	}
	if v.drag == dragNone {
		v.drag = dragPicture
		if v.nearSplit(e.Position.X-e.Dragged.DX) || v.view.Zoom == zoomFit {
			v.drag = dragSplit
		}
	}
	if v.drag == dragSplit {
		v.view.Split = float64(min(max(e.Position.X/width, 0), 1))
	} else {
		v.pan(e.Dragged)
	}
	v.raster.Refresh()
}

// DragEnd implements fyne.Draggable.
func (v *previewView) DragEnd() { v.drag = dragNone }

// nearSplit reports whether x, in the widget's units, is close enough to
// the split to grab it.
func (v *previewView) nearSplit(x float32) bool {
	return math.Abs(float64(x)-v.view.Split*float64(v.Size().Width)) <= splitGrab
}

// Cursor implements desktop.Cursorable: arrows to both sides on the split.
func (v *previewView) Cursor() desktop.Cursor {
	if v.overSplit || v.drag == dragSplit {
		return desktop.HResizeCursor
	}
	return desktop.DefaultCursor
}

// MouseIn implements desktop.Hoverable.
func (v *previewView) MouseIn(e *desktop.MouseEvent) { v.MouseMoved(e) }

// MouseMoved implements desktop.Hoverable.
func (v *previewView) MouseMoved(e *desktop.MouseEvent) {
	v.pointer, v.hovered = e.Position, true
	v.overSplit = v.preview != nil && v.nearSplit(e.Position.X)
}

// MouseOut implements desktop.Hoverable.
func (v *previewView) MouseOut() { v.overSplit, v.hovered = false, false }

// Scrolled implements fyne.Scrollable: it moves the zoomed picture or, with
// one of zoomKeys held, zooms.
func (v *previewView) Scrolled(e *fyne.ScrollEvent) {
	var held fyne.KeyModifier
	if d, ok := fyne.CurrentApp().Driver().(desktop.Driver); ok {
		held = d.CurrentKeyModifiers()
	}
	if held&zoomKeys == 0 {
		v.pan(e.Scrolled)
		return
	}
	// macOS turns scrolling with Shift sideways.
	distance := e.Scrolled.DY
	if distance == 0 {
		distance = e.Scrolled.DX
	}
	v.zoomBy(math.Exp(float64(distance)*scrollZoomRate), e.Position)
}

// pinched zooms by factor where the pointer is, if it is over the picture.
func (v *previewView) pinched(factor float64) {
	if v.hovered {
		v.zoomBy(factor, v.pointer)
	}
}

// zoomBy magnifies the picture by factor around the point at.
func (v *previewView) zoomBy(factor float64, at fyne.Position) {
	if v.preview == nil || v.Size().Width <= 0 {
		return
	}
	scale := v.pixelScale()
	v.view = v.preview.ZoomAt(v.view, v.pixelWidth, v.pixelHeight, float64(at.X)*scale, float64(at.Y)*scale, factor)
	v.onZoom(v.view.Zoom)
	v.raster.Refresh()
}

// pan moves the zoomed picture.
func (v *previewView) pan(by fyne.Delta) {
	if v.preview == nil || v.Size().Width <= 0 || v.view.Zoom == zoomFit {
		return
	}
	scale := v.pixelScale()
	v.view = v.preview.Pan(v.view, v.pixelWidth, v.pixelHeight, float64(by.DX)*scale, float64(by.DY)*scale)
	v.raster.Refresh()
}

// pixelScale is the screen pixels per unit of the widget's size.
func (v *previewView) pixelScale() float64 { return float64(v.pixelWidth) / float64(v.Size().Width) }

func (v *previewView) setPreview(p *convert.Preview) {
	v.preview, v.view.Draft = p, nil
	v.raster.Refresh()
}

func (v *previewView) setDraft(d *prr.Draft) {
	v.view.Draft, v.view.Restored = d, nil
	v.raster.Refresh()
}

func (v *previewView) setCrop(c convert.Crop) {
	v.view.Crop = c
	v.raster.Refresh()
}

func (v *previewView) setRestored(r *dng.Restored) {
	v.view.Restored = r
	v.raster.Refresh()
}

func (v *previewView) setExposure(stops float64) {
	v.view.ExposureOffset = stops
	v.raster.Refresh()
}

func (v *previewView) setZoom(zoom float64) {
	v.view.Zoom = zoom
	v.onZoom(zoom)
	v.raster.Refresh()
}
