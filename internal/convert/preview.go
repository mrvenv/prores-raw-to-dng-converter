package convert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"runtime"

	"rawconv/internal/color"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/prr"
	"rawconv/internal/transrate"
)

// Preview is a clip's first frame, to look at before converting: the frame
// ratio compressions are calibrated on. It does not change once loaded, so
// its methods may run at the same time.
type Preview struct {
	input string
	fw    frameWriter
	first job
	color color.Info
}

// LoadPreview reads the first frame of input.
func LoadPreview(ctx context.Context, src media.Source, input string) (*Preview, error) {
	probe, err := src.ProbeFile(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := FormatProResRAW.Accepts(probe); err != nil { // the format that takes every clip
		return nil, fmt.Errorf("%s: %w", filepath.Base(input), err)
	}
	first, err := readFirstFrame(ctx, src, input)
	if err != nil {
		return nil, fmt.Errorf("preview of %s: %w", filepath.Base(input), err)
	}
	fw := frameWriter{probe: probe, camera: cameraInfoFromProbe(probe)}
	fw.measureColor(first)
	// The camera's own offset is left out: it makes up for what Resolve adds
	// to that camera, and the preview adds nothing.
	return &Preview{input: input, fw: fw, first: first, color: color.FromHeader(first.hdr, fw.auto)}, nil
}

// readFirstFrame reads one packet and the frame decoded from it.
func readFirstFrame(ctx context.Context, src media.Source, input string) (job, error) {
	const frames = 1
	packets, err := src.Packets(ctx, input, frames)
	if err != nil {
		return job{}, err
	}
	decoded, err := src.Frames(ctx, input, frames)
	if err != nil {
		return job{}, errors.Join(err, packets.Wait())
	}
	first, readErr := readFrame(packets, decoded)
	// The streams' own errors carry the cause of a failed read.
	if err := errors.Join(readErr, packets.Wait(), decoded.Wait()); err != nil {
		return job{}, err
	}
	return first, nil
}

func readFrame(packets, decoded io.Reader) (job, error) {
	pkt, err := prr.NewPacketReader(packets).Next()
	if err != nil {
		return job{}, fmt.Errorf("reading packet: %w", err)
	}
	hdr, err := prr.ParseHeader(pkt)
	if err != nil {
		return job{}, err
	}
	buf := make([]byte, hdr.Width*hdr.Height*bytesPerSensel)
	if _, err := io.ReadFull(decoded, buf); err != nil {
		return job{}, fmt.Errorf("decoding: %w", err)
	}
	return job{pkt: pkt, buf: buf, hdr: hdr}, nil
}

// RestoredFrame is the frame as a compression leaves it.
type RestoredFrame struct {
	dng.Restored
	// Limited: the frame is larger than asked for. The clip's noise kept a
	// DNG compression from reaching its ratio, or ProRes RAW has no coarser
	// quantisation.
	Limited bool
}

// Restore compresses the frame as a conversion to CinemaDNG with opt would,
// and returns what is left of it.
func (p *Preview) Restore(opt Options) (RestoredFrame, error) {
	fw, err := p.calibrated(opt)
	if err != nil {
		return RestoredFrame{}, err
	}
	restored, err := dng.Restore(fw.frame(p.first))
	return RestoredFrame{Restored: restored, Limited: fw.limited()}, err
}

// RestoreProResRAW compresses the frame as a conversion to ProRes RAW with
// opt would, and returns what is left of it.
func (p *Preview) RestoreProResRAW(ctx context.Context, opt Options) (RestoredFrame, error) {
	clip, err := openClip(p.input)
	if err != nil {
		return RestoredFrame{}, err
	}
	source := clip.describe(p.fw.probe)
	budget := transrate.NewBudget(opt.Target.VideoBudget(source), source.VideoBytes)
	pool, share := transrate.NewPool(runtime.NumCPU()), budget.Share(clip.packetSizes()[0])
	tuning, err := opt.tuning(clip)
	if err := errors.Join(err, clip.Close()); err != nil {
		return RestoredFrame{}, err
	}
	frame, err := transrate.Analyze(ctx, pool, p.first.pkt, transrate.Goal{Budget: share, Tuning: tuning})
	if err != nil {
		return RestoredFrame{}, err
	}
	choice := frame.Fit(share)
	data, err := frame.Restore(ctx, pool, choice)
	return RestoredFrame{Restored: dng.Restored{Data: data, Size: choice.Size}, Limited: choice.Size > share}, err
}

// FrameBytes is about how many bytes the frame takes as CinemaDNG with opt.
func (p *Preview) FrameBytes(opt Options) (int64, error) {
	fw, err := p.calibrated(opt)
	if err != nil {
		return 0, err
	}
	return fw.frameBytes(p.first)
}

// calibrated is a writer set up to compress the frame with opt.
func (p *Preview) calibrated(opt Options) (*frameWriter, error) {
	if err := FormatCinemaDNG.Accepts(p.fw.probe); err != nil {
		return nil, err
	}
	fw := p.fw // a copy: calibrate writes to it
	c := opt.Compression
	fw.compression, fw.keepTexture = c, opt.KeepTexture
	if opt.NoiseAware {
		fw.measureNoise(p.first)
	}
	if c.TargetRatio() > 0 {
		if _, err := fw.calibrate(p.first); err != nil {
			return nil, fmt.Errorf("calibrating %v: %w", c, err)
		}
	}
	return &fw, nil
}
