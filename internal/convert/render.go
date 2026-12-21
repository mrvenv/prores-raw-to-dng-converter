package convert

import (
	"encoding/binary"
	"image"
	"math"
	"runtime"
	"sync"

	"rawconv/internal/color"
	"rawconv/internal/dng"
	"rawconv/internal/prr"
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
	// Draft, if there is one, is shown instead of both.
	Draft *prr.Draft
	// Crop dims what it leaves out.
	Crop Crop
	// ExposureOffset is the user's, as in Options.
	ExposureOffset float64
}

// Display settings.
const (
	// toneSteps is the size of the tone table, which is indexed by the
	// square root of the light: fine steps near black, where the eye and
	// sRGB need them.
	toneSteps = 1 << 14
	// shoulderStart is the linear light, 1 being display white, above which
	// highlights are compressed instead of cut off.
	shoulderStart = 0.4
	// maxQuadsAveraged bounds the quads averaged per side of a picture
	// pixel; more costs time and is not visible.
	maxQuadsAveraged = 3
	opaque           = 0xff
	// dimming divides the brightness of what a crop leaves out.
	dimming = 4
	// cfaQuad is the side of one RGGB quad.
	cfaQuad = 2
)

// toneCurve maps linear light to an sRGB code.
type toneCurve struct {
	brightest float64
	codes     [toneSteps]uint8
}

// newToneCurve shows light up to brightest, what the sensor clips at: raw
// clips hold several stops above display white, and cutting them off would
// look like blown highlights that the file does not have.
func newToneCurve(brightest float64) *toneCurve {
	t := &toneCurve{brightest: brightest}
	compress := shoulder(brightest)
	for i := range t.codes {
		root := float64(i) / (toneSteps - 1)
		t.codes[i] = srgbCode(compress(root * root * brightest))
	}
	return t
}

func (t *toneCurve) code(light float64) uint8 {
	part := min(max(light/t.brightest, 0), 1)
	return t.codes[int(math.Round(math.Sqrt(part)*(toneSteps-1)))]
}

// shoulder maps light 0..brightest to 0..1: unchanged up to shoulderStart,
// then logarithmic, leaving that point at the same slope and reaching 1 at
// brightest.
func shoulder(brightest float64) func(float64) float64 {
	if brightest <= 1 {
		return func(light float64) float64 { return light }
	}
	const room = 1 - shoulderStart
	over := brightest - shoulderStart
	// The slopes meet where room*k = log(1 + k*over); halving a range
	// around k settles it.
	const halvings = 60
	// The equation also holds at 0; the difference peaks at low, past that.
	low := 1/room - 1/over
	high := 2 * low
	for room*high < math.Log1p(high*over) {
		high *= 2
	}
	for range halvings {
		k := (low + high) / 2
		if room*k < math.Log1p(k*over) {
			low = k
		} else {
			high = k
		}
	}
	k := high
	return func(light float64) float64 {
		if light <= shoulderStart {
			return light
		}
		return shoulderStart + math.Log1p(k*(light-shoulderStart))/k
	}
}

// srgbCode encodes linear light 0..1 (IEC 61966-2-1).
func srgbCode(v float64) uint8 {
	if v <= 0.0031308 {
		v *= 12.92
	} else {
		v = 1.055*math.Pow(v, 1/2.4) - 0.055
	}
	return uint8(math.Round(min(v, 1) * math.MaxUint8))
}

// viewport is the part of the frame a picture shows: sensor coordinates of
// its top-left corner, and sensor pixels per picture pixel.
type viewport struct{ x, y, scale float64 }

// crop is the visible part of the sensor.
func (p *Preview) crop() image.Rectangle {
	return p.shown.hdr.Visible()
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

// maxZoom is as close as ZoomAt gets; single sensels are plain to see there.
const maxZoom = 8

// ZoomAt magnifies v, shown w by h pixels large, by factor around the picture
// pixel (x, y), which keeps showing the same detail. It zooms out no further
// than the whole frame.
func (p *Preview) ZoomAt(v View, w, h int, x, y, factor float64) View {
	if w <= 0 || h <= 0 || factor <= 0 {
		return v
	}
	before := p.viewport(w, h, v)
	fit := 1 / p.viewport(w, h, View{}).scale
	v.Zoom = min(factor/before.scale, max(maxZoom, fit))
	if v.Zoom <= fit {
		v.Zoom = 0
		return v
	}
	c, scale := p.crop(), 1/v.Zoom
	v.CenterX = (before.x + x*before.scale + (float64(w)/2-x)*scale - float64(c.Min.X)) / float64(c.Dx())
	v.CenterY = (before.y + y*before.scale + (float64(h)/2-y)*scale - float64(c.Min.Y)) / float64(c.Dy())
	return p.Pan(v, w, h, 0, 0) // keeps the picture inside the frame
}

// Render draws the frame w by h pixels large. The colour is close to what
// the clip is meant to look like, not a match for Resolve's own rendering.
func (p *Preview) Render(w, h int, v View) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	if w <= 0 || h <= 0 {
		return img
	}
	gain := math.Exp2(p.color.BaselineExposure + v.ExposureOffset)
	r := renderer{
		original: p.shown.buf, restored: p.shown.buf, stride: p.shown.hdr.Width,
		black: float64(p.shown.hdr.BlackLevel()), crop: p.crop(), view: p.viewport(w, h, v),
		split: int(v.Split * float64(w)), clip: p.clipLevels(), matrix: p.displayMatrix(gain), tone: newToneCurve(gain),
	}
	if v.Restored != nil {
		r.restored = v.Restored.Data
	}
	r.draft, r.kept = v.Draft, r.crop
	if kept, err := v.Crop.In(p.shown.hdr); err == nil { // else the conversion says what is wrong
		r.kept = kept
	}
	if r.draft != nil {
		r.showDraft()
	}
	eachRow(h, func(y int) { r.row(img, y) })
	return img
}

// eachRow calls work for every row of a picture h rows high, on all
// processors.
func eachRow(h int, work func(y int)) {
	var wg sync.WaitGroup
	workers := runtime.NumCPU()
	for n := range workers {
		wg.Go(func() {
			for y := n; y < h; y += workers { // each worker owns its rows
				work(y)
			}
		})
	}
	wg.Wait()
}

// displayMatrix takes camera samples above black to linear sRGB, 1 being
// display white, with white balance and gain applied.
func (p *Preview) displayMatrix(gain float64) color.Matrix {
	neutral := p.color.AsShotNeutral
	m := color.Matrix{1, 0, 0, 0, 1, 0, 0, 0, 1}
	if toXYZ, ok := color.Matrix(p.color.ColorMatrix1).Inverse(); ok {
		m = color.SRGBFromXYZ.Mul(toXYZ)
	}
	h := p.shown.hdr
	gain /= float64(max(h.WhiteLevel()-h.BlackLevel(), 1))
	white := m.MulVec(neutral)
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

// clipLevels is, per channel and above black, what the first channel to clip
// reaches once white-balanced. Beyond it that channel, usually green, is
// missing, and the other two alone would turn blown highlights pink.
func (p *Preview) clipLevels() [3]float64 {
	levels := p.color.AsShotNeutral
	h := p.shown.hdr
	scale := float64(max(h.WhiteLevel()-h.BlackLevel(), 1)) / max(levels[0], levels[1], levels[2])
	for c := range levels {
		levels[c] *= scale
	}
	return levels
}

// renderer draws one picture.
type renderer struct {
	original, restored []byte
	stride             int
	black              float64
	crop               image.Rectangle
	view               viewport
	split              int
	// draft, if there is one, is what to draw, and draftCodes its pixels as
	// they are shown: there are far fewer of them than on a large screen.
	draft      *prr.Draft
	draftCodes [][3]uint8
	// kept is what is not dimmed.
	kept image.Rectangle
	// clip is the brightest value used of each channel; see clipLevels.
	clip   [3]float64
	matrix color.Matrix
	tone   *toneCurve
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
		var codes [3]uint8
		switch {
		case r.draft != nil:
			codes = r.draftCodes[min(sy/r.draft.Sensels, r.draft.Height-1)*r.draft.Width+min(sx/r.draft.Sensels, r.draft.Width-1)]
		case quads >= 1:
			codes = r.codes(r.averageQuads(data, sx, sy, quads))
		default:
			codes = r.codes(r.demosaic(data, sx, sy))
		}
		if !(image.Point{X: sx, Y: sy}).In(r.kept) {
			for c := range codes {
				codes[c] /= dimming
			}
		}
		px := img.Pix[img.PixOffset(x, y):]
		copy(px, codes[:])
		px[3] = opaque
	}
}

// codes is how a colour of the sensor is shown.
func (r *renderer) codes(rgb [3]float64) [3]uint8 {
	for c := range rgb {
		rgb[c] = min(max(rgb[c]-r.black, 0), r.clip[c])
	}
	var codes [3]uint8
	for c, v := range r.matrix.MulVec(rgb) {
		codes[c] = r.tone.code(v)
	}
	return codes
}

// showDraft fills draftCodes.
func (r *renderer) showDraft() {
	d := r.draft
	r.draftCodes = make([][3]uint8, d.Width*d.Height)
	eachRow(d.Height, func(y int) {
		for i := y * d.Width; i < (y+1)*d.Width; i++ {
			px := d.Pix[i*len(d.Pix)/len(r.draftCodes):]
			r.draftCodes[i] = r.codes([3]float64{float64(px[0]), float64(px[1]), float64(px[2])})
		}
	})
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
