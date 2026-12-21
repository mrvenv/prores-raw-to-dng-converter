package mov

import (
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"rawconv/internal/testclip"
)

func packets(sizes ...int) [][]byte {
	var out [][]byte
	for i, n := range sizes {
		out = append(out, bytes.Repeat([]byte{byte(i + 1)}, n))
	}
	return out
}

func parse(t *testing.T, file []byte) *Movie {
	t.Helper()
	m, err := Parse(bytes.NewReader(file), int64(len(file)))
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// rewrite copies file with other samples and returns the new file.
func rewrite(t *testing.T, m *Movie, samples [][]byte, start func(Output) *Writer) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "out.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	w := start(out)
	for _, s := range samples {
		if err := w.WriteSample(s); err != nil {
			t.Fatal(err)
		}
	}
	size, err := w.Close()
	if err := errors.Join(err, out.Close()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(b)) != size {
		t.Errorf("Close says %d bytes, the file has %d", size, len(b))
	}
	return b
}

// check looks for samples and the audio where the file says they are.
func check(t *testing.T, file []byte, samples [][]byte) *Movie {
	t.Helper()
	m := parse(t, file)
	if len(m.Samples) != len(samples) {
		t.Fatalf("%d samples, want %d", len(m.Samples), len(samples))
	}
	for i, s := range m.Samples {
		if got, err := m.ReadSample(s); err != nil || !bytes.Equal(got, samples[i]) {
			t.Errorf("sample %d is wrong (%v)", i, err)
		}
	}
	offsets, err := readOffsets(sampleTable(m.tracks()[1]))
	if err != nil {
		t.Fatal(err)
	}
	for i, o := range offsets {
		if !bytes.HasPrefix(file[o:], testclip.AudioChunk(i)) {
			t.Errorf("audio chunk %d is not at %d", i, o)
		}
	}
	if !bytes.Contains(file, []byte(testclip.Metadata)) {
		t.Error("the metadata is gone")
	}
	return m
}

func TestRewrite(t *testing.T) {
	old, smaller := packets(400, 400, 400), packets(100, 399, 1)
	for name, l := range map[string]testclip.Layout{
		"movie last":                 {},
		"movie first":                {MovieFirst: true},
		"64-bit offsets":             {MovieFirst: true, LongOffsets: true},
		"one size, movie first":      {MovieFirst: true, UniformSize: true},
		"one size, movie at the end": {UniformSize: true},
	} {
		t.Run(name, func(t *testing.T) {
			l.Tag = TagProResRAWHQ
			file := testclip.Movie(old, l)
			m := check(t, file, old)
			if l.UniformSize == false {
				same := rewrite(t, m, old, func(o Output) *Writer { return m.NewWriter(o, "") })
				if !bytes.Equal(same, file) {
					t.Error("the same samples do not give the same file")
				}
			}
			out := rewrite(t, m, smaller, func(o Output) *Writer { return m.NewWriter(o, "") })
			if got := check(t, out, smaller); got.Tag != TagProResRAWHQ {
				t.Errorf("tag %q", got.Tag)
			}
			long := rewrite(t, m, smaller, func(o Output) *Writer { return newWriter(m, o, "", true) })
			got := check(t, long, smaller)
			for i, track := range got.tracks() {
				if sampleTable(track).child(typeOffsets64) == nil {
					t.Errorf("track %d still has 32-bit offsets", i)
				}
			}
		})
	}
}

func TestRetag(t *testing.T) {
	old := packets(40)
	m := parse(t, testclip.Movie(old, testclip.Layout{Tag: TagProResRAWHQ}))
	out := rewrite(t, m, old, func(o Output) *Writer { return m.NewWriter(o, TagProResRAW) })
	if got := check(t, out, old); got.Tag != TagProResRAW {
		t.Errorf("tag %q", got.Tag)
	}
	if bytes.Contains(out, []byte("RAW HQ")) || !bytes.Contains(out, []byte("\x10Apple ProRes RAW\x00")) {
		t.Error("the codec name was not changed")
	}
}

func TestLongOffsetsOnlyPast4GB(t *testing.T) {
	const limit = 1 << 32
	if needsLongOffsets(limit-1) || !needsLongOffsets(limit) {
		t.Error("wrong limit")
	}
}

func TestWriterRefusesLargerSample(t *testing.T) {
	m := parse(t, testclip.Movie(packets(40), testclip.Layout{Tag: TagProResRAW}))
	out, err := os.Create(filepath.Join(t.TempDir(), "out.mov"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = out.Close() }() // its content does not matter
	w := m.NewWriter(out, "")
	if err := w.WriteSample(make([]byte, 41)); err == nil {
		t.Error("no error")
	}
	if _, err := w.Close(); err == nil {
		t.Error("closed without all samples")
	}
}

func TestParseRefuses(t *testing.T) {
	good := testclip.Movie(packets(40, 50), testclip.Layout{Tag: TagProResRAW})
	fragment := append(binary.BigEndian.AppendUint32(nil, 8), typeFragment...)
	for name, file := range map[string][]byte{
		"fragmented":   append(bytes.Clone(good), fragment...),
		"other codec":  testclip.Movie(packets(40), testclip.Layout{Tag: "avc1"}),
		"no movie":     good[:16],
		"cut short":    good[:len(good)-5],
		"empty":        nil,
		"bad sizes":    bytes.Replace(good, []byte("stsz\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x02"), []byte("stsz\x00\x00\x00\x00\x00\x00\x00\x00\x00\xff\x00\x02"), 1),
		"far offset":   bytes.Replace(good, []byte("stco\x00\x00\x00\x00\x00\x00\x00\x02\x00"), []byte("stco\x00\x00\x00\x00\x00\x00\x00\x02\x7f"), 1),
		"tiny subatom": bytes.Replace(good, []byte("\x00\x00\x00\x5ctkhd"), []byte("\x00\x00\x00\x02tkhd"), 1),
	} {
		if _, err := Parse(bytes.NewReader(file), int64(len(file))); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
}
