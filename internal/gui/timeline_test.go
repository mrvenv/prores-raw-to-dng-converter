package gui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"

	"rawconv/internal/convert"
	"rawconv/internal/media"
	"rawconv/internal/mov"
	"rawconv/internal/testclip"
)

const timelineFrames = 10

// timedSource is a movieSource with a frame rate.
type timedSource struct{ movieSource }

func (timedSource) ProbeFile(context.Context, string) (media.Probe, error) {
	return media.Probe{
		Codec: media.ProResRAWCodec, Width: testclip.Standard.Width, Height: testclip.Standard.Height,
		Frames: timelineFrames, FrameRateN: 100, FrameRateD: 1,
	}, nil
}

// openTestTimeline selects a clip of timelineFrames frames.
func openTestTimeline(t *testing.T) (*ui, *timeline) {
	t.Helper()
	u := newTestUI(t)
	var packets [][]byte
	for i := range timelineFrames {
		f := testclip.Standard
		f.Seed = uint64(i)
		packets = append(packets, testclip.Packet(f))
	}
	path := filepath.Join(t.TempDir(), "clip.mov")
	if err := os.WriteFile(path, testclip.Movie(packets, testclip.Layout{Tag: mov.TagProResRAW}), 0o600); err != nil {
		t.Fatal(err)
	}
	src := timedSource{movieSource{pkt: packets[0]}}
	preview, err := convert.LoadPreview(context.Background(), src, path)
	if err != nil {
		t.Fatal(err)
	}
	player, err := preview.OpenPlayer()
	if err != nil {
		t.Fatal(err)
	}
	u.selected = &clip{path: path, status: statusDone}
	u.clips = []*clip{u.selected}
	tl := u.preview.timeline
	t.Cleanup(tl.close)
	tl.open(player)
	u.preview.loaded(preview, nil)
	rest(tl)
	return u, tl
}

// rest waits until the whole frame and its comparison are shown; see
// expectResult.
func rest(tl *timeline) {
	tl.work.Wait()
	tl.pane.work.Wait()
}

func press(tl *timeline, keys ...fyne.KeyName) {
	for _, k := range keys {
		tl.typed(&fyne.KeyEvent{Name: k})
		rest(tl)
	}
}

func TestTimelineSeeks(t *testing.T) {
	_, tl := openTestTimeline(t)
	view := tl.pane.view
	tl.seek(4, false)
	rest(tl)
	if view.view.Draft == nil || view.view.Restored != nil {
		t.Error("no draft while dragging")
	}
	tl.seek(4, true)
	rest(tl)
	if !tl.pane.isShowing(4) || view.view.Restored == nil {
		t.Error("the whole frame and the comparison did not follow")
	}
	press(tl, fyne.KeyRight, fyne.KeyRight, fyne.KeyLeft)
	if tl.frame != 5 || !tl.pane.isShowing(5) {
		t.Errorf("at frame %d, want 5", tl.frame)
	}
	tl.seek(99, true)
	rest(tl)
	if tl.frame != timelineFrames-1 {
		t.Errorf("at frame %d after the end", tl.frame)
	}
}

func TestTimelinePart(t *testing.T) {
	u, tl := openTestTimeline(t)
	tl.seek(3, true)
	rest(tl)
	press(tl, fyne.KeyI)
	tl.seek(6, true)
	rest(tl)
	press(tl, fyne.KeyO)
	want := media.Range{First: 3, Count: 4}
	if u.selected.part != want || u.selected.status != statusQueued || tl.part.Text != "4–7, 4 frames" {
		t.Errorf("%+v, %s, %q", u.selected.part, u.selected.status, tl.part.Text)
	}
	tl.seek(8, true) // a start past the end
	rest(tl)
	press(tl, fyne.KeyI)
	if got := u.selected.part; got != (media.Range{First: 8, Count: 2}) {
		t.Errorf("%+v", got)
	}
	u.setBusy(true)
	press(tl, fyne.KeyO)
	if !tl.setStart.Disabled() || u.selected.part.Count != 2 {
		t.Error("the part can be changed while converting")
	}
	u.setBusy(false)
	tl.whole.OnTapped()
	rest(tl)
	if !u.selected.part.IsWhole() || !tl.whole.Disabled() {
		t.Error("the clip is not whole again")
	}
}

func TestTimelineHandles(t *testing.T) {
	u, tl := openTestTimeline(t)
	bar := tl.bar
	bar.Resize(fyne.NewSize(400, bar.MinSize().Height)) // 40 a frame
	drag := func(from, to, y float32) {
		e := &fyne.DragEvent{Dragged: fyne.NewDelta(to-from, 0)}
		e.Position = fyne.NewPos(to, y)
		bar.Dragged(e)
		rest(tl)
		bar.DragEnd()
		rest(tl)
	}
	const lower, upper = scrubHeight + 2, 2
	drag(2, 122, lower)
	drag(398, 278, lower)
	if want := (media.Range{First: 3, Count: 4}); u.selected.part != want {
		t.Errorf("%+v, want %+v", u.selected.part, want)
	}
	drag(120, 210, upper)
	if tl.frame != 5 || u.selected.part.First != 3 {
		t.Errorf("frame %d, part %+v: scrubbing moved a handle", tl.frame, u.selected.part)
	}
}

func TestTimelinePlaysPart(t *testing.T) {
	_, tl := openTestTimeline(t)
	tl.choosePart(media.Range{First: 2, Count: 5})
	rest(tl)
	tl.togglePlaying()
	rest(tl)
	if tl.stopPlaying != nil || tl.frame != 6 || !tl.pane.isShowing(6) {
		t.Errorf("stopped at frame %d, want 6, the last one of the part", tl.frame)
	}
}

func TestStrengthAndCropReachOptions(t *testing.T) {
	u := newTestUI(t)
	u.format.SetSelected(convert.FormatProResRAW.Label())
	if u.keepTexture.strength.Visible() {
		t.Error("a strength is offered for a filter that is off")
	}
	u.keepTexture.check.SetChecked(true)
	u.keepTexture.slider.SetValue(150)
	u.keepTexture.slider.OnChangeEnded(150)
	u.crop.SetSelected("16:9")
	opt, err := u.options("")
	if err != nil || opt.Texture != 150 || opt.Crop.String() != "16:9" {
		t.Errorf("texture %d, crop %v, %v", opt.Texture, opt.Crop, err)
	}
	prefs := u.app.Preferences()
	if prefs.Float(prefTexture) != 150 || prefs.String(prefCrop) != "16:9" {
		t.Error("the choice is not remembered")
	}
	u.target.SetText("lossless")
	if opt, err := u.options(""); err != nil || opt.Texture != 0 || opt.Validate() != nil {
		t.Errorf("lossless with texture %d, %v", opt.Texture, err)
	}
}
