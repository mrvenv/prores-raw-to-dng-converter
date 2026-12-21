package convert

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"rawconv/internal/media"
	"rawconv/internal/prr"
	"rawconv/internal/timecode"
)

// Sizes of the CinemaDNG pipeline.
const (
	// minAutoWorkers and maxAutoWorkers bound the automatic worker count,
	// which is otherwise one per CPU.
	minAutoWorkers = 2
	maxAutoWorkers = 6
	// spareFrameBuffers are frame buffers beyond one per worker, so the
	// reader can fill the next frame while every worker is busy.
	spareFrameBuffers = 2
	// Read buffers for the packet and frame streams; the frame one carries
	// whole 16-bit frames, so it gets the larger buffer.
	packetReadBuffer = 4 << 20
	decodeReadBuffer = 8 << 20
)

// sequence is a conversion to CinemaDNG while it runs: one goroutine reads
// the frames in order, workers compress and write them.
type sequence struct {
	opt Options
	res *Result
	// fw is complete before the first job is sent, and only read after.
	fw      frameWriter
	total   int // frames to write, 0 if unknown
	workers int
	jobs    chan job
	// free holds the frame buffers that are not in use.
	free chan []byte

	mu   sync.Mutex // guards the rest
	done int
	// failure is the first error; cancel stops everything after it.
	failure error
	cancel  context.CancelFunc
}

// writeSequence writes input as CinemaDNG frames, with its audio next to
// them, into res.OutDir and completes res.
func writeSequence(ctx context.Context, src media.Source, input string, opt Options, res *Result) error {
	probe := res.Probe
	opt.logf("%s", exposureSummary(res.Camera, opt.ExposureOffset))
	opt.logf("%s: %dx%d, %.3f fps, %d frames, TC %s, audio=%v",
		filepath.Base(input), probe.Width, probe.Height, probe.FPS(), probe.Frames, probe.TimeCode, probe.HasAudio)
	if err := newSequence(input, opt, res).run(ctx, src, input); err != nil {
		return err
	}
	if opt.Audio && probe.HasAudio {
		req := media.AudioRequest{Input: input, WAV: filepath.Join(res.OutDir, opt.outputName(input)+wavExt)}
		if !opt.Range.IsWhole() && probe.FPS() > 0 {
			req.Start, req.Duration = framesDuration(opt.Range.First, probe.FPS()), framesDuration(res.Frames, probe.FPS())
		}
		if err := src.ExtractAudio(ctx, req); err != nil {
			return err
		}
	}
	if err := recordFinished(res.OutDir, input, probe, opt, output{frames: res.Frames}); err != nil {
		return fmt.Errorf("write metadata: %w", err)
	}
	return nil
}

func newSequence(input string, opt Options, res *Result) *sequence {
	workers := opt.Workers
	if workers <= 0 {
		workers = max(minAutoWorkers, min(runtime.NumCPU(), maxAutoWorkers))
	}
	return &sequence{
		opt: opt, res: res, total: opt.Range.Frames(res.Probe.Frames), workers: workers,
		jobs: make(chan job, workers), free: make(chan []byte, workers+spareFrameBuffers),
		fw: frameWriter{
			outDir: res.OutDir, base: opt.outputName(input), probe: res.Probe, tc: opt.startTimecode(res.Probe),
			compression: opt.Compression, texture: factor(opt.Texture), noiseStrength: factor(opt.Noise),
			start: opt.Range.First, camera: res.Camera, exposureOffset: opt.ExposureOffset,
		},
	}
}

// startTimecode is the clip's timecode, or nil if it has none that is valid.
func (o Options) startTimecode(p media.Probe) *timecode.TC {
	if p.TimeCode == "" {
		return nil
	}
	tc, err := timecode.Parse(p.TimeCode, p.FPS())
	if err != nil {
		o.logf("warning: %v", err)
		return nil
	}
	return &tc
}

// run writes every frame. When it returns, no work is left running.
func (s *sequence) run(ctx context.Context, src media.Source, input string) error {
	ctx, s.cancel = context.WithCancel(ctx)
	defer s.cancel()
	packets, err := src.Packets(ctx, input, s.opt.Range)
	if err != nil {
		return err
	}
	frames, err := src.Frames(ctx, input, s.opt.Range)
	if err != nil {
		s.cancel()
		// The packet stream was just stopped by cancel; its error says only
		// that, and the failure to start decoding is the cause to report.
		_ = packets.Wait()
		return err
	}
	var workers sync.WaitGroup
	for range s.workers {
		workers.Go(func() { s.write(ctx) })
	}
	readErr := s.read(ctx, packets, frames)
	if readErr != nil {
		s.fail(readErr)
	}
	close(s.jobs)
	workers.Wait()
	packetsErr, framesErr := packets.Wait(), frames.Wait()
	switch {
	case errors.Is(readErr, ErrDecode) && framesErr != nil:
		// The stream's own error, known only now, carries the cause.
		return fmt.Errorf("%w: %w", readErr, framesErr)
	case s.failure != nil:
		return s.failure
	case ctx.Err() != nil:
		return ctx.Err()
	case packetsErr != nil:
		return packetsErr
	case framesErr != nil:
		return framesErr
	}
	s.res.Frames = s.done
	return nil
}

// fail keeps the first error and stops the conversion.
func (s *sequence) fail(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failure == nil {
		s.failure = err
		s.cancel()
	}
}

// write is a worker: it writes the frames it gets until there are no more.
// After a failure it only drains them, so that read never blocks.
func (s *sequence) write(ctx context.Context) {
	for j := range s.jobs {
		if ctx.Err() == nil {
			if err := s.fw.write(j); err != nil {
				s.fail(err)
			} else {
				s.written()
			}
		}
		s.free <- j.buf
	}
}

func (s *sequence) written() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.done++
	if s.opt.Progress != nil {
		s.opt.Progress(s.done, s.total)
	}
}

// read pairs every packet's header with its decoded frame and passes them on
// to the workers, until the clip ends or ctx is cancelled.
func (s *sequence) read(ctx context.Context, packets, frames io.Reader) error {
	reader := prr.NewPacketReader(bufio.NewReaderSize(packets, packetReadBuffer))
	decoded := bufio.NewReaderSize(frames, decodeReadBuffer)
	frameSize := 0
	var crop image.Rectangle
	for i := 0; ctx.Err() == nil; i++ {
		pkt, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading packets: %w", err)
		}
		hdr, err := prr.ParseHeader(pkt)
		if err != nil {
			return fmt.Errorf("frame %d: %w", i, err)
		}
		size := hdr.Width * hdr.Height * bytesPerSensel
		if i == 0 {
			s.res.Header = hdr
			frameSize = size
			if crop, err = s.opt.Crop.In(hdr); err != nil {
				return err
			}
			for range cap(s.free) {
				s.free <- make([]byte, size)
			}
		} else if size != frameSize {
			return fmt.Errorf("frame %d: resolution changed mid-clip", i)
		}
		j := job{idx: i, hdr: hdr.Cropped(crop)}
		select {
		case buf := <-s.free:
			j.buf = buf[:frameSize] // a crop has shortened it
		case <-ctx.Done():
			return nil // run reports it
		}
		if _, err := io.ReadFull(decoded, j.buf); err != nil {
			return fmt.Errorf("%w %d: %w", ErrDecode, i, err)
		}
		if crop != hdr.Bounds() {
			j.buf = cropSensels(j.buf, hdr.Width, crop)
		}
		if i == 0 {
			if err := s.prepare(j); err != nil {
				return err
			}
		}
		s.jobs <- j
	}
	return nil
}

// prepare settles from the first frame what holds for the whole clip.
func (s *sequence) prepare(first job) error {
	s.res.Color = s.fw.measureColor(first)
	logColor(s.opt, first.hdr, s.res.Color, s.fw.auto)
	if s.opt.Noise > 0 {
		s.fw.measureNoise(first)
		s.opt.logNoise(s.fw.noise)
	}
	if s.opt.Compression.TargetRatio() > 0 {
		report, err := s.fw.calibrate(first)
		if err != nil {
			return fmt.Errorf("calibrating %v: %w", s.opt.Compression, err)
		}
		for _, line := range report {
			s.opt.logf("%s", line)
		}
	}
	if err := s.opt.logSize(&s.fw, first); err != nil {
		return fmt.Errorf("estimating the size: %w", err)
	}
	return nil
}

// logSize logs about how much the whole clip will take, going by its first
// frame, and warns when the disk is too small for it.
func (o Options) logSize(fw *frameWriter, first job) error {
	frameBytes, err := fw.frameBytes(first)
	if err != nil {
		return err
	}
	// first is cropped already.
	if size := EstimateSize(fw.probe, frameBytes, Options{Range: o.Range}); size > 0 {
		o.logf("estimated size: ≈ %s", FormatSize(size))
		o.warnIfFull(size)
	}
	return nil
}

// wavExt names the audio file next to the frames.
const wavExt = ".wav"

// framesDuration is how long n frames last at fps, so audio trimmed to it
// matches a part of the clip.
func framesDuration(n int, fps float64) time.Duration {
	return time.Duration(float64(n) / fps * float64(time.Second))
}
