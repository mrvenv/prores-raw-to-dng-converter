package transrate

import (
	"math"

	"rawconv/internal/noise"
	"rawconv/internal/prr"
)

// Tuning changes what counts as a loss when bits are shared out among the
// tiles of a frame. It does not change the size of the frame. The zero Tuning
// counts the squared error of the coefficients.
type Tuning struct {
	// Texture is how much texture that vanishes also counts, 1 being the
	// usual, as psychovisual rate-distortion optimisation (psy-RD) of video
	// encoders does: the eye minds a smooth patch more than wrong grain.
	Texture float64
	// Noise, if known, counts every error in proportion to the noise it
	// hides in; NoiseStrength, 0 to 1, is how far.
	Noise         noise.Model
	NoiseStrength float64
}

func (t Tuning) usesNoise() bool { return t.Noise.IsKnown() && t.NoiseStrength > 0 }

func (t Tuning) isPlain() bool { return t.Texture <= 0 && !t.usesNoise() }

const (
	// textureStrength is what a block that lost all of its texture counts
	// on top of the squared error, as a multiple of it.
	textureStrength = 1.0
	// referenceVariance is the noise, in squared codes of the linearisation
	// curve, at which an error counts as it does without a noise model. It
	// only keeps lambda in the range that is searched.
	referenceVariance = 1 << 20

	blockSide = 8
	coeffs    = blockSide * blockSide // of a block
	acCoeffs  = coeffs - 1
	// middleCode is the code of a block whose DC is zero.
	middleCode = 1 << 15
)

// meanMagnitude is the mean absolute value of a normal distribution with a
// variance of 1.
var meanMagnitude = math.Sqrt(2 / math.Pi)

// weigher measures distortion as a Tuning counts it, reusing its memory.
type weigher struct {
	tuning Tuning
	blocks [prr.Components][]blockWeight
	loss   []blockLoss
}

// blockWeight is what is known of a source block.
type blockWeight struct {
	// weight is what a squared error counts.
	weight float64
	// texture is the sum of the AC coefficients' sizes, hidden the part of
	// it that noise alone would give.
	texture, hidden float64
}

// blockLoss is what a coarser block has lost.
type blockLoss struct {
	squared float64
	texture float64 // what is left of it
}

// prepare takes up the tile src of f.
func (w *weigher) prepare(f *prr.Frame, src *prr.Coefficients) {
	for c, values := range src.Components {
		n := len(values) / coeffs
		w.blocks[c] = resize(w.blocks[c], n)
		for b := range w.blocks[c] {
			code := float64(int(values[b])*src.Scale*f.Step(0)) + middleCode
			w.blocks[c][b] = w.tuning.block(f, code)
		}
		if w.tuning.Texture <= 0 {
			continue
		}
		for p := 1; p < coeffs; p++ {
			step := float64(src.Scale * f.Step(p))
			for b, v := range values[p*n : (p+1)*n] {
				w.blocks[c][b].texture += step * float64(max(v, -v))
			}
		}
	}
}

// block weighs a block whose mean is code.
func (t Tuning) block(f *prr.Frame, code float64) blockWeight {
	if !t.usesNoise() {
		return blockWeight{weight: 1}
	}
	sample, slope := f.Linear(code)
	variance := t.Noise.Variance(sample-float64(f.Header.BlackLevel())) * slope * slope
	// The transform makes the noise of a coefficient that of a sensel over
	// blockSide.
	return blockWeight{
		weight: math.Pow(referenceVariance/variance, t.NoiseStrength),
		hidden: t.NoiseStrength * acCoeffs * meanMagnitude * math.Sqrt(variance) / blockSide,
	}
}

// distortion is what the tile src, taken up by prepare, has lost in dst.
func (w *weigher) distortion(f *prr.Frame, dst, src *prr.Coefficients) float64 {
	var sum float64
	for c, blocks := range w.blocks {
		n := len(blocks)
		w.loss = resize(w.loss, n)
		for p := range coeffs {
			step := f.Step(p)
			from, to := float64(src.Scale*step), float64(dst.Scale*step)
			old, coarse := src.Components[c][p*n:(p+1)*n], dst.Components[c][p*n:(p+1)*n]
			for b := range w.loss {
				left := to * float64(coarse[b])
				lost := from*float64(old[b]) - left
				w.loss[b].squared += lost * lost
				if p > 0 {
					w.loss[b].texture += math.Abs(left)
				}
			}
		}
		for b, k := range blocks {
			loss := w.loss[b].squared
			if w.tuning.Texture > 0 {
				vanished := max(k.texture-k.hidden, 0) - max(w.loss[b].texture-k.hidden, 0)
				loss += w.tuning.Texture * textureStrength * vanished * vanished / acCoeffs
			}
			sum += k.weight * loss
		}
	}
	return sum
}

// resize is s with n zero values, reusing its memory.
func resize[T any](s []T, n int) []T {
	if cap(s) < n {
		return make([]T, n)
	}
	s = s[:n]
	clear(s)
	return s
}
