package convert

import (
	"context"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rawconv/internal/cdng"
	"rawconv/internal/media"
	"rawconv/internal/mov"
	"rawconv/internal/noise"
	"rawconv/internal/prr"
	"rawconv/internal/transrate"
)

// rawClip is an open source of ProRes RAW frames: a movie that holds them, or
// a CinemaDNG folder they are made from. Its frames may be read at the same
// time.
type rawClip interface {
	io.Closer
	// describe is what a target size is worked out from.
	describe() transrate.Clip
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

// selection is the part of a clip to read; its frames count from the first
// one kept.
type selection struct {
	frames media.Range
	crop   Crop
}

// openClip opens the part sel of the clip at input.
func openClip(input string, sel selection) (rawClip, error) {
	if cdng.IsClip(input) {
		return openDNGClip(input, sel)
	}
	clip, err := openMovie(input)
	if err != nil {
		return nil, err
	}
	if err := clip.selectPart(sel); err != nil {
		_ = clip.Close() // only read; the other error is the one to report
		return nil, fmt.Errorf("%s: %w", filepath.Base(input), err)
	}
	return clip, nil
}

// cropPacket cuts a packet to crop.
func cropPacket(pkt []byte, err error, crop image.Rectangle) ([]byte, error) {
	if err != nil {
		return nil, err
	}
	return prr.Crop(pkt, crop)
}

// scaled is about what size bytes of a frame of h become once it is cropped.
func scaled(size int, h prr.Header, crop image.Rectangle) int {
	return int(int64(size) * int64(crop.Dx()*crop.Dy()) / int64(max(h.Width*h.Height, 1)))
}

// movieClip is an open movie. Recompression reads the file itself and
// not through a Source: it copies the container byte for byte, which no
// decoder hands out.
type movieClip struct {
	*os.File
	movie *mov.Movie
	// frames are the ones selected, and first how many come before them.
	frames []mov.Sample
	first  int
	header prr.Header // of the first one, whole
	crop   image.Rectangle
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
	return &movieClip{File: f, movie: movie, frames: movie.Samples}, nil
}

// selectPart leaves only sel of the clip.
func (c *movieClip) selectPart(sel selection) error {
	r, ok := sel.frames.Of(len(c.movie.Samples))
	if !ok || len(c.movie.Samples) == 0 {
		return errOutside
	}
	if !r.IsWhole() {
		c.first = r.First
		c.frames = c.movie.InOrder()[r.First : r.First+r.Frames(len(c.movie.Samples))]
	}
	pkt, err := c.movie.ReadSample(c.frames[0])
	if err != nil {
		return err
	}
	if c.header, err = prr.ParseHeader(pkt); err != nil {
		return err
	}
	c.crop, err = sel.crop.In(c.header)
	return err
}

// isWhole reports whether nothing of the clip is left out.
func (c *movieClip) isWhole() bool {
	return len(c.frames) == len(c.movie.Samples) && c.crop == c.header.Bounds()
}

func parseMovie(f *os.File) (*mov.Movie, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return mov.Parse(f, st.Size())
}

func (c *movieClip) describe() transrate.Clip {
	d := transrate.Clip{Width: c.crop.Dx(), Height: c.crop.Dy(), Frames: len(c.frames)}
	for _, size := range c.packetSizes() {
		d.VideoBytes += int64(size)
	}
	other := c.movie.Size() - c.movie.VideoBytes()
	d.FileBytes = d.VideoBytes + int64(float64(other)*float64(len(c.frames))/float64(len(c.movie.Samples)))
	return d
}

func (c *movieClip) packetSizes() []int {
	sizes := make([]int, len(c.frames))
	for i, s := range c.frames {
		sizes[i] = scaled(s.Size, c.header, c.crop)
	}
	return sizes
}

func (c *movieClip) packet(_ context.Context, i int) ([]byte, error) {
	pkt, err := c.movie.ReadSample(c.frames[i])
	return cropPacket(pkt, err, c.crop)
}

// noise implements rawClip. What quantisation left of the noise says too
// little about it.
func (c *movieClip) noise() (noise.Model, error) { return noise.Model{}, nil }

func (c *movieClip) newMovie(out mov.Output, standard bool) (movieWriter, error) {
	tag := c.movie.Tag
	if standard {
		tag = mov.TagProResRAW
	}
	if c.isWhole() {
		return c.movie.NewWriter(out, tag), nil
	}
	cut := mov.Cut{First: c.first, Frames: len(c.frames), Tag: tag}
	if c.crop != c.header.Bounds() {
		cut.Width, cut.Height = c.crop.Dx(), c.crop.Dy()
	}
	return c.movie.NewCutter(out, cut)
}

// dngClip is a CinemaDNG folder.
type dngClip struct {
	*cdng.Clip
	header prr.Header // of its frames, whole
	crop   image.Rectangle
	// movie is what is being made of it, or nil.
	movie *cdng.Movie
}

func openDNGClip(input string, sel selection) (rawClip, error) {
	clip, err := cdng.Open(input)
	if err != nil {
		return nil, err
	}
	r, ok := sel.frames.Of(len(clip.Sizes()))
	if !ok {
		return nil, fmt.Errorf("%s: %w", filepath.Base(input), errOutside)
	}
	c := &dngClip{Clip: clip.Part(r)}
	if c.header, err = clip.Header(); err == nil {
		c.crop, err = sel.crop.In(c.header)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", filepath.Base(input), err)
	}
	return c, nil
}

// Close implements io.Closer. The frames' files are not kept open, the audio
// is.
func (c *dngClip) Close() error {
	if c.movie == nil {
		return nil
	}
	return c.movie.Release()
}

func (c *dngClip) describe() transrate.Clip {
	d := transrate.Clip{Width: c.crop.Dx(), Height: c.crop.Dy(), Frames: len(c.Sizes())}
	for _, size := range c.packetSizes() {
		d.VideoBytes += int64(size)
	}
	d.FileBytes = d.VideoBytes + c.Size() - c.FramesSize()
	return d
}

func (c *dngClip) packetSizes() []int {
	sizes := make([]int, len(c.Sizes()))
	for i, size := range c.Sizes() {
		sizes[i] = scaled(size, c.header, c.crop)
	}
	return sizes
}

func (c *dngClip) packet(ctx context.Context, i int) ([]byte, error) {
	pkt, err := c.Packet(ctx, i)
	return cropPacket(pkt, err, c.crop)
}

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
	movie, err := c.NewMovie(out, cdng.Picture{Width: c.crop.Dx(), Height: c.crop.Dy(), Tag: tag})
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
