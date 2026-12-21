package cdng

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"rawconv/internal/dng"
	"rawconv/internal/media"
)

// Tags the probe names the camera and program with, as a QuickTime clip does.
const (
	tagMake    = "com.apple.quicktime.make"
	tagModel   = "com.apple.quicktime.model"
	tagEncoder = "encoder"
)

// Source is a media.Source that reads CinemaDNG folders itself and leaves
// every other clip to Movies.
type Source struct{ Movies media.Source }

var _ media.Source = Source{}

// ProbeFile implements media.Source.
func (s Source) ProbeFile(ctx context.Context, path string) (media.Probe, error) {
	if !IsClip(path) {
		return s.Movies.ProbeFile(ctx, path)
	}
	c, err := Open(path)
	if err != nil {
		return media.Probe{}, err
	}
	return c.probe(), nil
}

func (c *Clip) probe() media.Probe {
	f := c.first
	p := media.Probe{
		Codec: media.CinemaDNGCodec, Width: f.Width, Height: f.Height, Frames: len(c.frames),
		FrameRateN: f.FrameRateN, FrameRateD: f.FrameRateD, HasAudio: c.audio != "",
		FormatTags: map[string]string{},
	}
	for tag, value := range map[string]string{tagMake: f.Make, tagModel: f.Model, tagEncoder: f.Software} {
		if value != "" {
			p.FormatTags[tag] = value
		}
	}
	if fps := p.FPS(); fps > 0 {
		p.Duration = float64(p.Frames) / fps
		p.TimeCode = timecodeText(f, fps)
	}
	return p
}

// Fields of a frame's timecode (SMPTE 12M, as DNG's TimeCodes holds it).
const (
	dropFrameFlag = 0x40
	framesMask    = 0x3f
	secondsMask   = 0x7f
	minutesMask   = 0x7f
	hoursMask     = 0x3f
	// maxCountedRate is the highest frame rate whose frames fit the field;
	// above it, the field counts pairs of frames.
	maxCountedRate = 30.5
)

// timecodeText writes the timecode of f as timecode.Parse reads it, or ""
// if it has none.
func timecodeText(f *dng.Frame, fps float64) string {
	if f.TimeCode == nil {
		return ""
	}
	field := func(b, mask byte) int { b &= mask; return int(b>>4)*10 + int(b&0xf) }
	tc := f.TimeCode
	frames, separator := field(tc[0], framesMask), ":"
	if fps > maxCountedRate {
		frames *= 2
	}
	if tc[0]&dropFrameFlag != 0 {
		separator = ";"
	}
	return fmt.Sprintf("%02d:%02d:%02d%s%02d", field(tc[3], hoursMask), field(tc[2], minutesMask), field(tc[1], secondsMask), separator, frames)
}

// Packets implements media.Source. The packets are made from the frames.
func (s Source) Packets(ctx context.Context, path string, r media.Range) (media.Stream, error) {
	if !IsClip(path) {
		return s.Movies.Packets(ctx, path, r)
	}
	return newStream(path, r, func(c *Clip, i int) ([]byte, error) { return c.Packet(ctx, i) })
}

// Frames implements media.Source.
func (s Source) Frames(ctx context.Context, path string, r media.Range) (media.Stream, error) {
	if !IsClip(path) {
		return s.Movies.Frames(ctx, path, r)
	}
	return newStream(path, r, func(c *Clip, i int) ([]byte, error) {
		f, err := c.Frame(i)
		if err != nil {
			return nil, err
		}
		return f.Data, ctx.Err()
	})
}

// ExtractAudio implements media.Source.
func (s Source) ExtractAudio(ctx context.Context, req media.AudioRequest) error {
	if IsClip(req.Input) {
		return errors.New("a CinemaDNG clip has its audio in a file already")
	}
	return s.Movies.ExtractAudio(ctx, req)
}

// stream reads a clip frame by frame, only as fast as it is read itself.
type stream struct {
	clip  *Clip
	next  int
	count int
	read  func(c *Clip, i int) ([]byte, error)
	rest  bytes.Reader
	err   error
}

func newStream(path string, r media.Range, read func(c *Clip, i int) ([]byte, error)) (media.Stream, error) {
	c, err := List(path)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(path), err)
	}
	r, ok := r.Of(len(c.frames))
	if !ok {
		return nil, fmt.Errorf("%s: no frame %d", filepath.Base(path), r.First)
	}
	c = c.Part(r)
	return &stream{clip: c, count: len(c.frames), read: read}, nil
}

// Read implements io.Reader.
func (s *stream) Read(p []byte) (int, error) {
	if s.rest.Len() == 0 && s.err == nil && s.next < s.count {
		var b []byte
		b, s.err = s.read(s.clip, s.next)
		s.next++
		s.rest.Reset(b)
	}
	if s.err != nil {
		return 0, s.err
	}
	return s.rest.Read(p)
}

// Wait implements media.Stream. Nothing runs in the background.
func (s *stream) Wait() error { return s.err }
