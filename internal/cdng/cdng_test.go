package cdng

import (
	"bytes"
	"context"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/mov"
	"rawconv/internal/prr"
)

const (
	testWidth  = 256
	testHeight = 32
	testFrames = 3
	// Three frames of 29.97 fps last 4804.8 samples at 48 kHz.
	testSampleRate = 48000
	testSamples    = 4805
	testChannels   = 2
)

// writeTestClip writes a clip whose frame i is flat at level(i), with sound
// next to it, and returns its folder.
func writeTestClip(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "A001.v2") // the dot is part of the name
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	for i := range testFrames {
		data := bytes.Repeat(binary.LittleEndian.AppendUint16(nil, level(i)), testWidth*testHeight)
		f := &dng.Frame{
			Width: testWidth, Height: testHeight, Data: data, Compression: dng.LosslessJPEG,
			Make: "Maker", Model: "M1", UniqueCameraModel: "Maker M1", Software: "test",
			BlackLevel: 256, WhiteLevel: 61568, ColorMatrix1: [9]float64{1, 0, 0, 0, 1, 0, 0, 0, 1},
			AsShotNeutral: [3]float64{0.5, 1, 0.625}, CropW: testWidth, CropH: testHeight,
			// 01:02:03;04 in drop-frame counting
			TimeCode: &[8]byte{0x44, 0x03, 0x02, 0x01}, FrameRateN: 30000, FrameRateD: 1001,
		}
		var b bytes.Buffer
		if err := dng.Write(&b, f); err != nil {
			t.Fatal(err)
		}
		// Numbers without leading zeros, across a change of length.
		write(t, filepath.Join(dir, fmt.Sprintf("A001_%d.DNG", 9+i)), b.Bytes())
	}
	write(t, filepath.Join(dir, "._A001_9.DNG"), []byte("not a frame"))
	write(t, filepath.Join(dir, "A001.wav"), testWAV())
	return dir
}

func level(frame int) uint16 { return uint16(8000 + 4000*frame) }

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
}

func testWAV() []byte {
	le := binary.LittleEndian
	const size = testSamples * testChannels * 2
	b := le.AppendUint32([]byte("RIFF"), 36+size)
	b = le.AppendUint32(append(b, "WAVEfmt "...), 16)
	b = le.AppendUint16(le.AppendUint16(b, 1), testChannels)
	b = le.AppendUint32(le.AppendUint32(b, testSampleRate), testSampleRate*testChannels*2)
	b = le.AppendUint16(le.AppendUint16(b, testChannels*2), 16)
	b = le.AppendUint32(append(b, "data"...), size)
	for i := range testSamples * testChannels {
		b = le.AppendUint16(b, uint16(i))
	}
	return b
}

func TestProbe(t *testing.T) {
	dir := writeTestClip(t)
	p, err := Source{}.ProbeFile(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	if p.Width != testWidth || p.Height != testHeight || p.Frames != testFrames || !p.HasAudio || p.TimeCode != "01:02:03;04" {
		t.Errorf("probe %+v", p)
	}
	if p.FormatTags[tagModel] != "M1" {
		t.Errorf("tags %v", p.FormatTags)
	}
	if IsClip(filepath.Dir(dir)) {
		t.Error("a folder that only holds a clip counts as one")
	}
}

// The packets follow the frames' numbers and decode to the same picture.
func TestPackets(t *testing.T) {
	// The coarsest step at the quantiser's scale moves flat areas by less.
	const tolerance = 64
	s, err := Source{}.Packets(context.Background(), writeTestClip(t), media.Range{})
	if err != nil {
		t.Fatal(err)
	}
	packets := prr.NewPacketReader(s)
	for i := range testFrames {
		pkt, err := packets.Next()
		if err != nil {
			t.Fatal(err)
		}
		f, err := prr.ParseFrame(pkt)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]byte, testWidth*testHeight*2)
		for _, tile := range f.Tiles {
			var c prr.Coefficients
			if err := tile.Decode(&c); err != nil {
				t.Fatal(err)
			}
			f.DecodeTile(tile, &c, out)
		}
		middle := len(out)/2 + testWidth
		if got := int(binary.LittleEndian.Uint16(out[middle:])); max(got-int(level(i)), int(level(i))-got) > tolerance {
			t.Errorf("frame %d is %d, want %d", i, got, level(i))
		}
	}
	if err := s.Wait(); err != nil {
		t.Error(err)
	}
}

// The movie holds every frame and every sample of the sound, big-endian.
func TestMovie(t *testing.T) {
	c, err := Open(writeTestClip(t))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "out.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.NewMovie(out, Picture{Width: testWidth, Height: testHeight, Tag: mov.TagProResRAWHQ})
	if err != nil {
		t.Fatal(err)
	}
	for i := range testFrames {
		pkt, err := c.Packet(context.Background(), i)
		if err != nil {
			t.Fatal(err)
		}
		if err := m.WriteSample(pkt); err != nil {
			t.Fatal(err)
		}
	}
	size, err := m.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := m.Release(); err != nil {
		t.Error(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var sound []byte
	for i := range testSamples * testChannels {
		sound = binary.BigEndian.AppendUint16(sound, uint16(i))
	}
	if int64(len(b)) != size || !bytes.Contains(b, sound) {
		t.Errorf("%d bytes, want %d, with the sound", len(b), size)
	}
}

// A movie says about the shot what the clip the frames were made from said.
func TestMovieMetadata(t *testing.T) {
	dir := writeTestClip(t)
	metadata := func() string {
		c, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		return fmt.Sprint(movieMetadata(c.tags()))
	}
	fromFrames := fmt.Sprint([]mov.Metadata{mov.TextMetadata(tagMake, "Maker"), mov.TextMetadata(tagModel, "M1")})
	if got := metadata(); got != fromFrames {
		t.Errorf("without the file: %s", got)
	}
	write(t, filepath.Join(dir, MetadataFile), []byte("not JSON"))
	if got := metadata(); got != fromFrames {
		t.Errorf("with a damaged file: %s", got)
	}
	const fNumber, gamma = numberTagPrefix + "FNumber", "com.panasonic.Semi-Pro.metadata.xml"
	write(t, filepath.Join(dir, MetadataFile), []byte(`{"format_tags": {"major_brand": "qt", "com.apple.binary": "",
		"`+gamma+`": "<CaptureGamma>V-Log</CaptureGamma>", "`+tagModel+`": "GH7", "`+fNumber+`": "1.700000"}}`))
	want := fmt.Sprint([]mov.Metadata{
		mov.NumberMetadata(fNumber, 1.7), mov.TextMetadata(tagModel, "GH7"),
		mov.TextMetadata(gamma, "<CaptureGamma>V-Log</CaptureGamma>"),
	})
	if got := metadata(); got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestFrameNumber(t *testing.T) {
	for name, want := range map[string]int{"a_000012.dng": 12, "7.dng": 7, "clip2_9_raw.dng": 9, "still.dng": 0} {
		if got := frameNumber(name); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}

func TestPartHasItsSoundAndTimecode(t *testing.T) {
	c, err := Open(writeTestClip(t))
	if err != nil {
		t.Fatal(err)
	}
	c = c.Part(media.Range{First: 1, Count: 1})
	if f, err := c.Frame(0); err != nil || binary.LittleEndian.Uint16(f.Data) != level(1) || len(c.Sizes()) != 1 {
		t.Fatalf("%d frames, or the wrong one (%v)", len(c.Sizes()), err)
	}
	path := filepath.Join(t.TempDir(), "part.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	m, err := c.NewMovie(out, Picture{Width: testWidth, Height: testHeight, Tag: mov.TagProResRAWHQ})
	if err != nil {
		t.Fatal(err)
	}
	if err := m.WriteSample([]byte("frame")); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Close(); err != nil {
		t.Fatal(err)
	}
	if err := m.Release(); err != nil {
		t.Error(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// A frame lasts 1601.6 samples: the second one has samples 1602 to 3202.
	var want []byte
	for s := 1602 * testChannels; s < 3203*testChannels; s++ {
		want = binary.BigEndian.AppendUint16(want, uint16(s))
	}
	at := bytes.Index(file, want)
	if at < 0 {
		t.Fatal("the sound of the frame is missing")
	}
	next := binary.BigEndian.AppendUint16(nil, 3203*testChannels)
	if bytes.HasPrefix(file[at+len(want):], next) {
		t.Error("the sound goes on after the frame")
	}
	if number := binary.BigEndian.AppendUint32(nil, 111582+1); !bytes.Contains(file, number) {
		t.Errorf("the timecode is not that of the second frame")
	}
}
