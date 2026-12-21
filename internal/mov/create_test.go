package mov

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCreate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewCreator(out, Clip{Width: 64, Height: 32, Tag: TagProResRAWHQ, TimeScale: 30000, FrameTime: 1001, FirstFrame: 107892})
	if err != nil {
		t.Fatal(err)
	}
	frames := packets(100, 7, 250)
	for _, f := range frames {
		if err := c.WriteFrame(f); err != nil {
			t.Fatal(err)
		}
	}
	size, err := c.Close()
	if err != nil {
		t.Fatal(err)
	}
	if err := out.Close(); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(file)) {
		t.Errorf("size %d, want %d", size, len(file))
	}
	m := parse(t, file)
	if m.Tag != TagProResRAWHQ || len(m.Samples) != len(frames) {
		t.Fatalf("tag %q, %d samples", m.Tag, len(m.Samples))
	}
	for i, s := range m.Samples {
		if got, err := m.ReadSample(s); err != nil || !bytes.Equal(got, frames[i]) {
			t.Errorf("frame %d is wrong (%v)", i, err)
		}
	}
	offsets, err := readOffsets(sampleTable(m.tracks()[1]))
	if err != nil || len(offsets) != 1 || !bytes.Equal(file[offsets[0]:offsets[0]+4], u32(107892)) {
		t.Errorf("the timecode is wrong: %v, %v", offsets, err)
	}
}

// The bytes are laid out as in a clip of a Panasonic GH7.
func TestMetadataAtom(t *testing.T) {
	got := metadataAtom([]Metadata{TextMetadata("a.b", "GH7"), NumberMetadata("c", 1.5)}).appendTo(nil)
	want := "\x00\x00\x00\x81meta" +
		"\x00\x00\x00\x21hdlr" + "\x00\x00\x00\x00\x00\x00\x00\x00mdta" + string(make([]byte, 13)) +
		"\x00\x00\x00\x24keys" + "\x00\x00\x00\x00\x00\x00\x00\x02" + "\x00\x00\x00\x0bmdtaa.b" + "\x00\x00\x00\x09mdtac" +
		"\x00\x00\x00\x3filst" +
		"\x00\x00\x00\x1b\x00\x00\x00\x01" + "\x00\x00\x00\x13data\x00\x00\x00\x01\x00\x00\x00\x00GH7" +
		"\x00\x00\x00\x1c\x00\x00\x00\x02" + "\x00\x00\x00\x14data\x00\x00\x00\x17\x00\x00\x00\x00\x3f\xc0\x00\x00"
	want = string(u32(len(want))) + want[4:]
	if string(got) != want {
		t.Errorf("got  %q\nwant %q", got, want)
	}
}
