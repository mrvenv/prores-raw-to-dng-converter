package prr_test

import (
	"encoding/binary"
	"math"
	"testing"

	"rawconv/internal/prr"
)

// A smooth picture that runs from black to white, of a size that is not a
// whole number of tiles, comes back within what the quantisation allows.
func TestEncodePicture(t *testing.T) {
	const scale = 8
	h := prr.Header{Vendor: "test", Width: 200, Height: 72, CropLeft: 8, SenselValueRange: 61312,
		WBRed: 1.5, WBBlue: 2.25, Gain: 4, WBCCT: 5600, ColorMatrix: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1}}
	f, err := prr.NewFrame(h, 3)
	if err != nil {
		t.Fatal(err)
	}
	picture := make([]byte, h.Width*h.Height*2)
	for i := range h.Width * h.Height {
		x, y := float64(i%h.Width)/float64(h.Width), float64(i/h.Width)/float64(h.Height)
		binary.LittleEndian.PutUint16(picture[2*i:], uint16(math.MaxUint16*x*(1+y)/2))
	}
	tiles := make([][]byte, len(f.Tiles))
	for i, tile := range f.Tiles {
		if tiles[i], err = f.EncodeTile(tile, picture, scale); err != nil {
			t.Fatal(err)
		}
	}
	pkt, err := f.WithTiles(tiles)
	if err != nil {
		t.Fatal(err)
	}
	got, err := prr.ParseFrame(pkt)
	if err != nil {
		t.Fatal(err)
	}
	h.Flags = 3 << 1
	if got.Header != h {
		t.Errorf("header %+v, want %+v", got.Header, h)
	}
	out := make([]byte, len(picture))
	for _, tile := range got.Tiles {
		var c prr.Coefficients
		if err := tile.Decode(&c); err != nil {
			t.Fatal(err)
		}
		got.DecodeTile(tile, &c, out)
	}
	// Rounding a coefficient is off by step/sqrt(12) on average, and a
	// sensel sums 64 of them, eight times that. The curve makes it at most
	// four times larger.
	const usual = 8.0 * scale / 3.4641 * 4
	var sum, squares, worst float64
	for i := 0; i < len(out); i += 2 {
		off := float64(binary.LittleEndian.Uint16(out[i:])) - float64(binary.LittleEndian.Uint16(picture[i:]))
		sum, squares, worst = sum+off, squares+off*off, max(worst, math.Abs(off))
	}
	n := float64(len(out) / 2)
	if mean, rms := sum/n, math.Sqrt(squares/n); math.Abs(mean) > usual/10 || rms > usual || worst > 6*usual {
		t.Errorf("off by %.1f on average, %.1f rms, %.1f at most; %.1f rms is expected", mean, rms, worst, usual)
	}
}

// The default curve has 8192 codes for the first 512 levels, and as many for
// every later doubling from 512 on.
func TestLinear(t *testing.T) {
	f, err := prr.NewFrame(prr.Header{Width: 16, Height: 16, Vendor: "test"}, 0)
	if err != nil {
		t.Fatal(err)
	}
	for code, want := range map[float64][2]float64{
		-1: {0, 16}, 4096: {256, 16}, 8192: {512, 16}, 16384: {1024, 8}, 20480: {1536, 8}, 57344: {32768, 0.25}, 61440: {49152, 0.25},
	} {
		if sample, slope := f.Linear(code); sample != want[0] || slope != want[1] {
			t.Errorf("code %v: %v with a slope of %v, want %v", code, sample, slope, want)
		}
	}
}
