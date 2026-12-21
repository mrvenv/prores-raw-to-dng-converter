// Package noise models and measures the noise of a camera's sensor.
package noise

import (
	"encoding/binary"
	"math"
	"slices"
)

// Model is the Poisson-Gaussian noise of a sensor: photon noise, whose
// variance grows with the light, and read noise, which is always there.
// Both are in linear 16-bit sample units. The zero Model is not known.
type Model struct {
	// Gain is the variance per unit of signal above black, Floor the
	// variance without light.
	Gain, Floor float64
}

// IsKnown reports whether n was measured.
func (n Model) IsKnown() bool { return n.Gain > 0 || n.Floor > 0 }

// minVariance keeps a noiseless signal from counting without limit: samples
// are whole numbers.
const minVariance = 1

// Variance is the noise at a signal above black.
func (n Model) Variance(signal float64) float64 {
	return max(n.Gain*max(signal, 0)+n.Floor, minVariance)
}

// Picture is an image as the sensor gave it: 16-bit little-endian, linear,
// with a CFA of 2x2.
type Picture struct {
	Data                   []byte
	Width, Height          int
	BlackLevel, WhiteLevel int
}

// How Measure looks at a picture.
const (
	bytesPerSensel = 2
	cfaSide        = 2
	// patchSide is the side of a patch, in sensels of one colour. Each 2x2
	// of them gives one independent sample of the noise.
	patchSide = 8
	// flatPart is the part of the patches of one brightness that are taken
	// to be flat: those with the least variance. Texture is in the others.
	flatPart = 0.1
	// flatBias is how much of the true variance the patch at flatPart
	// shows: the 0.1 quantile of a chi-squared distribution with 16 degrees
	// of freedom, 9.31, over its mean.
	flatBias = 9.312 / 16
	// binsPerStop and brightnessBins divide the patches by brightness.
	binsPerStop    = 2
	brightnessBins = 16*binsPerStop + 1
	// minPatches is how many a brightness needs to be trusted.
	minPatches = 64
	// unclipped is the part of the range that is safe from clipping, which
	// cuts the noise off.
	unclipped = 0.9
)

// patch is the mean signal above black and the variance of a patch.
type patch struct{ signal, variance float64 }

// Measure estimates the noise of the sensor from one picture. It is not
// known when the picture has too little that is neither clipped nor textured.
func Measure(s Picture) Model {
	var bins [brightnessBins][]patch
	const step = patchSide * cfaSide
	for y := 0; y+step <= s.Height; y += step {
		for x := 0; x+step <= s.Width; x += step {
			for place := range cfaSide * cfaSide {
				p, ok := s.patch(x+place%cfaSide, y+place/cfaSide)
				if !ok {
					continue
				}
				bin := int(binsPerStop * math.Log2(max(p.signal, 1)))
				bins[bin] = append(bins[bin], p)
			}
		}
	}
	var flat []patch
	for _, patches := range bins {
		if len(patches) >= minPatches {
			flat = append(flat, flattest(patches))
		}
	}
	return fit(flat)
}

// patch measures the patch of one colour whose first sensel is at (x, y). It
// is not ok if part of it may be clipped.
func (s Picture) patch(x, y int) (p patch, ok bool) {
	limit := float64(s.BlackLevel) + unclipped*float64(s.WhiteLevel-s.BlackLevel)
	at := func(col, row int) float64 {
		return float64(binary.LittleEndian.Uint16(s.Data[((y+row*cfaSide)*s.Width+x+col*cfaSide)*bytesPerSensel:]))
	}
	var sum, squares float64
	for row := 0; row < patchSide; row += 2 {
		for col := 0; col < patchSide; col += 2 {
			a, b, c, d := at(col, row), at(col+1, row), at(col, row+1), at(col+1, row+1)
			if max(a, b, c, d) >= limit {
				return patch{}, false
			}
			sum += a + b + c + d
			// Slopes cancel out; what is left has the variance of four
			// sensels.
			diff := a - b - c + d
			squares += diff * diff
		}
	}
	const sensels = patchSide * patchSide
	return patch{signal: sum/sensels - float64(s.BlackLevel), variance: squares / sensels}, true
}

// flattest is the brightness of patches and the noise of their flat part.
func flattest(patches []patch) patch {
	variances := make([]float64, len(patches))
	var signal float64
	for i, p := range patches {
		variances[i] = p.variance
		signal += p.signal
	}
	slices.Sort(variances)
	variance := variances[int(flatPart*float64(len(variances)))] / flatBias
	return patch{signal: max(signal/float64(len(patches)), 0), variance: max(variance, minVariance)}
}

// fit is the line through points with the least squared relative error
// and no negative part. A single brightness counts as photon noise.
func fit(points []patch) Model {
	if len(points) == 0 {
		return Model{}
	}
	var mm, m1, ones, rm, r1 float64
	for _, p := range points {
		m, one := p.signal/p.variance, 1/p.variance
		mm, m1, ones = mm+m*m, m1+m*one, ones+one*one
		rm, r1 = rm+m, r1+one
	}
	if mm == 0 {
		return Model{Floor: r1 / ones}
	}
	if len(points) == 1 {
		return Model{Gain: rm / mm}
	}
	det := mm*ones - m1*m1
	n := Model{Gain: (rm*ones - r1*m1) / det, Floor: (mm*r1 - m1*rm) / det}
	switch {
	case !(n.Gain >= 0): // also NaN
		return Model{Floor: r1 / ones}
	case !(n.Floor >= 0):
		return Model{Gain: rm / mm}
	}
	return n
}
