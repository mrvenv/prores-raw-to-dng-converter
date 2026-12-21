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

const (
	cutFrames     = 10
	cutTimeScale  = 24
	cutSampleRate = 48000
	// samplesPerFrame is the sound of a frame; a sample is 4 bytes.
	samplesPerFrame = cutSampleRate / cutTimeScale
)

// soundOf is the sound of frame i; no two samples of a clip are the same.
func soundOf(i int) []byte {
	var b []byte
	for s := range samplesPerFrame {
		b = binary.BigEndian.AppendUint32(b, uint32(i*samplesPerFrame+s))
	}
	return b
}

// newClip makes a movie of 24 fps with stereo sound that starts at the given
// timecode, and returns it with its frames.
func newClip(t *testing.T, firstFrame int) ([]byte, [][]byte) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "clip.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	c, err := NewCreator(out, Clip{
		Width: 64, Height: 32, Tag: TagProResRAWHQ, TimeScale: cutTimeScale, FrameTime: 1, FirstFrame: firstFrame,
		Audio: &Audio{Channels: 2, SampleRate: cutSampleRate, BitsPerSample: 16},
	})
	if err != nil {
		t.Fatal(err)
	}
	var frames [][]byte
	for i := range cutFrames {
		frames = append(frames, bytes.Repeat([]byte{byte(i + 1)}, 100+i))
		if err := errors.Join(c.WriteFrame(frames[i]), c.WriteAudio(soundOf(i))); err != nil {
			t.Fatal(err)
		}
	}
	_, err = c.Close()
	if err := errors.Join(err, out.Close()); err != nil {
		t.Fatal(err)
	}
	file, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return file, frames
}

// cutClip writes a part of file.
func cutClip(t *testing.T, file []byte, cut Cut) []byte {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cut.mov")
	out, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	m := parse(t, file)
	c, err := m.NewCutter(out, cut)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range m.InOrder()[cut.First : cut.First+cut.Frames] {
		pkt, err := m.ReadSample(s)
		if err := errors.Join(err, c.WriteSample(pkt)); err != nil {
			t.Fatal(err)
		}
	}
	size, err := c.Close()
	if err := errors.Join(err, out.Close()); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if size != int64(len(b)) {
		t.Errorf("Close says %d bytes, the file has %d", size, len(b))
	}
	return b
}

// trackData is all samples of a track, and the track.
func trackData(t *testing.T, file []byte, tag string) ([]byte, *cutTrack) {
	t.Helper()
	for _, source := range parse(t, file).tracks() {
		if sampleTag(source) != tag {
			continue
		}
		track, err := readCutTrack(source)
		if err != nil {
			t.Fatal(err)
		}
		last := track.runs[len(track.runs)-1]
		track.keep(0, last.time+last.count*last.length)
		var data []byte
		for _, p := range track.pieces() {
			data = append(data, file[p.offset:p.offset+p.size]...)
		}
		return data, track
	}
	t.Fatalf("no %s track", tag)
	return nil, nil
}

func TestCut(t *testing.T) {
	const first, count, day = 3, 4, 24 * 60 * 60 * cutTimeScale
	file, frames := newClip(t, day-1) // midnight falls into the clip
	cut := cutClip(t, file, Cut{First: first, Frames: count, Width: 32, Height: 16})
	m := parse(t, cut)
	if len(m.Samples) != count {
		t.Fatalf("%d frames, want %d", len(m.Samples), count)
	}
	for i, s := range m.InOrder() {
		if got, err := m.ReadSample(s); err != nil || !bytes.Equal(got, frames[first+i]) {
			t.Errorf("frame %d is wrong (%v)", i, err)
		}
	}
	var want []byte
	for i := first; i < first+count; i++ {
		want = append(want, soundOf(i)...)
	}
	if sound, _ := trackData(t, cut, "twos"); !bytes.Equal(sound, want) {
		t.Errorf("%d bytes of sound, not the %d of these frames", len(sound), len(want))
	}
	code, track := trackData(t, cut, timecodeEntry)
	if got := binary.BigEndian.Uint32(code); got != first-1 {
		t.Errorf("the timecode starts at frame %d, want %d after midnight", got, first-1)
	}
	if got := track.lasts(cutTimeScale); got != count {
		t.Errorf("the timecode lasts %d frames, want %d", got, count)
	}
	description := sampleTable(m.video).child(typeDescription).payload
	if size := description[tableStart+videoSizeOffset:]; !bytes.Equal(size[:4], u16(32, 16)) {
		t.Errorf("the size in the description is % x", size[:4])
	}
	header := m.video.child(typeTrackHeader).payload
	if !bytes.Equal(header[len(header)-trackSizeFromEnd:], u32(32<<16, 16<<16)) {
		t.Errorf("the size of the track is % x", header[len(header)-trackSizeFromEnd:])
	}
	for name, h := range map[string]*atom{
		"movie": m.movie.child(typeMovieHeader), "video": m.video.child(typeMedia).child(typeMediaHeader),
	} {
		at := headerDurationAt(h.payload)
		if got := binary.BigEndian.Uint32(h.payload[at:]); got != count {
			t.Errorf("the %s lasts %d, want %d", name, got, count)
		}
	}
}

// A part of a part is the same as cutting once.
func TestCutTwice(t *testing.T) {
	file, _ := newClip(t, 100)
	twice := cutClip(t, cutClip(t, file, Cut{First: 2, Frames: 7}), Cut{First: 1, Frames: 3})
	if once := cutClip(t, file, Cut{First: 3, Frames: 3}); !bytes.Equal(once, twice) {
		t.Errorf("%d and %d bytes, or different ones", len(once), len(twice))
	}
}

func TestCutRefuses(t *testing.T) {
	file, _ := newClip(t, 0)
	m := parse(t, file)
	for _, cut := range []Cut{{First: -1, Frames: 2}, {First: 8, Frames: 3}, {First: 2}} {
		if _, err := m.NewCutter(nil, cut); err == nil {
			t.Errorf("%+v was accepted", cut)
		}
	}
	noTimes := testclip.Movie(packets(10, 20), testclip.Layout{Tag: TagProResRAW})
	if _, err := parse(t, noTimes).NewCutter(nil, Cut{Frames: 1}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("a movie without times: %v", err)
	}
}

func TestDropFrameDay(t *testing.T) {
	if got := framesPerDay(30, true); got != 2589408 {
		t.Errorf("%d frames a day of drop-frame counting", got)
	}
}
