package main

import (
	"context"
	"fmt"
	"image"
	"math"
	"path/filepath"
	"slices"
	"sync"
	"sync/atomic"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/layout"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
	"rawconv/internal/dng"
	"rawconv/internal/transrate"
)

// Preview window sizes.
const (
	previewWidth     = 1000
	previewHeight    = 660
	previewMinWidth  = 480
	previewMinHeight = 270
	// splitGrab is how near the split a drag has to start to move it
	// instead of the zoomed picture.
	splitGrab = 24
	// splitLine is the width of the line on the split.
	splitLine = 2
	// splitStart puts the split in the middle.
	splitStart = 0.5
)

// Preview window text.
const (
	previewLabel       = "Preview"
	previewTitleFormat = "Preview: %s"
	previewLoading     = "Reading the first frame…"
	previewOriginal    = "Original"
	previewCalculating = "Calculating…"
	previewSizeFormat  = "%s, %.1f MB a frame"
	previewErrorFormat = "cannot preview: %v"
	previewLimited     = " (limited by noise)"
	previewCoarsest    = " (cannot get smaller)"
	previewNote        = "First frame. Colours are close to the result, but DaVinci Resolve may show them differently."
	zoomLabel          = "Zoom:"
	bytesPerMB         = 1e6
	centreOfFrame      = 0.5
	zoomFitLabel       = "Fit"
	zoomOneToOneLabel  = "100%"
	zoomTwoTimesLabel  = "200%"
	zoomTwoTimes       = 2
	zoomOneToOne       = 1
	zoomFit            = 0 // convert.View's "whole frame"
)

// previewZooms are the zooms the preview offers, in its order.
var previewZooms = []struct {
	label string
	zoom  float64
}{{zoomFitLabel, zoomFit}, {zoomOneToOneLabel, zoomOneToOne}, {zoomTwoTimesLabel, zoomTwoTimes}}

// previewWindow compares a clip's first frame with what the chosen
// compression leaves of it. Its menus are the main window's: a choice made
// in one shows in the other.
type previewWindow struct {
	u           *ui
	win         fyne.Window
	view        *previewView
	compression *widget.Select
	exposure    *widget.Select
	target      *widget.SelectEntry
	// dngSettings or rawSettings show, as in the main window.
	dngSettings, rawSettings *fyne.Container
	result                   *widget.Label
	note                     *widget.Label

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
	// work counts the running calculations. The window does not wait for
	// them when it closes: they end by themselves and their result is dropped.
	work sync.WaitGroup
}

// previewSetting is what decides how the right side looks.
type previewSetting struct {
	format      convert.Format
	compression dng.Compression  // for CinemaDNG
	target      transrate.Target // for ProRes RAW
}

// restore is what the setting leaves of the frame.
func (s previewSetting) restore(ctx context.Context, p *convert.Preview) (convert.RestoredFrame, error) {
	if s.format == convert.FormatProResRAW {
		return p.RestoreProResRAW(ctx, s.target)
	}
	return p.Restore(s.compression)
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

// previewSetting is the main window's choice. The error is about the size
// typed for ProRes RAW.
func (u *ui) previewSetting() (previewSetting, error) {
	opt, err := u.options("")
	return previewSetting{opt.Format, opt.Compression, opt.Target}, err
}

// openPreview shows the first frame of the clip at path, replacing the
// preview that is open. Call it on the UI thread.
func (u *ui) openPreview(path string) {
	if u.toolErr != nil || u.tools.FFmpeg == "" {
		return
	}
	if u.preview != nil {
		u.preview.win.Close()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := newPreviewWindow(u, path, cancel)
	u.preview = p
	p.win.Show()
	tools := u.tools
	go func() {
		preview, err := convert.LoadPreview(ctx, tools, path)
		fyne.Do(func() {
			if ctx.Err() == nil { // else the window is closed
				p.loaded(preview, err)
			}
		})
	}()
}

func newPreviewWindow(u *ui, path string, cancel context.CancelFunc) *previewWindow {
	p := &previewWindow{
		u: u, win: u.app.NewWindow(fmt.Sprintf(previewTitleFormat, filepath.Base(path))),
		calculated: previewSetting{format: noFormat},
		view:       newPreviewView(), result: widget.NewLabel(""), note: widget.NewLabel(previewLoading), cancel: cancel,
	}
	p.note.Truncation = fyne.TextTruncateEllipsis
	p.compression = mirrorSelect(u.compression)
	p.exposure = mirrorSelect(u.exposure)
	p.target = widget.NewSelectEntry(targetPresets)
	p.target.SetText(u.target.Text)
	p.target.OnChanged = func(s string) {
		if u.target.Text != s { // else the text came from the main window
			u.target.SetText(s)
		}
	}
	p.dngSettings = container.NewHBox(widget.NewLabel(compressionLabel), p.compression, widget.NewLabel(exposureLabel), p.exposure)
	p.rawSettings = targetSettings(p.target)
	showFor(u.selectedFormat(), p.dngSettings, p.rawSettings)

	labels := make([]string, len(previewZooms))
	for i, z := range previewZooms {
		labels[i] = z.label
	}
	zoom := widget.NewSelect(labels, nil)
	zoom.SetSelected(zoomFitLabel)
	zoom.OnChanged = func(label string) {
		i := slices.Index(labels, label)
		p.view.setZoom(previewZooms[i].zoom)
	}

	controls := container.NewBorder(nil, nil, nil, container.NewHBox(widget.NewLabel(zoomLabel), zoom),
		container.NewStack(p.dngSettings, p.rawSettings))
	captions := container.NewHBox(widget.NewLabel(previewOriginal), layout.NewSpacer(), p.result)
	p.win.SetContent(container.NewPadded(container.NewBorder(nil, container.NewVBox(captions, controls, p.note), nil, nil, p.view)))
	p.win.Resize(fyne.NewSize(previewWidth, previewHeight))
	p.win.SetOnClosed(p.closed)
	return p
}

// mirrorSelect is a menu with the options and choice of main that passes
// its own choice on to it; main's OnChanged calls previewWindow.follow.
func mirrorSelect(main *widget.Select) *widget.Select {
	s := widget.NewSelect(main.Options, nil)
	s.PlaceHolder = main.PlaceHolder
	s.SetSelected(main.Selected)
	s.OnChanged = func(label string) {
		if main.Selected != label { // else the choice came from main
			main.SetSelected(label)
		}
	}
	return s
}

func (p *previewWindow) closed() {
	p.cancel()
	p.stopCalculating()
	if p.u.preview == p {
		p.u.preview = nil
	}
}

// loaded shows the frame, or why there is none.
func (p *previewWindow) loaded(preview *convert.Preview, err error) {
	if err != nil {
		p.note.SetText(fmt.Sprintf(previewErrorFormat, err))
		return
	}
	p.preview = preview
	p.note.SetText(previewNote)
	p.view.setPreview(preview)
	p.follow()
}

// follow takes over the main window's choices.
func (p *previewWindow) follow() {
	if p.compression.Selected != p.u.compression.Selected {
		p.compression.SetSelected(p.u.compression.Selected)
	}
	if p.exposure.Selected != p.u.exposure.Selected {
		p.exposure.SetSelected(p.u.exposure.Selected)
	}
	if p.target.Text != p.u.target.Text {
		p.target.SetText(p.u.target.Text)
	}
	showFor(p.u.selectedFormat(), p.dngSettings, p.rawSettings)
	if p.preview == nil {
		return // loaded calls it again
	}
	setting, err := p.u.previewSetting()
	if err != nil {
		p.show(setting, convert.RestoredFrame{}, err)
		return
	}
	if p.calculated != setting {
		p.calculate(setting)
	}
	exposure := 0.0 // ProRes RAW keeps the clip's own
	if setting.format == convert.FormatCinemaDNG {
		exposure = exposureByLabel(p.exposure.Selected)
	}
	p.view.setExposure(exposure)
}

// calculate compresses the loaded frame in the background and shows the
// result.
func (p *previewWindow) calculate(setting previewSetting) {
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
func (p *previewWindow) stopCalculating() {
	p.latest.Add(1)
	if p.stop != nil {
		p.stop()
	}
	p.calculated = previewSetting{format: noFormat}
}

// noFormat is no convert.Format: nothing has been calculated.
const noFormat convert.Format = -1

// show shows what setting leaves of the frame, or why that is not known.
func (p *previewWindow) show(setting previewSetting, restored convert.RestoredFrame, err error) {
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
		scale := float64(v.pixelWidth) / float64(width)
		v.view = v.preview.Pan(v.view, v.pixelWidth, v.pixelHeight, float64(e.Dragged.DX)*scale, float64(e.Dragged.DY)*scale)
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
	v.overSplit = v.preview != nil && v.nearSplit(e.Position.X)
}

// MouseOut implements desktop.Hoverable.
func (v *previewView) MouseOut() { v.overSplit = false }

func (v *previewView) setPreview(p *convert.Preview) {
	v.preview = p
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
	v.raster.Refresh()
}
