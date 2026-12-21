package convert

import (
	"bytes"
	"context"
	"image"
	"os"
	"path/filepath"
	"testing"

	"rawconv/internal/cdng"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/mov"
	"rawconv/internal/prr"
	"rawconv/internal/testclip"
)

func parseCrop(t *testing.T, s string) Crop {
	t.Helper()
	c, err := ParseCrop(s)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestParseCrop(t *testing.T) {
	for _, s := range []string{"16:9", "2.39:1", "5:4", "3840x2160+256+16"} {
		if got := parseCrop(t, s).String(); got != s {
			t.Errorf("%q became %q", s, got)
		}
	}
	for _, s := range []string{"", "16", "0:1", "1:0", "-1:-1", "NaN:1", "100:1", "0x10+0+0", "10x10", "10x10+0+0x"} {
		if c, err := ParseCrop(s); err == nil {
			t.Errorf("%q was read as %v", s, c)
		}
	}
}

func TestCropIn(t *testing.T) {
	h := prr.Header{Width: 5728, Height: 3024, Flags: 4 << 1} // a GH7
	for s, want := range map[string]image.Rectangle{
		"16:9": image.Rect(256, 0, 5632, 3024), "512x32+256+16": image.Rect(256, 16, 768, 48),
	} {
		if got, err := parseCrop(t, s).In(h); err != nil || got != want {
			t.Errorf("%s: %v, %v, want %v", s, got, err, want)
		}
	}
	for _, s := range []string{"512x32+128+16", "512x32+5632+0"} {
		if got, err := parseCrop(t, s).In(h); err == nil {
			t.Errorf("%s became %v", s, got)
		}
	}
}

func TestPartNames(t *testing.T) {
	opt := Options{
		Format: FormatProResRAW, Target: parseTarget(t, "50%"), Texture: 150, Range: media.Range{First: 10, Count: 20},
		Crop: parseCrop(t, "16:9"),
	}
	if got, want := opt.outputName("a.mov"), "a_prores-raw-50pct-psy150_f10-29_crop16to9"; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestValidateParts(t *testing.T) {
	lossless := Options{Format: FormatProResRAW, Target: parseTarget(t, "lossless")}
	if err := lossless.Validate(); err != nil {
		t.Error(err)
	}
	tuned, tooMuch, before := lossless, lossless, lossless
	tuned.Texture, tooMuch.Noise, before.Range.First = 100, 101, -1
	for name, opt := range map[string]Options{"tuned": tuned, "too much": tooMuch, "before the clip": before} {
		if opt.Validate() == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

// writeMovie writes a movie of HQ frames, each with another picture.
func writeMovie(t *testing.T, frames int) (string, [][]byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := mov.NewCreator(out, mov.Clip{
		Width: testclip.HQ.Width, Height: testclip.HQ.Height, Tag: mov.TagProResRAWHQ, TimeScale: 24, FrameTime: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	var packets [][]byte
	for i := range frames {
		f := testclip.HQ
		f.Seed = uint64(i)
		packets = append(packets, testclip.Packet(f))
		if err := c.WriteFrame(packets[i]); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := c.Close(); err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	return path, packets
}

func TestLosslessPartCopiesPackets(t *testing.T) {
	const first, count = 2, 3
	input, packets := writeMovie(t, 6)
	src := newFakeSource(media.ProResRAWCodec)
	src.probe.Frames = len(packets)
	opt := Options{
		OutDir: t.TempDir(), Format: FormatProResRAW, Target: parseTarget(t, "lossless"),
		Range: media.Range{First: first, Count: count}, Crop: parseCrop(t, "256x64+128+16"),
	}
	res, err := Convert(context.Background(), src, input, opt)
	if err != nil {
		t.Fatal(err)
	}
	if res.Frames != count {
		t.Fatalf("%d frames, want %d", res.Frames, count)
	}
	made, err := openInOrder(filepath.Join(res.OutDir, filepath.Base(res.OutDir)+".mov"))
	if err != nil {
		t.Fatal(err)
	}
	defer made.Close()
	for i := range count {
		want, err := prr.Crop(packets[first+i], image.Rect(128, 16, 384, 80))
		if err != nil {
			t.Fatal(err)
		}
		if got, err := made.packet(context.Background(), i); err != nil || !bytes.Equal(got, want) {
			t.Errorf("frame %d is not a copy (%v)", i, err)
		}
	}
	if again, err := Convert(context.Background(), src, input, opt); err != nil || !again.Skipped {
		t.Errorf("not skipped the second time (%v)", err)
	}
	opt.Range = media.Range{First: len(packets)}
	if _, err := Convert(context.Background(), src, input, opt); err == nil {
		t.Error("a part after the end was accepted")
	}
}

func TestPartOfDNGClip(t *testing.T) {
	input := writeDNGClip(t)
	opt := Options{
		OutDir: t.TempDir(), Format: FormatProResRAW, Target: parseTarget(t, "100%"),
		Range: media.Range{First: 1, Count: 2}, Crop: parseCrop(t, "256x64+128+32"),
	}
	res, err := Convert(context.Background(), cdng.Source{}, input, opt)
	if err != nil {
		t.Fatal(err)
	}
	if res.Frames != 2 || res.Header.Width != 256 || res.Header.Height != 64 {
		t.Errorf("%d frames of %dx%d", res.Frames, res.Header.Width, res.Header.Height)
	}
	opt.Target = parseTarget(t, "lossless")
	if _, err := Convert(context.Background(), cdng.Source{}, input, opt); err == nil {
		t.Error("frames that do not exist were copied")
	}
}

func TestCropSensels(t *testing.T) {
	const width, height = 4, 3
	buf := make([]byte, width*height*bytesPerSensel)
	for i := range buf {
		buf[i] = byte(i)
	}
	want := []byte{12, 13, 14, 15, 20, 21, 22, 23}
	if got := cropSensels(buf, width, image.Rect(2, 1, 4, 3)); !bytes.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

// Any frame of a movie can be looked at, and lossless leaves it as it is.
func TestPlayer(t *testing.T) {
	input, packets := writeMovie(t, 3)
	f, err := prr.ParseFrame(packets[0])
	if err != nil {
		t.Fatal(err)
	}
	p := &Preview{input: input, first: job{pkt: packets[0], hdr: f.Header}}
	p.shown = p.first
	p.fw.probe = media.Probe{FrameRateN: 24, FrameRateD: 1, TimeCode: "01:00:00:23"}
	player, err := p.OpenPlayer()
	if err != nil {
		t.Fatal(err)
	}
	defer player.Close()
	if player.Frames() != len(packets) || player.FPS() != 24 || player.Timecode(1) != "01:00:01:00" {
		t.Errorf("%d frames, %v fps, the second at %s", player.Frames(), player.FPS(), player.Timecode(1))
	}
	at, err := p.At(context.Background(), player, 2)
	if err != nil {
		t.Fatal(err)
	}
	want, err := prr.ParseFrame(packets[2])
	if err != nil {
		t.Fatal(err)
	}
	pix, err := want.Decode(context.Background())
	if err != nil || at.Frame() != 2 || !bytes.Equal(at.shown.buf, pix) {
		t.Errorf("frame %d, or another picture (%v)", at.Frame(), err)
	}
	restored, err := at.RestoreProResRAW(context.Background(), Options{Target: parseTarget(t, "lossless")})
	if err != nil || !bytes.Equal(restored.Data, pix) || restored.Size != len(packets[2]) {
		t.Errorf("lossless makes %d bytes of %d (%v)", restored.Size, len(packets[2]), err)
	}
}

func TestEstimateOfPart(t *testing.T) {
	p := media.Probe{Width: 200, Height: 100, Frames: 10}
	opt := Options{Range: media.Range{First: 2, Count: 5}, Crop: parseCrop(t, "1:1"), Compression: dng.Uncompressed}
	if got := EstimateSize(p, 1000, opt); got != 2500 {
		t.Errorf("%d bytes of DNG, want half of 5 frames", got)
	}
	opt.Target = parseTarget(t, "lossless")
	if got := EstimateProResRAW(p, 10000, opt); got != 2500 {
		t.Errorf("%d bytes of ProRes RAW, want a quarter", got)
	}
}
