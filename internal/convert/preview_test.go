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
	"rawconv/internal/media"
)

const previewSide = 64

// greyPreview loads a frame of one even grey, with a camera that sees red
// and blue weaker than green.
func greyPreview(t *testing.T, probe media.Probe) *Preview {
	t.Helper()
	const r, g, b = 0.05, 0.1, 0.08
	src := newFakeSource(media.ProResRAWCodec)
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
	p := greyPreview(t, media.Probe{})
	for _, zoom := range []float64{0, 1, 2} {
		c := centre(p, View{Zoom: zoom, CenterX: 0.5, CenterY: 0.5})
		if c.A != opaque || c.G == 0 || absDiff(c.R, c.G) > 1 || absDiff(c.B, c.G) > 1 {
			t.Errorf("zoom %v: %v, want a neutral grey", zoom, c)
		}
	}
}

func absDiff(a, b uint8) int { return int(math.Abs(float64(a) - float64(b))) }

func TestRenderExposure(t *testing.T) {
	gh7Tags := map[string]string{keyQTMake: gh7Camera.Make, keyQTModel: gh7Camera.Model}
	for _, tags := range []map[string]string{nil, gh7Tags} {
		p := greyPreview(t, media.Probe{FormatTags: tags})
		if a, b := centre(p, View{}), centre(p, View{ExposureOffset: 1}); b.G <= a.G {
			t.Errorf("%v: +1 stop went from %d to %d", tags, a.G, b.G)
		}
	}
}

func TestRenderSplit(t *testing.T) {
	p := greyPreview(t, media.Probe{})
	black := make([]byte, previewSide*previewSide*bytesPerSensel)
	const size = 32
	img := p.Render(size, size, View{Split: 0.5, Restored: &dng.Restored{Data: black}})
	if l, r := img.RGBAAt(size/2-1, size/2), img.RGBAAt(size/2, size/2); l.G == 0 || r.G != 0 {
		t.Errorf("left %v, right %v: want the original, then the restored frame", l, r)
	}
}

func TestPanStopsAtEdges(t *testing.T) {
	p := greyPreview(t, media.Probe{})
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
	p := greyPreview(t, media.Probe{})
	for _, c := range dng.Compressions {
		opt := Options{Compression: c, KeepTexture: true, NoiseAware: true}
		r, err := p.Restore(opt)
		if err != nil || r.Size <= 0 || len(r.Data) != len(p.first.buf) {
			t.Errorf("%v: size %d, %d bytes of data, err %v", c, r.Size, len(r.Data), err)
		}
		// Ratio modes go by sampled tiles; a frame this small is one tile.
		if size, err := p.FrameBytes(opt); err != nil || math.Abs(float64(size-int64(r.Size))) > 1 {
			t.Errorf("%v: FrameBytes %d, err %v, but the frame takes %d", c, size, err, r.Size)
		}
	}
}

func TestLoadPreviewReportsStreamError(t *testing.T) {
	src := newFakeSource(media.ProResRAWCodec)
	src.packets.err = errors.New("no such file")
	if _, err := LoadPreview(context.Background(), src, "clip.mov"); !errors.Is(err, src.packets.err) {
		t.Errorf("got %v, want the packet stream's error", err)
	}
}

func TestShoulder(t *testing.T) {
	const brightest = 8.0
	f := shoulder(brightest)
	if got := f(0.2); got != 0.2 {
		t.Errorf("midtones changed: 0.2 became %v", got)
	}
	if got := f(brightest); math.Abs(got-1) > 1e-6 {
		t.Errorf("the brightest light became %v, want 1", got)
	}
	const step = 1e-4
	if slope := (f(shoulderStart+step) - f(shoulderStart)) / step; math.Abs(slope-1) > 0.01 {
		t.Errorf("slope %v where the shoulder starts, want 1", slope)
	}
	for light := 0.0; light < brightest; light += 0.1 {
		if f(light+0.1) <= f(light) {
			t.Fatalf("not rising at %v", light)
		}
	}
	// Barely over and far over display white are the hard cases to solve.
	for _, b := range []float64{1.0001, 1.1, 200} {
		if got := shoulder(b)(b); math.Abs(got-1) > 1e-3 {
			t.Errorf("brightest %v became %v, want 1", b, got)
		}
	}
}

func TestRenderBlownHighlightIsWhite(t *testing.T) {
	p := greyPreview(t, media.Probe{})
	blown := make([]byte, len(p.first.buf))
	for i := 0; i < len(blown); i += bytesPerSensel {
		binary.LittleEndian.PutUint16(blown[i:], uint16(p.first.hdr.WhiteLevel()))
	}
	p.first.buf = blown
	if c := centre(p, View{ExposureOffset: 1}); absDiff(c.R, c.G) > 1 || absDiff(c.B, c.G) > 1 || c.G < 250 {
		t.Errorf("a blown highlight is %v, want white", c)
	}
}

// Zooming keeps the detail under the pointer in its place.
func TestZoomAt(t *testing.T) {
	p := greyPreview(t, media.Probe{})
	const size, x, y = 32, 20, 12
	v := View{Zoom: 1, CenterX: 0.5, CenterY: 0.5}
	under := func(v View) (float64, float64) {
		vp := p.viewport(size, size, v)
		return vp.x + x*vp.scale, vp.y + y*vp.scale
	}
	wantX, wantY := under(v)
	zoomed := p.ZoomAt(v, size, size, x, y, 2)
	gotX, gotY := under(zoomed)
	if zoomed.Zoom != 2 || math.Abs(gotX-wantX) > 1e-9 || math.Abs(gotY-wantY) > 1e-9 {
		t.Errorf("zoom %v shows %v, %v under the pointer, want %v, %v", zoomed.Zoom, gotX, gotY, wantX, wantY)
	}
	if got := p.ZoomAt(v, size, size, x, y, 1000).Zoom; got != maxZoom {
		t.Errorf("zoomed in to %v, want %v", got, maxZoom)
	}
	if got := p.ZoomAt(v, size, size, x, y, 0.01).Zoom; got != 0 {
		t.Errorf("zoomed out to %v, want the whole frame", got)
	}
}
