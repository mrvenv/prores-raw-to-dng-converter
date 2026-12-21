package prr_test

import (
	"bytes"
	"slices"
	"testing"

	"rawconv/internal/prr"
	"rawconv/internal/testclip"
)

// The bits, worked out by hand from the codebooks:
//
//	1 000000000000  DC 0, first DC codebook: a 1 and 12 bits
//	1 01            one non-zero coefficient follows
//	1 0 0           its size less one, 0, and a plus sign
//	000000          padding
var oneCoefficient = []byte{0x80, 0x05, 0x80}

func TestDecodeKnownBytes(t *testing.T) {
	data := []byte{8 << 3, 45, 0, 3, 0, 3, 0, 3}
	for range prr.Components {
		data = append(data, oneCoefficient...)
	}
	tile := prr.Tile{Blocks: 1, Data: data}
	var c prr.Coefficients
	if err := tile.Decode(&c); err != nil {
		t.Fatal(err)
	}
	want := make([]int32, 64)
	want[1] = 1
	for i, coeffs := range c.Components {
		if !slices.Equal(coeffs, want) {
			t.Errorf("component %d: %v", i, coeffs)
		}
		if got := prr.ComponentSize(coeffs); got != len(oneCoefficient) {
			t.Errorf("component %d: counted %d bytes", i, got)
		}
	}
	if c.Scale != 45 {
		t.Errorf("scale %d", c.Scale)
	}
	again, err := tile.Encode(&c)
	if err != nil || !bytes.Equal(again, data) {
		t.Errorf("encoded to % x, %v", again, err)
	}
}

func TestFrameRoundTrip(t *testing.T) {
	for name, frame := range map[string]testclip.Frame{"v0 HQ": testclip.HQ, "v1 standard": testclip.Standard} {
		pkt := testclip.Packet(frame)
		f, err := prr.ParseFrame(pkt)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		tiles := make([][]byte, len(f.Tiles))
		for i, tile := range f.Tiles {
			var c prr.Coefficients
			if err := tile.Decode(&c); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if tiles[i], err = tile.Encode(&c); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
		}
		if again, err := f.WithTiles(tiles); err != nil || !bytes.Equal(again, pkt) {
			t.Errorf("%s: the packet changed (%v)", name, err)
		}
	}
}

// Large coefficients use the longest codes.
func TestLargeCoefficients(t *testing.T) {
	c := prr.Coefficients{Scale: 1}
	c.Resize(2)
	for i := range c.Components {
		clear(c.Components[i])
		copy(c.Components[i], []int32{-4000, 4000, 8000, -300, 0, 0, 94, -95, 95, -8000})
	}
	tile := prr.Tile{Blocks: 2, Data: []byte{8 << 3, 1, 0, 0, 0, 0, 0, 0}}
	data, err := tile.Encode(&c)
	if err != nil {
		t.Fatal(err)
	}
	tile.Data = data
	var got prr.Coefficients
	if err := tile.Decode(&got); err != nil {
		t.Fatal(err)
	}
	for i := range c.Components {
		if !slices.Equal(got.Components[i], c.Components[i]) {
			t.Errorf("component %d: %v", i, got.Components[i][:12])
		}
	}
	c.Components[0][5] = 1 << 20
	if _, err := tile.Encode(&c); err == nil {
		t.Error("a coefficient beyond the format was encoded")
	}
}

// Damaged input gives an error or wrong coefficients, never a panic.
func TestDamagedFrames(t *testing.T) {
	small := testclip.Standard
	small.Width, small.Height = 88, 24 // every byte range gets damaged quickly
	pkt := testclip.Packet(small)
	decode := func(pkt []byte) {
		f, err := prr.ParseFrame(pkt)
		if err != nil {
			return
		}
		out := make([]byte, f.Header.Width*f.Header.Height*2)
		var c prr.Coefficients
		for _, tile := range f.Tiles {
			if tile.Decode(&c) == nil {
				f.DecodeTile(tile, &c, out)
			}
		}
	}
	for cut := 0; cut < len(pkt); cut += 97 {
		if _, err := prr.ParseFrame(pkt[:cut]); err == nil {
			t.Errorf("no error for %d of %d bytes", cut, len(pkt))
		}
	}
	for i := 8; i < len(pkt); i += 41 {
		if i >= 16 && i < 20 {
			continue // the frame size: only allocates more
		}
		damaged := bytes.Clone(pkt)
		damaged[i] ^= 0xff
		decode(damaged)
	}
}
