package convert

import (
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"

	"rawconv/internal/dng"
)

// View says how Preview.Render shows the frame.
type View struct {
	// Zoom is picture pixels per sensor pixel; 0 fits the whole frame.
	Zoom float64
	// CenterX and CenterY are the point in the middle, 0..1 of the frame.
	CenterX, CenterY float64
	// Split is the part of the width, 0..1, that shows the original; the
	// rest shows Restored, or the original too while that is nil.
	Split    float64
	Restored *dng.Restored
	// ExposureOffset is the user's, as in Options.
	ExposureOffset float64
}

// Display settings.
const (
	// toneSteps is the size of the linear-to-sRGB table: fine enough that
	// a step near black, where sRGB is steepest, is under one 8-bit code.
	toneSteps = 1 << 14
	// maxQuadsAveraged bounds the quads averaged per side of a picture
	// pixel; more costs time and is not visible.
	maxQuadsAveraged = 3
	opaque           = 0xff
)

// srgbTone maps linear light (0..toneSteps-1) to an sRGB code (IEC 61966-2-1).
var srgbTone = sync.OnceValue(func() *[toneSteps]uint8 {
	var t [toneSteps]uint8
	for i := range t {
		v := float64(i) / (toneSteps - 1)
		if v <= 0.0031308 {
			v *= 12.92
		} else {
			v = 1.055*math.Pow(v, 1/2.4) - 0.055
		}
		t[i] = uint8(math.Round(v * math.MaxUint8))
	}
	return &t
})

// viewport is the part of the frame a picture shows: sensor coordinates of
// its top-left corner, and sensor pixels per picture pixel.
type viewport struct{ x, y, scale float64 }

// crop is the visible part of the sensor.
func (p *Preview) crop() image.Rectangle {
	h := p.first.hdr
	return image.Rect(h.CropLeft, h.CropTop, h.Width-h.CropRight, h.Height-h.CropBottom)
}

func (p *Preview) viewport(w, h int, v View) viewport {
	c := p.crop()
	scale := max(float64(c.Dx())/float64(w), float64(c.Dy())/float64(h))
	if v.Zoom > 0 {
		scale = 1 / v.Zoom
	}
	// start keeps the picture inside the frame, or centres a smaller frame.
	start := func(from, size, pixels int, center float64) float64 {
		shown := float64(pixels) * scale
		if shown >= float64(size) {
			return float64(from) + (float64(size)-shown)/2
		}
		return float64(from) + min(max(center*float64(size)-shown/2, 0), float64(size)-shown)
	}
	return viewport{start(c.Min.X, c.Dx(), w, v.CenterX), start(c.Min.Y, c.Dy(), h, v.CenterY), scale}
}

// Pan moves v, shown w by h pixels large, by dx and dy picture pixels.
func (p *Preview) Pan(v View, w, h int, dx, dy float64) View {
	c, vp := p.crop(), p.viewport(w, h, v)
	v.CenterX = (vp.x - float64(c.Min.X) + (float64(w)/2-dx)*vp.scale) / float64(c.Dx())
	v.CenterY = (vp.y - float64(c.Min.Y) + (float64(h)/2-dy)*vp.scale) / float64(c.Dy())
	// Back from the picture's real position, so that dragging past an edge
	// is not stored up.
	vp = p.viewport(w, h, v)
	v.CenterX = (vp.x - float64(c.Min.X) + float64(w)/2*vp.scale) / float64(c.Dx())
	v.CenterY = (vp.y - float64(c.Min.Y) + float64(h)/2*vp.scale) / float64(c.Dy())
	return v
}

// Render draws the frame w by h pixels large. The colour is close to what
// the clip is meant to look like, not a match for Resolve's own rendering.
func (p *Preview) Render(w, h int, v View) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return img
	}
	r := renderer{
		original: p.first.buf, restored: p.first.buf, stride: p.first.hdr.Width,
		black: float64(p.first.hdr.BlackLevel()), crop: p.crop(), view: p.viewport(w, h, v),
		split: int(v.Split * float64(w)), matrix: p.displayMatrix(v.ExposureOffset), tone: srgbTone(),
	}
	if v.Restored != nil {
		r.restored = v.Restored.Data
	}
	var wg sync.WaitGroup
	workers := runtime.NumCPU()
	for n := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for y := n; y < h; y += workers { // each worker owns its rows
				r.row(img, y)
			}
		}()
	}
	wg.Wait()
	return img
}

// displayMatrix takes camera samples above black to linear sRGB, 0..1, with
// white balance and exposure applied.
func (p *Preview) displayMatrix(userOffset float64) mat3 {
	neutral := p.color.AsShotNeutral
	m := mat3{1, 0, 0, 0, 1, 0, 0, 0, 1}
	if toXYZ, ok := mat3(p.color.ColorMatrix1).inverse(); ok {
		m = srgbFromXYZ.mul(toXYZ)
	}
	stops := p.color.BaselineExposure
	if !p.known {
		stops += userOffset
	}
	h := p.first.hdr
	gain := math.Exp2(stops) / float64(max(h.WhiteLevel()-h.BlackLevel(), 1))
	white := m.mulVec(neutral)
	for row := range white {
		// Scaling each row keeps the neutral exactly grey.
		if white[row] <= 0 {
			continue
		}
		for col := range neutral {
			m[len(neutral)*row+col] *= gain / white[row]
		}
	}
	return m
}

// renderer draws one picture.
type renderer struct {
	original, restored []byte
	stride             int
	black              float64
	crop               image.Rectangle
	view               viewport
	split              int
	matrix             mat3
	tone               *[toneSteps]uint8
}

func (r *renderer) row(img *image.RGBA, y int) {
	sy := int(math.Floor(r.view.y + (float64(y)+0.5)*r.view.scale))
	if sy < r.crop.Min.Y || sy >= r.crop.Max.Y {
		return
	}
	quads := min(int(math.Round(r.view.scale/cfaQuad)), maxQuadsAveraged)
	for x := range img.Rect.Dx() {
		sx := int(math.Floor(r.view.x + (float64(x)+0.5)*r.view.scale))
		if sx < r.crop.Min.X || sx >= r.crop.Max.X {
			continue
		}
		data := r.original
		if x >= r.split {
			data = r.restored
		}
		var rgb [3]float64
		if quads >= 1 {
			rgb = r.averageQuads(data, sx, sy, quads)
		} else {
			rgb = r.demosaic(data, sx, sy)
		}
		for c := range rgb {
			rgb[c] = max(rgb[c]-r.black, 0)
		}
		px := img.Pix[img.PixOffset(x, y):]
		for c, v := range r.matrix.mulVec(rgb) {
			px[c] = r.tone[int(min(max(v, 0), 1)*(toneSteps-1))]
		}
		px[3] = opaque
	}
}

func (r *renderer) sensel(data []byte, x, y int) float64 {
	return float64(binary.LittleEndian.Uint16(data[(y*r.stride+x)*bytesPerSensel:]))
}

// averageQuads is the mean colour of n by n CFA quads around (x, y), for
// pictures smaller than the frame.
func (r *renderer) averageQuads(data []byte, x, y, n int) [3]float64 {
	first := func(at, limit int) int {
		return max(min(at/cfaQuad-(n-1)/2, limit/cfaQuad-n), 0) * cfaQuad
	}
	x0, y0 := first(x, r.stride), first(y, len(data)/bytesPerSensel/r.stride)
	var sum, count [3]float64
	for sy := y0; sy < y0+n*cfaQuad; sy++ {
		for sx := x0; sx < x0+n*cfaQuad; sx++ {
			c := cfaColour(sx, sy)
			sum[c] += r.sensel(data, sx, sy)
			count[c]++
		}
	}
	for c := range sum {
		sum[c] /= count[c]
	}
	return sum
}

// demosaic is the bilinear colour at (x, y): the sensel's own value for its
// colour, the mean of the touching sensels for the other two.
func (r *renderer) demosaic(data []byte, x, y int) [3]float64 {
	var sum, count [3]float64
	height := len(data) / bytesPerSensel / r.stride
	for sy := max(y-1, 0); sy <= min(y+1, height-1); sy++ {
		for sx := max(x-1, 0); sx <= min(x+1, r.stride-1); sx++ {
			c := cfaColour(sx, sy)
			sum[c] += r.sensel(data, sx, sy)
			count[c]++
		}
	}
	for c := range sum {
		sum[c] /= max(count[c], 1)
	}
	sum[cfaColour(x, y)] = r.sensel(data, x, y)
	return sum
}

// cfaColour is the colour of an RGGB sensel: 0 red, 1 green, 2 blue.
func cfaColour(x, y int) int { return x%cfaQuad + y%cfaQuad }
