package dctjpeg

import (
	"math"
	"math/rand/v2"
	"testing"
)

// grain is a grey picture with noise of the given sigma.
func grain(side int, sigma float64) []uint16 {
	random := rand.New(rand.NewPCG(1, 2))
	out := make([]uint16, side*side)
	for i := range out {
		out[i] = uint16(levelShift + math.Round(random.NormFloat64()*sigma))
	}
	return out
}

// contrast is the standard deviation of what is left of a picture.
func contrast(t *testing.T, picture []uint16, side int, s Settings) float64 {
	t.Helper()
	data, err := Encode(picture, side, side, 1, &s)
	if err != nil {
		t.Fatal(err)
	}
	img, err := Decode(data)
	if err != nil {
		t.Fatal(err)
	}
	var sum float64
	for _, v := range img.Samples {
		sum += math.Pow(float64(v)-levelShift, 2)
	}
	return math.Sqrt(sum / float64(len(img.Samples)))
}

func TestKeepTexture(t *testing.T) {
	const side, sigma = 128, 20
	picture, q := grain(side, sigma), ScaledQuant(1)
	plain := contrast(t, picture, side, Settings{Quant: q})
	kept := contrast(t, picture, side, Settings{Quant: q, KeepTexture: true})
	if kept < plain*1.05 || kept > sigma*1.1 {
		t.Errorf("contrast %.1f of %d, plainly %.1f", kept, sigma, plain)
	}
	// All of it is noise, and known to be.
	if noise := contrast(t, picture, side, Settings{Quant: q, KeepTexture: true, NoiseSigma: 2 * sigma}); noise != plain {
		t.Errorf("noise was kept: contrast %.1f, plainly %.1f", noise, plain)
	}
}
