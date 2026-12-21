package transrate

import (
	"context"
	"math"
	"testing"

	"rawconv/internal/noise"
	"rawconv/internal/prr"
	"rawconv/internal/testclip"
)

const (
	testBlack = 256
	testWhite = 60000
)

// weigh is the distortion that tuning sees in an 8x8 block per component
// that turns from before into after, both at a scale of 10.
func weigh(t *testing.T, tuning Tuning, dc int32, before, after []int32) float64 {
	t.Helper()
	f, err := prr.NewFrame(prr.Header{Width: 16, Height: 16, SenselValueRange: testWhite - testBlack, Vendor: "test"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	tile := func(ac []int32) *prr.Coefficients {
		c := &prr.Coefficients{Scale: 10}
		c.Resize(1)
		for _, component := range c.Components {
			clear(component)
			component[0] = dc
			copy(component[1:], ac)
		}
		return c
	}
	w, src := weigher{tuning: tuning}, tile(before)
	w.prepare(f, src)
	return w.distortion(f, tile(after), src)
}

func TestKeepTextureCountsVanishedTexture(t *testing.T) {
	texture, moved := make([]int32, acCoeffs), make([]int32, acCoeffs)
	for i := range texture {
		texture[i] = 2
		moved[i] = int32(1 + 2*(i%2)) // 1 or 3: as wrong as it can get at the same strength
	}
	flat := make([]int32, acCoeffs)
	psy := Tuning{Texture: 1}
	if plain, tuned := weigh(t, Tuning{}, 0, texture, flat), weigh(t, psy, 0, texture, flat); math.Abs(tuned/plain-(1+textureStrength)) > 1e-9 {
		t.Errorf("vanished texture counts %v, plainly %v", tuned, plain)
	}
	plain, tuned := weigh(t, Tuning{}, 0, texture, moved), weigh(t, psy, 0, texture, moved)
	if tuned/plain > 1.05 {
		t.Errorf("texture of the same strength counts %v, plainly %v", tuned, plain)
	}
}

func TestNoiseHidesErrors(t *testing.T) {
	before, after := []int32{5, 5}, []int32{4, 4}
	const dark, bright = -2800, 2800 // codes of -28000 and 28000 around the middle
	known := Tuning{Noise: noise.Model{Gain: 4, Floor: 900}, NoiseStrength: 1}
	// The curve gives shadows many codes, so an error of one code is far
	// below the noise there.
	if d, b := weigh(t, known, dark, before, after), weigh(t, known, bright, before, after); d >= b/10 {
		t.Errorf("an error counts %v in shadows, %v in highlights", d, b)
	}
	if d, b := weigh(t, Tuning{}, dark, before, after), weigh(t, Tuning{}, bright, before, after); d != b {
		t.Errorf("without a noise model it counts %v and %v", d, b)
	}
	// Texture that is no stronger than the noise is no loss of its own.
	psy := known
	psy.Texture = 1
	if with, without := weigh(t, psy, dark, before, nil), weigh(t, known, dark, before, nil); with != without {
		t.Errorf("vanished noise counts as texture: %v, not %v", with, without)
	}
}

func TestTunedFrameMeetsBudget(t *testing.T) {
	ctx, sensor := context.Background(), noise.Model{Gain: 4, Floor: 900}
	for name, tuning := range map[string]Tuning{
		"texture": {Texture: 1}, "noise": {Noise: sensor, NoiseStrength: 1}, "both": {Texture: 1, Noise: sensor, NoiseStrength: 1},
	} {
		pkt := testclip.Packet(testclip.HQ)
		budget := len(pkt) / 2
		f, err := Analyze(ctx, NewPool(4), pkt, Goal{Budget: budget, Tuning: tuning})
		if err != nil {
			t.Fatal(err)
		}
		c := f.Fit(budget)
		if c.Size > budget || float64(c.Size) < 0.97*float64(budget) {
			t.Errorf("%s: %d bytes for a budget of %d", name, c.Size, budget)
		}
		if out, err := f.Encode(ctx, NewPool(4), c); err != nil || len(out) != c.Size {
			t.Errorf("%s: coded to %d bytes, not %d (%v)", name, len(out), c.Size, err)
		}
	}
}
