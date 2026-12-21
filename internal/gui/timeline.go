package gui

import (
	"context"
	"fmt"
	"sync"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
	"rawconv/internal/media"
	"rawconv/internal/prr"
)

// Timeline text.
const (
	partStartLabel   = "Set start"
	partEndLabel     = "Set end"
	partResetLabel   = "Whole clip"
	positionFormat   = "%s  ·  %d / %d"
	partFormat       = "%d–%d, %d frames"
	noTimelineFormat = "cannot play: %v"
)

const (
	// slowDrafts is how many large drafts in a row have to be late before
	// playback changes to small ones.
	slowDrafts = 3
	// onTime is the part of a frame's time that making a draft may take.
	onTime = 0.8
)

// timeline moves the preview through the clip, plays it, and picks the part
// to convert. Moving and playing show drafts; the whole frame and the
// comparison follow when the picture rests. All methods are for the UI
// thread.
type timeline struct {
	pane                    *previewPane
	bar                     *timelineBar
	play                    *widget.Button
	setStart, setEnd, whole *widget.Button
	position, part          *widget.Label
	content                 *fyne.Container

	// player is nil while there is nothing to play. ctx ends with it.
	player *convert.Player
	ctx    context.Context
	end    context.CancelFunc
	frame  int
	// drafting is whether a draft is being made, one at a time, and settled
	// whether the whole frame is wanted after it.
	drafting, settled bool
	// stopLoading ends the reading of a whole frame.
	stopLoading context.CancelFunc
	// stopPlaying is nil while paused.
	stopPlaying context.CancelFunc
	// work counts the goroutines. Closing a clip ends them, but nothing
	// waits for that: their results are dropped.
	work sync.WaitGroup
}

func newTimeline(p *previewPane) *timeline {
	t := &timeline{
		pane: p, bar: newTimelineBar(), position: widget.NewLabel(""), part: widget.NewLabel(""),
		end: func() {}, stopLoading: func() {},
	}
	t.play = widget.NewButtonWithIcon("", theme.MediaPlayIcon(), t.button(t.togglePlaying))
	t.setStart = widget.NewButton(partStartLabel, t.button(t.startHere))
	t.setEnd = widget.NewButton(partEndLabel, t.button(t.endHere))
	t.whole = widget.NewButton(partResetLabel, t.button(func() { t.choosePart(media.Range{}) }))
	t.part.Alignment = fyne.TextAlignTrailing
	t.part.Truncation = fyne.TextTruncateEllipsis
	t.bar.onSeek, t.bar.onPart = t.seek, t.choosePart
	t.content = container.NewVBox(t.bar, container.NewBorder(nil, nil,
		container.NewHBox(t.play, t.position), container.NewHBox(t.setStart, t.setEnd, t.whole), t.part))
	t.showNothing()
	return t
}

// button is what a tap does. It gives up the focus again, so that the keys
// go on working on the timeline.
func (t *timeline) button(action func()) func() {
	return func() {
		t.pane.u.win.Canvas().Unfocus()
		action()
	}
}

// open takes over player, of the clip in the preview.
func (t *timeline) open(player *convert.Player) {
	t.close()
	t.player, t.frame = player, 0
	t.ctx, t.end = context.WithCancel(context.Background())
	if player.FPS() > 0 {
		t.play.Enable()
	} else {
		t.play.Disable()
	}
	t.showPart()
	t.showPosition()
}

func (t *timeline) close() {
	t.pause()
	t.stopLoading()
	t.end()
	t.drafting = false
	t.showNothing()
	if t.player != nil {
		_ = t.player.Close() // only read, so nothing can be lost
		t.player = nil
	}
}

// showNothing leaves an empty bar, so that the preview keeps its size.
func (t *timeline) showNothing() {
	t.bar.setPart(0, media.Range{})
	t.position.SetText("")
	t.part.SetText("")
	for _, b := range []*widget.Button{t.play, t.setStart, t.setEnd, t.whole} {
		b.Disable()
	}
}

// chosen is the part of the clip to convert.
func (t *timeline) chosen() media.Range {
	if t.player == nil {
		return media.Range{}
	}
	r, ok := t.pane.u.selectedPart().Of(t.player.Frames())
	if !ok {
		return media.Range{} // the clip on the disk became shorter
	}
	return r
}

func (t *timeline) choosePart(r media.Range) {
	if t.player == nil {
		return
	}
	if r, ok := r.Of(t.player.Frames()); ok {
		t.pane.u.setSelectedPart(r)
	}
	t.showPart()
}

// startHere makes the part start at the frame shown. If that is past its
// end, the part goes on to the end of the clip.
func (t *timeline) startHere() {
	if t.player == nil {
		return
	}
	end := t.lastFrame()
	if end < t.frame {
		end = t.player.Frames() - 1
	}
	t.choosePart(media.Range{First: t.frame, Count: end - t.frame + 1})
}

// endHere makes the part end with the frame shown, and start with the clip if
// that is before its start.
func (t *timeline) endHere() {
	first := t.chosen().First
	if first > t.frame {
		first = 0
	}
	t.choosePart(media.Range{First: first, Count: t.frame - first + 1})
}

func (t *timeline) lastFrame() int {
	r := t.chosen()
	return r.First + r.Frames(t.player.Frames()) - 1
}

// showPart shows the part to convert, and whether it can be changed.
func (t *timeline) showPart() {
	if t.player == nil {
		return
	}
	r, frames := t.chosen(), t.player.Frames()
	t.bar.locked = t.pane.u.busy
	t.bar.setPart(frames, r)
	text := ""
	if !r.IsWhole() {
		text = fmt.Sprintf(partFormat, r.First+1, t.lastFrame()+1, r.Frames(frames))
	}
	t.part.SetText(text)
	enable(t.setStart, !t.pane.u.busy)
	enable(t.setEnd, !t.pane.u.busy)
	enable(t.whole, !t.pane.u.busy && !r.IsWhole())
}

func (t *timeline) showPosition() {
	t.bar.setCurrent(t.frame)
	t.position.SetText(fmt.Sprintf(positionFormat, t.player.Timecode(t.frame), t.frame+1, t.player.Frames()))
}

// seek shows a frame: a draft at once, and all of it if settled.
func (t *timeline) seek(frame int, settled bool) {
	if t.player == nil {
		return
	}
	t.stop()
	t.stopLoading()
	t.frame, t.settled = min(max(frame, 0), t.player.Frames()-1), settled
	t.showPosition()
	if t.pane.isShowing(t.frame) {
		return
	}
	t.draft()
}

// step moves by a number of frames.
func (t *timeline) step(by int) { t.seek(t.frame+by, true) }

// draft makes a draft of the current frame, unless one is being made: that
// goes on with the frame wanted by then.
func (t *timeline) draft() {
	if t.drafting {
		return
	}
	t.drafting = true
	ctx, player, frame := t.ctx, t.player, t.frame
	t.work.Add(1)
	go func() {
		defer t.work.Done()
		d, err := player.Draft(ctx, frame, prr.DraftLarge)
		fyne.Do(func() {
			if ctx.Err() == nil { // else the clip was closed
				t.drafted(frame, d, err)
			}
		})
	}()
}

func (t *timeline) drafted(frame int, d *prr.Draft, err error) {
	t.drafting = false
	if t.stopPlaying != nil {
		return // playback shows its own
	}
	if err != nil {
		t.pane.fail(err)
		return
	}
	if !t.pane.isShowing(t.frame) {
		t.pane.showDraft(d)
	}
	if frame != t.frame {
		t.draft()
	} else if t.settled {
		t.load()
	}
}

// load reads all of the current frame.
func (t *timeline) load() {
	t.stopLoading()
	ctx, cancel := context.WithCancel(t.ctx)
	t.stopLoading = cancel
	player, frame, preview := t.player, t.frame, t.pane.preview
	t.work.Add(1)
	go func() {
		defer t.work.Done()
		at, err := preview.At(ctx, player, frame)
		fyne.Do(func() {
			if ctx.Err() != nil {
				return // another frame or clip is wanted
			}
			if err != nil {
				t.pane.fail(err)
				return
			}
			t.pane.showFrame(at)
		})
	}()
}

func (t *timeline) togglePlaying() {
	if t.stopPlaying != nil {
		t.pause()
		return
	}
	t.start()
}

// start plays the chosen part from the current frame, or from its start if
// that is outside of it or its end.
func (t *timeline) start() {
	if t.player == nil || t.player.FPS() <= 0 {
		return
	}
	first, last := t.chosen().First, t.lastFrame()
	if t.frame < first || t.frame >= last {
		t.frame = first
	}
	t.stopLoading()
	ctx, cancel := context.WithCancel(t.ctx)
	t.stopPlaying = cancel
	t.play.SetIcon(theme.MediaPauseIcon())
	t.showPosition()
	run := playback{player: t.player, first: t.frame, last: last, show: func(frame int, d *prr.Draft) {
		fyne.DoAndWait(func() {
			if ctx.Err() == nil {
				t.frame = frame
				t.showPosition()
				t.pane.showDraft(d)
			}
		})
	}}
	t.work.Add(1)
	go func() {
		defer t.work.Done()
		err := run.run(ctx)
		fyne.Do(func() {
			if ctx.Err() != nil {
				return // stopped already
			}
			t.pause()
			if err != nil {
				t.pane.fail(err)
			}
		})
	}()
}

// pause stops playing and shows all of the frame it stopped at.
func (t *timeline) pause() {
	if t.stop() {
		t.seek(t.frame, true)
	}
}

// stop stops playing and reports whether it was.
func (t *timeline) stop() bool {
	if t.stopPlaying == nil {
		return false
	}
	t.stopPlaying()
	t.stopPlaying = nil
	t.play.SetIcon(theme.MediaPlayIcon())
	return true
}

// typed handles the keys that work on the timeline and reports whether e was
// one: Space plays, the arrows go one frame, I and O set the ends.
func (t *timeline) typed(e *fyne.KeyEvent) bool {
	if t.player == nil {
		return false
	}
	switch e.Name {
	case fyne.KeySpace:
		t.togglePlaying()
	case fyne.KeyLeft:
		t.step(-1)
	case fyne.KeyRight:
		t.step(1)
	case fyne.KeyI:
		t.startHere()
	case fyne.KeyO:
		t.endHere()
	default:
		return false
	}
	return true
}

// playback plays frames first to last at the speed of the clip, leaving out
// those there is no time for.
type playback struct {
	player      *convert.Player
	first, last int
	show        func(frame int, d *prr.Draft)
}

func (p playback) run(ctx context.Context) error {
	frameTime := time.Duration(float64(time.Second) / p.player.FPS())
	begin := time.Now()
	side, late := prr.DraftLarge, 0
	for frame := p.first; ; {
		started := time.Now()
		d, err := p.player.Draft(ctx, frame, side)
		if err != nil {
			return err
		}
		if float64(time.Since(started)) > onTime*float64(frameTime) {
			late++
		} else {
			late = 0
		}
		if late >= slowDrafts {
			side = prr.DraftSmall
		}
		p.show(frame, d)
		if frame == p.last {
			return nil
		}
		next := p.first + int(time.Since(begin)/frameTime)
		frame = min(max(next, frame+1), p.last)
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Until(begin.Add(time.Duration(frame-p.first) * frameTime))):
		}
	}
}
