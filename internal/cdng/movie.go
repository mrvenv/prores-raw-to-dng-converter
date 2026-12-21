package cdng

import (
	"errors"
	"fmt"
	"io"
	"math"
	"path/filepath"
	"slices"

	"rawconv/internal/mov"
	"rawconv/internal/timecode"
	"rawconv/internal/wav"
)

// minTimeScale is the fewest units per second a movie counts time in;
// QuickTime players expect hundreds.
const minTimeScale = 1000

// Movie writes a clip's ProRes RAW frames and its audio into a movie.
type Movie struct {
	creator *mov.Creator
	audio   *wav.File // nil without sound
	// sound is the part of audio that belongs to the frames.
	sound io.Reader
	// frames are the frames written, perSecond how many share a second of
	// audio.
	frames, perSecond int
	second            []byte
}

// Picture describes the frames of a movie.
type Picture struct {
	Width, Height int
	Tag           string // the codec's
}

// NewMovie starts a movie of the clip in out.
func (c *Clip) NewMovie(out mov.Output, p Picture) (*Movie, error) {
	f := c.first
	if f.FrameRateN <= 0 || f.FrameRateD <= 0 {
		return nil, errors.New("the frames do not say their frame rate")
	}
	clip := mov.Clip{
		Width: p.Width, Height: p.Height, Tag: p.Tag, TimeScale: f.FrameRateN, FrameTime: f.FrameRateD,
		Metadata: movieMetadata(c.tags()),
	}
	for clip.TimeScale < minTimeScale {
		clip.TimeScale, clip.FrameTime = clip.TimeScale*10, clip.FrameTime*10
	}
	fps := float64(f.FrameRateN) / float64(f.FrameRateD)
	if text := timecodeText(f, fps); text != "" {
		tc, err := timecode.Parse(text, fps)
		if err != nil {
			return nil, err
		}
		clip.FirstFrame, clip.DropFrame = tc.Start+c.skipped, tc.DropFrame
	}
	m := &Movie{perSecond: max(int(fps+0.5), 1)}
	if c.audio != "" {
		var err error
		if m.audio, err = wav.Open(filepath.Join(c.dir, c.audio)); err != nil {
			return nil, err
		}
		clip.Audio = &mov.Audio{Channels: m.audio.Channels, SampleRate: m.audio.SampleRate, BitsPerSample: m.audio.BitsPerSample}
		m.second = make([]byte, m.audio.SampleRate*m.audio.FrameSize())
		if err := m.cutSound(c, fps); err != nil {
			return nil, errors.Join(err, m.Release())
		}
	}
	var err error
	if m.creator, err = mov.NewCreator(out, clip); err != nil {
		return nil, errors.Join(err, m.Release())
	}
	return m, nil
}

// cutSound leaves out the sound of the frames that c leaves out.
func (m *Movie) cutSound(c *Clip, fps float64) error {
	m.sound = m.audio
	samples := func(frames int) int64 { return int64(math.Round(float64(frames) / fps * float64(m.audio.SampleRate))) }
	start := samples(c.skipped)
	if err := m.audio.Skip(start); err != nil {
		return fmt.Errorf("read audio: %w", err)
	}
	if c.dropped > 0 {
		m.sound = io.LimitReader(m.audio, (samples(c.skipped+len(c.frames))-start)*int64(m.audio.FrameSize()))
	}
	return nil
}

// WriteSample adds a frame, and a second of audio before every second of
// frames.
func (m *Movie) WriteSample(pkt []byte) error {
	if m.frames%m.perSecond == 0 {
		if _, err := m.writeSecond(); err != nil {
			return err
		}
	}
	m.frames++
	return m.creator.WriteFrame(pkt)
}

// writeSecond copies up to a second of audio and reports whether there was
// any.
func (m *Movie) writeSecond() (bool, error) {
	if m.audio == nil {
		return false, nil
	}
	n, err := io.ReadFull(m.sound, m.second)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, fmt.Errorf("read audio: %w", err)
	}
	n -= n % m.audio.FrameSize()
	if n == 0 {
		return false, nil
	}
	samples, size := m.second[:n], m.audio.BitsPerSample/8
	for i := 0; i < n; i += size {
		slices.Reverse(samples[i : i+size]) // WAV is little-endian, QuickTime big-endian
	}
	return true, m.creator.WriteAudio(samples)
}

// Close writes the audio that is left, finishes the movie and returns its
// size.
func (m *Movie) Close() (int64, error) {
	for more := true; more; {
		var err error
		if more, err = m.writeSecond(); err != nil {
			return 0, err
		}
	}
	return m.creator.Close()
}

// Release frees what the movie reads from. It must be called at the end,
// whether or not the movie was finished.
func (m *Movie) Release() error {
	if m.audio == nil {
		return nil
	}
	return m.audio.Close()
}
