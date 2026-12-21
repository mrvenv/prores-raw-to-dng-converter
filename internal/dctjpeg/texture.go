package dctjpeg

import (
	"cmp"
	"math"
	"slices"
)

// Psychovisual rate-distortion optimisation (psy-RD): plain rounding turns
// most of the fine texture of a block into zeros and leaves it smooth, which
// the eye minds more than slightly wrong texture.
const (
	// textureStrength is what a block that lost all of its texture counts
	// on top of the squared error, as a multiple of it.
	textureStrength = 5.0
	// bitCost is the squared error a bit is worth, in squared quantisation
	// steps: that of a uniform quantiser, 2*ln(2)/12.
	bitCost = 0.1155
	// newCoeffBits and largerCoeffBits are about what it takes to store a
	// coefficient that would be zero, or one that would be smaller by one.
	newCoeffBits    = 5
	largerCoeffBits = 0.5
	acCoeffs        = BlockArea - 1
)

// meanMagnitude is the mean absolute value of a normal distribution with a
// variance of 1.
var meanMagnitude = math.Sqrt(2 / math.Pi)

// roundedDown is a coefficient that rounding made smaller.
type roundedDown struct {
	k    int     // zigzag position
	part float64 // of a step that was cut off, up to 0.5
}

// keepTexture rounds up coefficients of block, the quantised coefs, as long
// as the texture that brings back is worth the larger error and the bits. The
// block never gets more contrast than it had.
func (s *Settings) keepTexture(coefs *[BlockArea]float64, block *[BlockArea]int32) {
	hidden := acCoeffs * meanMagnitude * s.NoiseSigma
	var before, after float64
	var contrast float64 // squared, that the block may still gain
	var storage [BlockArea]roundedDown
	candidates := storage[:0]
	for k := 1; k < BlockArea; k++ {
		i := zigzag[k]
		step := float64(s.Quant[i])
		size, kept := math.Abs(coefs[i]), math.Abs(float64(block[k]))
		before += size
		after += kept * step
		contrast += size*size - kept*kept*step*step
		if part := size/step - kept; part > 0 && kept < maxACMagnitude {
			candidates = append(candidates, roundedDown{k, part})
		}
	}
	before = max(before-hidden, 0)
	vanished := func(after float64) float64 {
		lost := before - max(after-hidden, 0)
		return s.Texture * textureStrength * lost * lost / acCoeffs
	}
	if before <= max(after-hidden, 0) {
		return
	}
	slices.SortFunc(candidates, func(a, b roundedDown) int {
		return cmp.Or(cmp.Compare(b.part, a.part), cmp.Compare(a.k, b.k))
	})
	for _, c := range candidates {
		i := zigzag[c.k]
		step := float64(s.Quant[i])
		bits := largerCoeffBits
		if block[c.k] == 0 {
			bits = newCoeffBits
		}
		cost := step * step * (1 - 2*c.part + bitCost*bits)
		// What the square of the coefficient grows by.
		gained := step * step * (2*math.Abs(float64(block[c.k])) + 1)
		if gained > contrast || vanished(after)-vanished(after+step) <= cost {
			continue
		}
		after += step
		contrast -= gained
		if coefs[i] < 0 {
			block[c.k]--
		} else {
			block[c.k]++
		}
	}
}
