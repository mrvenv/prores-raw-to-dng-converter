package gui

import (
	"bytes"
	"context"
	"encoding/binary"
	"io"
	"math"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver/desktop"
	"fyne.io/fyne/v2/test"

	"rawconv/internal/convert"
	"rawconv/internal/dng"
	"rawconv/internal/media"
)

const testFrameSide = 64

// oneFrameSource is a clip of one even frame, from the given camera.
type oneFrameSource struct{ maker, model string }

type byteStream struct{ io.Reader }

func (byteStream) Wait() error { return nil }

func (s oneFrameSource) ProbeFile(context.Context, string) (media.Probe, error) {
	return media.Probe{Codec: media.ProResRAWCodec, FormatTags: map[string]string{
		"com.apple.quicktime.make": s.maker, "com.apple.quicktime.model": s.model,
	}}, nil
}

// Packets returns a header laid out as prr.ParseHeader reads it, with an
// identity colour matrix, white balance 1 and gain 1.
func (oneFrameSource) Packets(context.Context, string, media.Range) (media.Stream, error) {
	pkt := make([]byte, 96)
	be := binary.BigEndian
	be.PutUint32(pkt, uint32(len(pkt)))
	copy(pkt[4:], "prrf")
	be.PutUint16(pkt[8:], 88)
	be.PutUint16(pkt[16:], testFrameSide)
	be.PutUint16(pkt[18:], testFrameSide)
	be.PutUint16(pkt[26:], 4096)
	for _, offset := range []int{28, 32, 36, 52, 68, 72} {
		be.PutUint32(pkt[offset:], math.Float32bits(1))
	}
	return byteStream{bytes.NewReader(pkt)}, nil
}

func (oneFrameSource) Frames(context.Context, string, media.Range) (media.Stream, error) {
	frame := bytes.Repeat([]byte{0, 4}, testFrameSide*testFrameSide) // 1024, a dark grey
	return byteStream{bytes.NewReader(frame)}, nil
}

func (oneFrameSource) ExtractAudio(context.Context, media.AudioRequest) error { return nil }

// openTestPreview opens the preview of a clip from the given camera.
func openTestPreview(t *testing.T, maker, model string) (*ui, *previewPane) {
	t.Helper()
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	preview, err := convert.LoadPreview(context.Background(), oneFrameSource{maker, model}, "clip.mov")
	if err != nil {
		t.Fatal(err)
	}
	u.preview.loaded(preview, nil)
	u.preview.work.Wait()
	return u, u.preview
}

// expectResult waits for the calculation and checks that it shows c. The
// test driver runs fyne.Do on the calling goroutine, so nothing else may
// touch the widgets until the calculation ends.
func expectResult(t *testing.T, p *previewPane, c dng.Compression) {
	t.Helper()
	p.work.Wait()
	if !strings.HasPrefix(p.result.Text, c.Label()) || p.view.view.Restored == nil {
		t.Fatalf("the preview shows %q, want %v", p.result.Text, c)
	}
}

func TestPreviewFollowsSettings(t *testing.T) {
	u, p := openTestPreview(t, "Panasonic", "DC-GH7")
	expectResult(t, p, dng.LosslessJPEG12)
	u.compression.SetSelected(dng.Uncompressed.Label())
	expectResult(t, p, dng.Uncompressed)
	u.exposure.SetSelected(exposureText(2))
	if p.view.view.ExposureOffset != 2 {
		t.Errorf("the picture has %v stops, want 2", p.view.view.ExposureOffset)
	}
	p.clear()
	if p.view.preview != nil || p.content.Visible() {
		t.Error("the preview still shows a clip")
	}
	u.compression.SetSelected(dng.LosslessJPEG.Label()) // nothing to preview
}

func TestPreviewDrag(t *testing.T) {
	_, p := openTestPreview(t, "", "")
	v := p.view
	v.Resize(fyne.NewSize(400, 200))
	v.draw(800, 400)
	drag := func(x, dx float32) {
		e := &fyne.DragEvent{Dragged: fyne.NewDelta(dx, 0)}
		e.Position = fyne.NewPos(x, 100)
		v.Dragged(e)
		v.DragEnd()
	}
	drag(100, 2)
	if v.view.Split != 0.25 {
		t.Errorf("split %v, want 0.25", v.view.Split)
	}
	v.setZoom(50) // 800 pixels show 16 of the 64 sensels
	drag(300, -50)
	if v.view.Split != 0.25 || v.view.CenterX != 0.53125 {
		t.Errorf("split %v, centre %v: want the picture moved by 2 sensels", v.view.Split, v.view.CenterX)
	}
	drag(125, 25)
	if v.view.Split != 0.3125 {
		t.Errorf("split %v, want 0.3125", v.view.Split)
	}
}

func TestPreviewSplitShowsItCanBeMoved(t *testing.T) {
	_, p := openTestPreview(t, "", "")
	v := p.view
	v.Resize(fyne.NewSize(400, 200))
	move := func(x float32) {
		e := &desktop.MouseEvent{}
		e.Position = fyne.NewPos(x, 100)
		v.MouseMoved(e)
	}
	move(200)
	if v.Cursor() != desktop.HResizeCursor {
		t.Error("nothing shows that the split can be moved")
	}
	move(50)
	if v.Cursor() != desktop.DefaultCursor {
		t.Error("the split is marked away from it")
	}
	move(200)
	v.MouseOut()
	if v.overSplit {
		t.Error("the split is still marked after the pointer left")
	}
}

func TestPreviewZoom(t *testing.T) {
	_, p := openTestPreview(t, "", "")
	v := p.view
	v.Resize(fyne.NewSize(400, 200))
	v.draw(800, 400) // fits at 6.25 pixels a sensel
	corner := &desktop.MouseEvent{}
	corner.Position = fyne.NewPos(100, 0)
	v.pinched(1.2)
	if v.view.Zoom != zoomFit {
		t.Error("a pinch elsewhere zoomed the picture")
	}
	v.MouseMoved(corner)
	v.pinched(1.2)
	if math.Abs(v.view.Zoom-7.5) > 1e-9 || v.view.CenterY >= centreOfFrame {
		t.Errorf("zoom %v, centre %v: want 7.5 around the top", v.view.Zoom, v.view.CenterY)
	}
	before := v.view.CenterY
	v.Scrolled(&fyne.ScrollEvent{Scrolled: fyne.NewDelta(0, -20)})
	if v.view.Zoom == zoomFit || v.view.CenterY <= before {
		t.Error("scrolling does not move the picture")
	}
	v.pinched(0.1)
	if v.view.Zoom != zoomFit {
		t.Errorf("zoom %v, want the whole frame", v.view.Zoom)
	}
}
