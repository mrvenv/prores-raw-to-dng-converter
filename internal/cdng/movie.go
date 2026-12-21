package cdng

import (
	"errors"
	"fmt"
	"io"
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
	// frames are the frames written, perSecond how many share a second of
	// audio.
	frames, perSecond int
	second            []byte
}

// NewMovie starts a movie of the clip in out, with its frames tagged tag.
func (c *Clip) NewMovie(out mov.Output, tag string) (*Movie, error) {
	f := c.first
	if f.FrameRateN <= 0 || f.FrameRateD <= 0 {
		return nil, errors.New("the frames do not say their frame rate")
	}
	clip := mov.Clip{
		Width: f.Width, Height: f.Height, Tag: tag, TimeScale: f.FrameRateN, FrameTime: f.FrameRateD,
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
		clip.FirstFrame, clip.DropFrame = tc.Start, tc.DropFrame
	}
	m := &Movie{perSecond: max(int(fps+0.5), 1)}
	if c.audio != "" {
		var err error
		if m.audio, err = wav.Open(filepath.Join(c.dir, c.audio)); err != nil {
			return nil, err
		}
		clip.Audio = &mov.Audio{Channels: m.audio.Channels, SampleRate: m.audio.SampleRate, BitsPerSample: m.audio.BitsPerSample}
		m.second = make([]byte, m.audio.SampleRate*m.audio.FrameSize())
	}
	var err error
	if m.creator, err = mov.NewCreator(out, clip); err != nil {
		return nil, errors.Join(err, m.Release())
	}
	return m, nil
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
	n, err := io.ReadFull(m.audio, m.second)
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
