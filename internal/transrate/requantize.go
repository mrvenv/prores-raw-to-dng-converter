package transrate

import (
	"math"
	"slices"

	"rawconv/internal/prr"
)

// ladder are the scales tried for a tile, as multiples of its own. Whole
// multiples lose the least for their size, as the old steps fall on the new
// ones. The last ones are for tiles stored very finely, as those made from
// CinemaDNG are.
var ladder = []float64{1.25, 1.5, 1.75, 2, 2.5, 3, 3.5, 4, 5, 6, 8, 10, 12, 16, 20, 24, 32, 40, 48}

// scalesFor are the scales to try for a tile stored at scale, from the next
// coarser one up to limit, the coarsest the frame can take.
func scalesFor(scale, limit int) []int {
	var scales []int
	for _, times := range ladder {
		scales = append(scales, min(int(math.Round(float64(scale)*times)), limit))
	}
	scales = slices.Compact(scales)
	return slices.DeleteFunc(scales, func(s int) bool { return s <= scale })
}

// tableLevels is how many coefficient sizes a requantizer looks up; larger
// ones are rare and computed.
const tableLevels = 256

// requantizer moves coefficients from one scale to a coarser one.
type requantizer struct {
	from, to int64
	levels   [tableLevels]int32
	errors   [tableLevels]int64 // squared
}

func newRequantizer(from, to int) *requantizer {
	r := &requantizer{from: int64(from), to: int64(to)}
	for v := range r.levels {
		r.levels[v], r.errors[v] = r.compute(int32(v))
	}
	return r
}

// compute is the level at the new scale closest to v at the old one, and
// the square of what is lost. In a tie the smaller level wins: it is as
// close and takes fewer bits.
func (r *requantizer) compute(v int32) (level int32, squared int64) {
	value := int64(v) * r.from
	to := (2*value + r.to - 1) / (2 * r.to)
	lost := value - to*r.to
	return int32(to), lost * lost
}

// apply requantises src, whose length is dst's, and returns the sum of
// squared errors.
func (r *requantizer) apply(dst, src []int32) int64 {
	var sum int64
	dst = dst[:len(src)]
	for i, v := range src {
		size := max(v, -v)
		var level int32
		var squared int64
		if size < tableLevels {
			level, squared = r.levels[size], r.errors[size]
		} else {
			level, squared = r.compute(size)
		}
		if v < 0 {
			level = -level
		}
		dst[i] = level
		sum += squared
	}
	return sum
}

// applyTile requantises a tile of f and returns the squared error of its
// dequantised coefficients.
func (r *requantizer) applyTile(f *prr.Frame, dst, src *prr.Coefficients) float64 {
	dst.Scale = int(r.to)
	const coeffs = 64 // of a block
	blocks := len(src.Components[0]) / coeffs
	dst.Resize(blocks)
	var distortion float64
	for c := range src.Components {
		for p := range coeffs {
			from, to := p*blocks, (p+1)*blocks
			step := float64(f.Step(p))
			distortion += step * step * float64(r.apply(dst.Components[c][from:to], src.Components[c][from:to]))
		}
	}
	return distortion
}
