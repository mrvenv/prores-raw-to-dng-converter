package dng

import (
	"bytes"
	"math"
	"testing"

	"rawconv/internal/noise"
)

// The step of the curve is the same part of the noise at every brightness.
func TestCurveFollowsNoise(t *testing.T) {
	const black, levels, tolerance = 256, 256, 0.1
	f := &Frame{BlackLevel: black, Noise: noise.Model{Gain: 4, Floor: 8000}, NoiseStrength: 1}
	c := f.curve(levels)
	want := 1 / c.sigma(f.Noise)
	for _, signal := range []float64{100, 1000, 10000, 50000} {
		code := int(c.encode[int(black+signal)])
		step := float64(c.table[code+1]-c.table[code-1]) / 2
		if got := step / math.Sqrt(f.Noise.Variance(signal)); math.Abs(got/want-1) > tolerance {
			t.Errorf("at %v a step is %.2f of the noise, want %.2f", signal, got, want)
		}
	}
}

func TestCurveWithoutReadNoiseIsRoot(t *testing.T) {
	plain := &Frame{BlackLevel: 256}
	photons := &Frame{BlackLevel: 256, Noise: noise.Model{Gain: 4}, NoiseStrength: 1}
	if plain.curve(levels12) != photons.curve(levels12) {
		t.Error("photon noise alone changed the curve")
	}
	onlyRead := (&Frame{BlackLevel: 256, Noise: noise.Model{Floor: 100}, NoiseStrength: 1}).curve(levels12)
	if first, last := onlyRead.table[1]-onlyRead.table[0], onlyRead.table[levels12-1]-onlyRead.table[levels12-2]; last > 2*first {
		t.Errorf("read noise alone: steps from %d to %d", first, last)
	}
}

func TestReadShapedCurve(t *testing.T) {
	const side = 256
	f := noisyFrame(side, side, 64)
	f.BlackLevel, f.WhiteLevel, f.Compression = 256, 61568, LosslessJPEG12
	f.AsShotNeutral, f.Noise = [3]float64{1, 1, 1}, noise.Model{Gain: 4, Floor: 8000}
	f.NoiseStrength = 1
	var b bytes.Buffer
	if err := Write(&b, f); err != nil {
		t.Fatal(err)
	}
	got, err := Read(b.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	want, err := Restore(f)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got.Data, want.Data) {
		t.Error("the file reads differently from what Restore says")
	}
}
