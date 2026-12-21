package prr_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"image"
	"math"
	"testing"

	"rawconv/internal/prr"
	"rawconv/internal/testclip"
)

func parseFrame(t *testing.T, pkt []byte) *prr.Frame {
	t.Helper()
	f, err := prr.ParseFrame(pkt)
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func decode(t *testing.T, pkt []byte) (prr.Header, []byte) {
	t.Helper()
	f := parseFrame(t, pkt)
	pix, err := f.Decode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return f.Header, pix
}

func TestCropKeepsPixels(t *testing.T) {
	// HQ has tiles of 128 sensels, and its last 88 are 64, 16 and 8 wide.
	for name, r := range map[string]image.Rectangle{
		"middle": image.Rect(128, 32, 384, 256), "right edge": image.Rect(256, 16, 600, 296),
		"narrow last tile": image.Rect(0, 0, 576, 16),
	} {
		pkt := testclip.Packet(testclip.HQ)
		cut, err := prr.Crop(pkt, r)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if size := binary.BigEndian.Uint32(cut); int(size) != len(cut) {
			t.Errorf("%s: the packet says %d bytes, it has %d", name, size, len(cut))
		}
		before, whole := decode(t, pkt)
		after, part := decode(t, cut)
		if after.Width != r.Dx() || after.Height != r.Dy() {
			t.Fatalf("%s: %dx%d", name, after.Width, after.Height)
		}
		for y := range r.Dy() {
			from := ((r.Min.Y+y)*before.Width + r.Min.X) * 2
			if !bytes.Equal(part[y*r.Dx()*2:(y+1)*r.Dx()*2], whole[from:from+r.Dx()*2]) {
				t.Fatalf("%s: row %d differs", name, y)
			}
		}
	}
}

func TestCropRefusesOffGrid(t *testing.T) {
	pkt := testclip.Packet(testclip.HQ)
	h := parseFrame(t, pkt).Header
	for _, r := range []image.Rectangle{image.Rect(16, 0, 144, 16), image.Rect(0, 8, 128, 24), image.Rect(0, 0, 100, 16)} {
		if _, err := prr.Crop(pkt, r); !errors.Is(err, prr.ErrCropGrid) || h.CanCrop(r) {
			t.Errorf("%v: %v, CanCrop %v", r, err, h.CanCrop(r))
		}
	}
	if _, err := prr.Crop(pkt, image.Rect(0, 0, 640, 16)); err == nil {
		t.Error("a crop larger than the frame was accepted")
	}
	if same, err := prr.Crop(pkt, h.Bounds()); err != nil || !bytes.Equal(same, pkt) {
		t.Errorf("a crop to everything changed the packet (%v)", err)
	}
}

func TestCropAround(t *testing.T) {
	const align = 4 << 1 // tiles of 256 sensels, as a GH7 has
	h := prr.Header{Width: 5728, Height: 3024, Flags: align}
	for want, size := range map[image.Rectangle][2]float64{
		image.Rect(256, 0, 5632, 3024): {5376, 3024},
		h.Bounds():                     {5728, 3024},
	} {
		if got := h.CropAround(size[0], size[1]); got != want || !h.CanCrop(got) {
			t.Errorf("%v: got %v, want %v", size, got, want)
		}
	}
	h.CropLeft, h.CropRight, h.CropTop = 8, 8, 8
	if got := h.Cropped(image.Rect(0, 16, 256, 32)); got.CropLeft != 8 || got.CropRight != 0 || got.CropTop != 0 || got.Width != 256 {
		t.Errorf("%+v", got)
	}
}

// A draft is close to the mean of the area that its pixels cover.
func TestDraftMatchesDecode(t *testing.T) {
	f := parseFrame(t, testclip.Packet(testclip.Standard))
	pix, err := f.Decode(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, side := range []int{prr.DraftSmall, prr.DraftLarge} {
		d, err := f.Draft(context.Background(), side)
		if err != nil {
			t.Fatal(err)
		}
		var off, spread, count float64
		for y := range f.Header.Height / d.Sensels {
			for x := range f.Header.Width / d.Sensels {
				red := 0.0
				for sy := 0; sy < d.Sensels; sy += 2 {
					for sx := 0; sx < d.Sensels; sx += 2 {
						red += float64(binary.LittleEndian.Uint16(pix[((y*d.Sensels+sy)*f.Header.Width+x*d.Sensels+sx)*2:]))
					}
				}
				red /= float64(d.Sensels * d.Sensels / 4)
				off += math.Abs(float64(d.Pix[(y*d.Width+x)*3]) - red)
				spread += math.Abs(red - 24000)
				count++
			}
		}
		t.Logf("side %d: off by %.0f on average, the picture varies by %.0f", side, off/count, spread/count)
		if off > spread/5 {
			t.Errorf("side %d: the draft is off by %.0f", side, off/count)
		}
	}
	if _, err := f.Draft(context.Background(), 3); err == nil {
		t.Error("a draft of 3 pixels a block was accepted")
	}
}
