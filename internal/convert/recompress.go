package convert

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"

	"rawconv/internal/ffmpeg"
	"rawconv/internal/mov"
	"rawconv/internal/prr"
	"rawconv/internal/transrate"
)

const (
	// framesInFlight is how many frames are in memory at once, each being
	// read, measured, coded or waiting to be written. The tiles of all of
	// them share the workers.
	framesInFlight = 6
	// partialExt marks a file that is still being written.
	partialExt = ".partial"
)

// clipFile is an open source clip. Recompression reads the file itself and
// not through a Source: it copies the container byte for byte, which no
// decoder hands out.
type clipFile struct {
	*os.File
	movie *mov.Movie
}

func openClip(input string) (*clipFile, error) {
	f, err := os.Open(input)
	if err != nil {
		return nil, fmt.Errorf("open clip: %w", err)
	}
	movie, err := parseMovie(f)
	if err != nil {
		_ = f.Close() // only read; the parse error is the one to report
		return nil, fmt.Errorf("%s: %w", filepath.Base(input), err)
	}
	return &clipFile{f, movie}, nil
}

func parseMovie(f *os.File) (*mov.Movie, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	return mov.Parse(f, st.Size())
}

// describe is what a target size is worked out from.
func (c *clipFile) describe(p ffmpeg.Probe) transrate.Clip {
	return transrate.Clip{
		Width: p.Width, Height: p.Height, Frames: len(c.movie.Samples),
		FileBytes: c.movie.Size(), VideoBytes: c.movie.VideoBytes(),
	}
}

// recompress writes input as a ProRes RAW clip of about opt.Target into
// res.OutDir and completes res.
func recompress(ctx context.Context, input string, opt Options, res *Result) (err error) {
	clip, err := openClip(input)
	if err != nil {
		return err
	}
	defer func() { _ = clip.Close() }() // only read, so nothing can be lost
	source := clip.describe(res.Probe)
	budget := opt.Target.VideoBudget(source)
	estimate := source.FileBytes - source.VideoBytes + max(budget, 0)
	opt.logf("%s: %dx%d, %d frames, ProRes RAW %s: %s -> about %s", filepath.Base(input), source.Width, source.Height,
		source.Frames, opt.Target, FormatSize(source.FileBytes), FormatSize(estimate))
	if budget == source.VideoBytes {
		opt.logf("warning: the clip is not larger than %s already; it is copied as it is", opt.Target)
	}
	opt.warnIfFull(estimate)

	path := filepath.Join(res.OutDir, opt.outputName(input)+filepath.Ext(input))
	partial := path + partialExt
	out, err := os.Create(partial)
	if err != nil {
		return fmt.Errorf("create clip: %w", err)
	}
	size, err := opt.writeClip(ctx, clip, out, budget, res)
	if err := errors.Join(err, out.Close()); err != nil {
		// Half a clip is of no use; that it cannot be removed adds nothing
		// to why it failed.
		_ = os.Remove(partial)
		return err
	}
	if err := os.Rename(partial, path); err != nil {
		return fmt.Errorf("finish clip: %w", err)
	}
	const percent = 100
	opt.logf("size: %s, %.1f%% of the source", FormatSize(size), percent*float64(size)/float64(source.FileBytes))
	if err := recordFinished(res.OutDir, input, res.Probe, opt, output{res.Frames, size}); err != nil {
		return fmt.Errorf("write metadata: %w", err)
	}
	return nil
}

// writeClip writes the clip with its frames fitted into budget and returns
// the size of the file.
func (o Options) writeClip(ctx context.Context, clip *clipFile, out mov.Output, budget int64, res *Result) (int64, error) {
	tag := clip.movie.Tag
	if o.Target.IsStandard() {
		tag = mov.TagProResRAW
	}
	w := clip.movie.NewWriter(out, tag)
	workers := o.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	video := clip.movie.VideoBytes()
	t := &transcoder{
		clip: clip, pool: transrate.NewPool(workers),
		budget: transrate.NewBudget(budget, video), ratio: float64(max(budget, 0)) / float64(max(video, 1)),
	}
	total := len(clip.movie.Samples)
	err := t.run(ctx, func(pkt []byte) error {
		if res.Frames == 0 {
			hdr, err := prr.ParseHeader(pkt)
			if err != nil {
				return err
			}
			res.Header = hdr
		}
		if err := w.WriteSample(pkt); err != nil {
			return err
		}
		res.Frames++
		if o.Progress != nil {
			o.Progress(res.Frames, total)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	if t.limited > 0 {
		o.logf("warning: %d of %d frames are larger than %s allows, even at the coarsest quantisation", t.limited, total, o.Target)
	}
	return w.Close()
}

// transcoder makes the frames of a clip smaller. Frames are measured and
// coded in parallel; in between, their sizes are settled one after another,
// so each frame's budget knows exactly what those before it took and the
// result does not depend on timing.
type transcoder struct {
	clip   *clipFile
	pool   *transrate.Pool
	budget *transrate.Budget
	// ratio is the part of its size that a frame keeps on average.
	ratio   float64
	limited int // frames that did not fit their budget
}

// result is a value or why there is none.
type result[T any] struct {
	value T
	err   error
}

// start runs work in the background. The channel has room for the result,
// so the goroutine ends even when nobody reads it.
func start[T any](work func() (T, error)) <-chan result[T] {
	done := make(chan result[T], 1)
	go func() {
		value, err := work()
		done <- result[T]{value, err}
	}()
	return done
}

// run passes every frame's new packet to write, in file order. When it
// returns, no work is left running.
func (t *transcoder) run(ctx context.Context, write func([]byte) error) (err error) {
	ctx, cancel := context.WithCancel(ctx)
	samples := t.clip.movie.Samples
	var measuring []<-chan result[*transrate.Frame]
	var coding []<-chan result[[]byte]
	defer func() {
		cancel()
		for _, m := range measuring {
			<-m
		}
		for _, c := range coding {
			<-c
		}
	}()
	next, settled := 0, 0 // samples being measured, and with a settled size
	for written := range samples {
		for ; next < len(samples) && next < written+framesInFlight; next++ {
			s := samples[next]
			measuring = append(measuring, start(func() (*transrate.Frame, error) { return t.measure(ctx, s) }))
		}
		// Settle all frames but the newest half, so that coding overlaps
		// with measuring.
		for len(measuring) > 0 && settled <= written+framesInFlight/2 {
			m := <-measuring[0]
			measuring = measuring[1:]
			if m.err != nil {
				return fmt.Errorf("frame %d: %w", settled, m.err)
			}
			choice := t.settle(m.value, samples[settled].Size)
			coding = append(coding, start(func() ([]byte, error) { return m.value.Encode(ctx, t.pool, choice) }))
			settled++
		}
		c := <-coding[0]
		coding = coding[1:]
		if c.err != nil {
			return fmt.Errorf("frame %d: %w", written, c.err)
		}
		if err := write(c.value); err != nil {
			return fmt.Errorf("frame %d: %w", written, err)
		}
	}
	return nil
}

func (t *transcoder) measure(ctx context.Context, s mov.Sample) (*transrate.Frame, error) {
	pkt, err := t.clip.movie.ReadSample(s)
	if err != nil {
		return nil, err
	}
	return transrate.Analyze(ctx, t.pool, pkt, int(t.ratio*float64(s.Size)))
}

// settle picks how to store the next frame, of size bytes in the source.
func (t *transcoder) settle(f *transrate.Frame, size int) transrate.Choice {
	share := t.budget.Share(size)
	choice := f.Fit(share)
	if choice.Size > share {
		t.limited++
	}
	t.budget.Spend(size, choice.Size)
	return choice
}

// CheckPassthrough runs every frame of the clip at input through the
// transcoder at its own quantisation and fails when a coefficient changes.
// It writes nothing. It is for testing the transcoder on real clips.
func CheckPassthrough(ctx context.Context, input string, opt Options) (transrate.Passthrough, error) {
	var sum transrate.Passthrough
	clip, err := openClip(input)
	if err != nil {
		return sum, err
	}
	defer func() { _ = clip.Close() }() // only read, so nothing can be lost
	pool := transrate.NewPool(runtime.NumCPU())
	for i, s := range clip.movie.Samples {
		pkt, err := clip.movie.ReadSample(s)
		if err != nil {
			return sum, err
		}
		p, err := transrate.CheckPassthrough(ctx, pool, pkt)
		if err != nil {
			return sum, fmt.Errorf("frame %d: %w", i, err)
		}
		sum.Tiles += p.Tiles
		sum.SameBytes += p.SameBytes
		if opt.Progress != nil {
			opt.Progress(i+1, len(clip.movie.Samples))
		}
	}
	return sum, nil
}
