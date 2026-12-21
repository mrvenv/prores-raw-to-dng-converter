package convert

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rawconv/internal/cdng"
	"rawconv/internal/media"
	"rawconv/internal/mov"
	"rawconv/internal/noise"
	"rawconv/internal/transrate"
)

// rawClip is an open source of ProRes RAW frames: a movie that holds them, or
// a CinemaDNG folder they are made from. Its frames may be read at the same
// time.
type rawClip interface {
	io.Closer
	// describe is what a target size is worked out from.
	describe(p media.Probe) transrate.Clip
	// packetSizes are what the frames take in the source.
	packetSizes() []int
	packet(ctx context.Context, i int) ([]byte, error)
	// noise is the sensor's, or not known if the source no longer shows it.
	noise() (noise.Model, error)
	// newMovie starts the output, as ProRes RAW that is not HQ if standard.
	newMovie(out mov.Output, standard bool) (movieWriter, error)
}

// movieWriter takes the new frames of a clip, in order.
type movieWriter interface {
	WriteSample(pkt []byte) error
	// Close finishes the movie and returns its size.
	Close() (int64, error)
}

// openClip opens the clip at input.
func openClip(input string) (rawClip, error) {
	if !cdng.IsClip(input) {
		return openMovie(input)
	}
	clip, err := cdng.Open(input)
	if err != nil {
		return nil, err
	}
	return &dngClip{Clip: clip}, nil
}

// movieClip is an open movie. Recompression reads the file itself and
// not through a Source: it copies the container byte for byte, which no
// decoder hands out.
type movieClip struct {
	*os.File
	movie *mov.Movie
}

func openMovie(input string) (*movieClip, error) {
	f, err := os.Open(input)
	if err != nil {
		return nil, fmt.Errorf("open clip: %w", err)
	}
	movie, err := parseMovie(f)
	if err != nil {
		_ = f.Close() // only read; the parse error is the one to report
		return nil, fmt.Errorf("%s: %w", filepath.Base(input), err)
	}
	return &movieClip{f, movie}, nil
}

func parseMovie(f *os.File) (*mov.Movie, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return mov.Parse(f, st.Size())
}

func (c *movieClip) describe(p media.Probe) transrate.Clip {
	return transrate.Clip{
		Width: p.Width, Height: p.Height, Frames: len(c.movie.Samples),
		FileBytes: c.movie.Size(), VideoBytes: c.movie.VideoBytes(),
	}
}

func (c *movieClip) packetSizes() []int {
	sizes := make([]int, len(c.movie.Samples))
	for i, s := range c.movie.Samples {
		sizes[i] = s.Size
	}
	return sizes
}

func (c *movieClip) packet(_ context.Context, i int) ([]byte, error) {
	return c.movie.ReadSample(c.movie.Samples[i])
}

// noise implements rawClip. What quantisation left of the noise says too
// little about it.
func (c *movieClip) noise() (noise.Model, error) { return noise.Model{}, nil }

func (c *movieClip) newMovie(out mov.Output, standard bool) (movieWriter, error) {
	tag := c.movie.Tag
	if standard {
		tag = mov.TagProResRAW
	}
	return c.movie.NewWriter(out, tag), nil
}

// dngClip is a CinemaDNG folder.
type dngClip struct {
	*cdng.Clip
	// movie is what is being made of it, or nil.
	movie *cdng.Movie
}

// Close implements io.Closer. The frames' files are not kept open, the audio
// is.
func (c *dngClip) Close() error {
	if c.movie == nil {
		return nil
	}
	return c.movie.Release()
}

func (c *dngClip) describe(p media.Probe) transrate.Clip {
	return transrate.Clip{Width: p.Width, Height: p.Height, Frames: len(c.Sizes()), FileBytes: c.Size(), VideoBytes: c.FramesSize()}
}

func (c *dngClip) packetSizes() []int { return c.Sizes() }

func (c *dngClip) packet(ctx context.Context, i int) ([]byte, error) { return c.Packet(ctx, i) }

// noise implements rawClip. It goes by the first frame, as the calibration
// of CinemaDNG ratios does.
func (c *dngClip) noise() (noise.Model, error) {
	f, err := c.Frame(0)
	if err != nil {
		return noise.Model{}, err
	}
	return noise.Measure(noise.Picture{
		Data: f.Data, Width: f.Width, Height: f.Height, BlackLevel: f.BlackLevel, WhiteLevel: f.WhiteLevel,
	}), nil
}

func (c *dngClip) newMovie(out mov.Output, standard bool) (movieWriter, error) {
	tag := mov.TagProResRAWHQ
	if standard {
		tag = mov.TagProResRAW
	}
	movie, err := c.NewMovie(out, tag)
	if err != nil {
		return nil, err
	}
	c.movie = movie
	return movie, nil
}

// movieExt is the extension of the ProRes RAW movie made from input.
func movieExt(input string) string {
	if cdng.IsClip(input) {
		return ".mov"
	}
	return filepath.Ext(input)
}

// clipName is the name of a clip without its extension. A folder has none,
// whatever dots are in its name.
func clipName(input string) string {
	if cdng.IsClip(input) {
		return filepath.Base(input)
	}
	return strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
}

// SourceState is the size of the clip at input and when it last changed.
func SourceState(input string) (size int64, modified time.Time, err error) {
	if cdng.IsClip(input) {
		clip, err := cdng.List(input)
		if err != nil {
			return 0, time.Time{}, err
		}
		return clip.Size(), clip.Modified(), nil
	}
	st, err := os.Stat(input)
	if err != nil {
		return 0, time.Time{}, fmt.Errorf("source: %w", err)
	}
	return st.Size(), st.ModTime(), nil
}
