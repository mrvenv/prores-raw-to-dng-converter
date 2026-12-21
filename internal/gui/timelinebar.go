package gui

import (
	"image/color"
	"math"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/media"
)

// Sizes of the timeline bar. The upper part is for scrubbing, the lower one
// shows the part of the clip to convert, with a handle at each end.
const (
	barMinWidth   = 200
	scrubHeight   = 16
	partHeight    = 14
	handleWidth   = 6
	playheadWidth = 2
	// handleGrab is how near a handle a drag has to start to move it.
	handleGrab = 12
	barRadius  = 3
)

// timelineBar shows where in the clip the preview is and which part is to be
// converted. It only reports what the user drags; its owner sets it.
type timelineBar struct {
	widget.BaseWidget
	// frames is the length of the clip; 0 while there is none.
	frames, current int
	// first and last are the ends of the part, both in it.
	first, last int
	// locked keeps the part as it is.
	locked bool
	drag   barDrag
	over   bool // the pointer is on a handle

	// onSeek is told the frame to show; settled is false while dragging.
	onSeek func(frame int, settled bool)
	// onPart is told the new part when a handle is let go.
	onPart func(r media.Range)
}

// barDrag is what the current drag moves.
type barDrag int

const (
	barDragNone barDrag = iota
	barDragPlayhead
	barDragFirst
	barDragLast
)

func newTimelineBar() *timelineBar {
	b := &timelineBar{}
	b.ExtendBaseWidget(b)
	return b
}

// setPart shows r of a clip of the given length.
func (b *timelineBar) setPart(frames int, r media.Range) {
	b.frames, b.first, b.last = frames, r.First, r.First+max(r.Frames(frames), 1)-1
	b.Refresh()
}

func (b *timelineBar) setCurrent(frame int) {
	b.current = frame
	b.Refresh()
}

// MinSize implements fyne.Widget.
func (b *timelineBar) MinSize() fyne.Size { return fyne.NewSize(barMinWidth, scrubHeight+partHeight) }

// left is where a frame starts.
func (b *timelineBar) left(frame int) float32 {
	return b.Size().Width * float32(frame) / float32(max(b.frames, 1))
}

// boundary is the number of frames before x, to the nearest.
func (b *timelineBar) boundary(x float32) int {
	return int(math.Round(float64(x) / float64(max(b.Size().Width, 1)) * float64(b.frames)))
}

// frameAt is the frame drawn at x.
func (b *timelineBar) frameAt(x float32) int {
	frame := int(math.Floor(float64(x) / float64(max(b.Size().Width, 1)) * float64(b.frames)))
	return min(max(frame, 0), max(b.frames-1, 0))
}

// handleAt is the handle at the given place, the nearer one if both are.
func (b *timelineBar) handleAt(at fyne.Position) barDrag {
	if b.locked || b.frames == 0 || at.Y < scrubHeight {
		return barDragNone
	}
	distance := func(edge float32) float64 { return math.Abs(float64(at.X - edge)) }
	toFirst, toLast := distance(b.left(b.first)), distance(b.left(b.last+1))
	switch {
	case min(toFirst, toLast) > handleGrab:
		return barDragNone
	case toFirst < toLast:
		return barDragFirst
	default:
		return barDragLast
	}
}

// Tapped implements fyne.Tappable.
func (b *timelineBar) Tapped(e *fyne.PointEvent) {
	if b.frames > 0 {
		b.onSeek(b.frameAt(e.Position.X), true)
	}
}

// Dragged implements fyne.Draggable.
func (b *timelineBar) Dragged(e *fyne.DragEvent) {
	if b.frames == 0 {
		return
	}
	if b.drag == barDragNone {
		b.drag = b.handleAt(e.Position.SubtractXY(e.Dragged.DX, e.Dragged.DY))
		if b.drag == barDragNone {
			b.drag = barDragPlayhead
		}
	}
	switch b.drag {
	case barDragFirst:
		b.first = min(max(b.boundary(e.Position.X), 0), b.last)
		b.onSeek(b.first, false)
	case barDragLast:
		b.last = min(max(b.boundary(e.Position.X)-1, b.first), b.frames-1)
		b.onSeek(b.last, false)
	default:
		b.onSeek(b.frameAt(e.Position.X), false)
	}
	b.Refresh()
}

// DragEnd implements fyne.Draggable.
func (b *timelineBar) DragEnd() {
	moved := b.drag
	b.drag = barDragNone
	if b.frames == 0 {
		return // the clip was closed meanwhile
	}
	if moved == barDragFirst || moved == barDragLast {
		b.onPart(media.Range{First: b.first, Count: b.last - b.first + 1})
	}
	b.onSeek(b.current, true)
}

// Cursor implements desktop.Cursorable: arrows to both sides on a handle.
func (b *timelineBar) Cursor() desktop.Cursor {
	if b.over || b.drag == barDragFirst || b.drag == barDragLast {
		return desktop.HResizeCursor
	}
	return desktop.DefaultCursor
}

// MouseIn implements desktop.Hoverable.
func (b *timelineBar) MouseIn(e *desktop.MouseEvent) { b.MouseMoved(e) }

// MouseMoved implements desktop.Hoverable.
func (b *timelineBar) MouseMoved(e *desktop.MouseEvent) {
	b.over = b.handleAt(e.Position) != barDragNone
}

// MouseOut implements desktop.Hoverable.
func (b *timelineBar) MouseOut() { b.over = false }

// CreateRenderer implements fyne.Widget.
func (b *timelineBar) CreateRenderer() fyne.WidgetRenderer {
	r := &barRenderer{bar: b}
	for _, rect := range []**canvas.Rectangle{&r.track, &r.whole, &r.part, &r.first, &r.last, &r.playhead} {
		*rect = canvas.NewRectangle(color.Transparent)
		(*rect).CornerRadius = barRadius
		r.objects = append(r.objects, *rect)
	}
	r.playhead.CornerRadius = 0
	r.Refresh()
	return r
}

// barRenderer draws a timelineBar.
type barRenderer struct {
	bar *timelineBar
	// track is for scrubbing; below it whole is the clip and part what is
	// kept of it, with the handles first and last.
	track, whole, part, first, last, playhead *canvas.Rectangle
	objects                                   []fyne.CanvasObject
}

// Layout implements fyne.WidgetRenderer.
func (r *barRenderer) Layout(size fyne.Size) {
	place := func(o fyne.CanvasObject, x, y, w, h float32) {
		o.Move(fyne.NewPos(x, y))
		o.Resize(fyne.NewSize(w, h))
	}
	b := r.bar
	from, to := b.left(b.first), b.left(b.last+1)
	const gap = 2 // between the two rows
	place(r.track, 0, 0, size.Width, scrubHeight-gap)
	place(r.whole, 0, scrubHeight, size.Width, partHeight)
	place(r.part, from, scrubHeight, to-from, partHeight)
	place(r.first, from, scrubHeight, handleWidth, partHeight)
	place(r.last, max(to-handleWidth, from), scrubHeight, handleWidth, partHeight)
	middle := (b.left(b.current) + b.left(b.current+1)) / 2
	place(r.playhead, min(max(middle-playheadWidth/2, 0), size.Width-playheadWidth), 0, playheadWidth, size.Height)
}

// MinSize implements fyne.WidgetRenderer.
func (r *barRenderer) MinSize() fyne.Size { return r.bar.MinSize() }

// Refresh implements fyne.WidgetRenderer.
func (r *barRenderer) Refresh() {
	for rect, name := range map[*canvas.Rectangle]fyne.ThemeColorName{
		r.track: theme.ColorNameInputBackground, r.whole: theme.ColorNameInputBackground, r.part: theme.ColorNameSelection,
		r.first: theme.ColorNamePrimary, r.last: theme.ColorNamePrimary, r.playhead: theme.ColorNameForeground,
	} {
		rect.FillColor = theme.Color(name)
	}
	r.Layout(r.bar.Size())
	for _, o := range r.objects {
		o.Refresh()
	}
}

// Objects implements fyne.WidgetRenderer.
func (r *barRenderer) Objects() []fyne.CanvasObject { return r.objects }

// Destroy implements fyne.WidgetRenderer.
func (r *barRenderer) Destroy() {}
