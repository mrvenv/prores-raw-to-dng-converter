package convert

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image/color"
	"math"
	"testing"

	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
)

const previewSide = 64

// greyPreview loads a frame of one even grey, with a camera that sees red
// and blue weaker than green.
func greyPreview(t *testing.T, probe ffmpeg.Probe) *Preview {
	t.Helper()
	const r, g, b = 0.05, 0.1, 0.08
	src := newFakeSource(ffmpeg.ProResRAWCodec)
	src.probe.FormatTags = probe.FormatTags
	data := make([]byte, previewSide*previewSide*bytesPerSensel)
	for i := range previewSide * previewSide {
		v := [3]float64{r, g, b}[cfaColour(i%previewSide, i/previewSide)]
		binary.LittleEndian.PutUint16(data[i*bytesPerSensel:], uint16(testBlack+v*testRange))
	}
	src.packets.Reader = bytes.NewReader(prrfPacket(previewSide, previewSide, testRange))
	src.frames.Reader = bytes.NewReader(data)
	p, err := LoadPreview(context.Background(), src, "clip.mov")
	if err != nil {
		t.Fatal(err)
	}
	if !src.packets.waited || !src.frames.waited {
		t.Error("streams were not waited for")
	}
	return p
}

func centre(p *Preview, v View) color.RGBA {
	const size = 32
	return p.Render(size, size, v).RGBAAt(size/2, size/2)
}

func TestRenderGreyIsNeutral(t *testing.T) {
	p := greyPreview(t, ffmpeg.Probe{})
	for _, zoom := range []float64{0, 1, 2} {
		c := centre(p, View{Zoom: zoom, CenterX: 0.5, CenterY: 0.5})
		if c.A != opaque || c.G == 0 || absDiff(c.R, c.G) > 1 || absDiff(c.B, c.G) > 1 {
			t.Errorf("zoom %v: %v, want a neutral grey", zoom, c)
		}
	}
}

func absDiff(a, b uint8) int { return int(math.Abs(float64(a) - float64(b))) }

func TestRenderExposure(t *testing.T) {
	unknown := greyPreview(t, ffmpeg.Probe{})
	if a, b := centre(unknown, View{}), centre(unknown, View{ExposureOffset: 1}); b.G <= a.G {
		t.Errorf("+1 stop went from %d to %d", a.G, b.G)
	}
	gh7 := greyPreview(t, ffmpeg.Probe{FormatTags: map[string]string{keyQTMake: gh7Camera.Make, keyQTModel: gh7Camera.Model}})
	if !gh7.KnownExposure() || centre(gh7, View{}) != centre(gh7, View{ExposureOffset: 1}) {
		t.Error("the user's exposure changed a checked camera")
	}
}

func TestRenderSplit(t *testing.T) {
	p := greyPreview(t, ffmpeg.Probe{})
	black := make([]byte, previewSide*previewSide*bytesPerSensel)
	const size = 32
	img := p.Render(size, size, View{Split: 0.5, Restored: &dng.Restored{Data: black}})
	if l, r := img.RGBAAt(size/2-1, size/2), img.RGBAAt(size/2, size/2); l.G == 0 || r.G != 0 {
		t.Errorf("left %v, right %v: want the original, then the restored frame", l, r)
	}
}

func TestPanStopsAtEdges(t *testing.T) {
	p := greyPreview(t, ffmpeg.Probe{})
	const size = 32
	v := View{Zoom: 1, CenterX: 0.5, CenterY: 0.5}
	if got := p.Pan(v, size, size, 8, -8); got.CenterX != 0.375 || got.CenterY != 0.625 {
		t.Errorf("centre %v, %v, want 0.375, 0.625", got.CenterX, got.CenterY)
	}
	if got := p.Pan(v, size, size, 1000, 1000); got.CenterX != 0.25 || got.CenterY != 0.25 {
		t.Errorf("centre %v, %v past the corner, want 0.25, 0.25", got.CenterX, got.CenterY)
	}
}

func TestPreviewRestore(t *testing.T) {
	p := greyPreview(t, ffmpeg.Probe{})
	for _, c := range dng.Compressions {
		r, err := p.Restore(c)
		if err != nil || r.Size <= 0 || len(r.Data) != len(p.first.buf) {
			t.Errorf("%v: size %d, %d bytes of data, err %v", c, r.Size, len(r.Data), err)
		}
	}
}

func TestLoadPreviewReportsStreamError(t *testing.T) {
	src := newFakeSource(ffmpeg.ProResRAWCodec)
	src.packets.err = errors.New("no such file")
	if _, err := LoadPreview(context.Background(), src, "clip.mov"); !errors.Is(err, src.packets.err) {
		t.Errorf("got %v, want the packet stream's error", err)
	}
}
