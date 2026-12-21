package convert

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"

	"rawconv/internal/dng"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/prr"
)

// Preview is a clip's first frame, to look at before converting: the frame
// ratio compressions are calibrated on. It does not change once loaded, so
// its methods may run at the same time.
type Preview struct {
	fw    frameWriter
	first job
	color ColorInfo
}

// LoadPreview reads the first frame of input.
func LoadPreview(ctx context.Context, src Source, input string) (*Preview, error) {
	probe, err := src.ProbeFile(ctx, input)
	if err != nil {
		return nil, err
	}
	if err := checkCodec(input, probe); err != nil {
		return nil, err
	}
	first, err := readFirstFrame(ctx, src, input)
	if err != nil {
		return nil, fmt.Errorf("preview of %s: %w", filepath.Base(input), err)
	}
	fw := frameWriter{probe: probe, camera: cameraInfoFromProbe(probe)}
	fw.measureColor(first)
	// The camera's own offset is left out: it makes up for what Resolve adds
	// to that camera, and the preview adds nothing.
	return &Preview{fw: fw, first: first, color: ColorFromHeader(first.hdr, fw.auto)}, nil
}

// readFirstFrame reads one packet and the frame decoded from it.
func readFirstFrame(ctx context.Context, src Source, input string) (job, error) {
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
	return job{buf: buf, hdr: hdr}, nil
}

// RestoredFrame is the frame as a compression leaves it.
type RestoredFrame struct {
	dng.Restored
	// Limited: the clip's noise kept the compression from reaching its
	// ratio, so the frame is larger than the mode's name says.
	Limited bool
}

// Restore compresses the frame with c, calibrated as a conversion would,
// and returns what is left of it.
func (p *Preview) Restore(c dng.Compression) (RestoredFrame, error) {
	fw, err := p.calibrated(c)
	if err != nil {
		return RestoredFrame{}, err
	}
	restored, err := dng.Restore(fw.frame(p.first))
	return RestoredFrame{Restored: restored, Limited: fw.limited()}, err
}

// FrameBytes is about how many bytes the frame takes compressed with c.
func (p *Preview) FrameBytes(c dng.Compression) (int64, error) {
	fw, err := p.calibrated(c)
	if err != nil {
		return 0, err
	}
	return fw.frameBytes(p.first)
}

// calibrated is a writer set up to compress the frame with c.
func (p *Preview) calibrated(c dng.Compression) (*frameWriter, error) {
	fw := p.fw // a copy: calibrate writes to it
	fw.compression = c
	if c.TargetRatio() > 0 {
		if _, err := fw.calibrate(p.first); err != nil {
			return nil, fmt.Errorf("calibrating %v: %w", c, err)
		}
	}
	return &fw, nil
}

// checkCodec reports a clip that is not ProRes RAW.
func checkCodec(input string, p ffmpeg.Probe) error {
	if p.Codec != ffmpeg.ProResRAWCodec {
		return fmt.Errorf("%s: codec is %q, %w", filepath.Base(input), p.Codec, ErrNotProResRAW)
	}
	return nil
}
