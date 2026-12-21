package ffmpeg

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os/exec"
	"strings"

	"rawconv/internal/media"
)

// Arguments of the processes Tools starts for a conversion.
const (
	logLevel   = "error"
	firstVideo = "0:v:0"
	firstAudio = "0:a:0"
	stdout     = "-"
	// decodeThreadType makes ffmpeg decode the tiles of one frame in
	// parallel. Its default, frame threading, keeps prores_raw on one core
	// before FFmpeg 9.1; slice threading decoded a 5.7K clip five to seven
	// times faster there. In 9.1 both are as fast.
	decodeThreadType = "slice"
	// noCropping keeps the full sensor area; the camera's crop goes into the
	// DNG as DefaultCrop instead.
	noCropping = "none"
	// bayerFormat is the decoded frame layout: 16-bit little-endian RGGB.
	bayerFormat = "bayer_rggb16le"
	// audioCodec stores the WAV as 24-bit PCM.
	audioCodec = "pcm_s24le"
	// secondsFormat is a time or duration for -ss and -t.
	secondsFormat = "%.6f"
)

// Names of the two video streams, used in their error messages.
const (
	packetsStream = "packets"
	decodeStream  = "decode"
)

// Packets streams the raw ProRes RAW packets of the frames r of input's
// first video track, unchanged, for the per-frame metadata in their headers.
func (t Tools) Packets(ctx context.Context, input string, r media.Range) (media.Stream, error) {
	seek, err := t.seek(ctx, input, r)
	if err != nil {
		return nil, err
	}
	args := append([]string{"-v", logLevel, "-nostdin"}, seek...)
	args = append(args, "-i", input, "-map", firstVideo)
	args = append(args, frameLimit(r)...)
	args = append(args, "-c", "copy", "-f", "data", stdout)
	return t.start(ctx, packetsStream, args)
}

// Frames streams the decoded frames r of input's first video track as
// bayer_rggb16le, full sensor area, one frame after another.
func (t Tools) Frames(ctx context.Context, input string, r media.Range) (media.Stream, error) {
	seek, err := t.seek(ctx, input, r)
	if err != nil {
		return nil, err
	}
	args := append([]string{"-v", logLevel, "-nostdin", "-thread_type", decodeThreadType, "-apply_cropping", noCropping}, seek...)
	args = append(args, "-i", input, "-map", firstVideo)
	args = append(args, frameLimit(r)...)
	args = append(args, "-f", "rawvideo", "-pix_fmt", bayerFormat, stdout)
	return t.start(ctx, decodeStream, args)
}

// seek are the input options that start at frame r.First. Every ProRes RAW
// frame is a key frame, and -noaccurate_seek starts at the last one before
// the given time, so a time in the middle of the frame is safe from rounding.
func (t Tools) seek(ctx context.Context, input string, r media.Range) ([]string, error) {
	if r.First == 0 {
		return nil, nil
	}
	probe, err := t.ProbeFile(ctx, input)
	if err != nil {
		return nil, err
	}
	if probe.FPS() <= 0 {
		return nil, fmt.Errorf("%s: the frame rate is not known, so frame %d cannot be found", input, r.First)
	}
	const middle = 0.5
	return []string{"-noaccurate_seek", "-ss", fmt.Sprintf(secondsFormat, (float64(r.First)+middle)/probe.FPS())}, nil
}

// ExtractAudio writes the first audio track of req.Input to req.WAV as
// 24-bit PCM.
func (t Tools) ExtractAudio(ctx context.Context, req media.AudioRequest) error {
	args := []string{"-v", logLevel, "-nostdin", "-y", "-i", req.Input, "-map", firstAudio, "-c:a", audioCodec}
	if req.Start > 0 {
		// After the input: exact to the sample, at the cost of reading what is left out.
		args = append(args, "-ss", fmt.Sprintf(secondsFormat, req.Start.Seconds()))
	}
	if req.Duration > 0 {
		args = append(args, "-t", fmt.Sprintf(secondsFormat, req.Duration.Seconds()))
	}
	args = append(args, req.WAV)
	if out, err := Command(ctx, t.FFmpeg, args...).CombinedOutput(); err != nil {
		return fmt.Errorf("audio: %w %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

func frameLimit(r media.Range) []string {
	if r.Count <= 0 {
		return nil
	}
	return []string{"-frames:v", fmt.Sprint(r.Count)}
}

// start runs ffmpeg with args and returns its standard output as a media.Stream.
func (t Tools) start(ctx context.Context, name string, args []string) (media.Stream, error) {
	s := &processStream{name: name, cmd: Command(ctx, t.FFmpeg, args...)}
	s.cmd.Stderr = &s.stderr
	out, err := s.cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg (%s): %w", name, err)
	}
	if err := s.cmd.Start(); err != nil {
		return nil, fmt.Errorf("start ffmpeg (%s): %w", name, err)
	}
	s.out = out
	return s, nil
}

// processStream is the standard output of an ffmpeg process.
type processStream struct {
	name string
	cmd  *exec.Cmd
	out  io.ReadCloser
	// stderr is written by exec's copying goroutine until cmd.Wait returns,
	// so it is read only after that.
	stderr bytes.Buffer
}

func (s *processStream) Read(p []byte) (int, error) { return s.out.Read(p) }

func (s *processStream) Wait() error {
	// Draining lets the process exit if reading stopped early. Once the
	// process ends or is killed the pipe closes, so a copy error says
	// nothing that the process's own exit status does not.
	_, _ = io.Copy(io.Discard, s.out)
	if err := s.cmd.Wait(); err != nil {
		return fmt.Errorf("ffmpeg (%s): %w %s", s.name, err, strings.TrimSpace(s.stderr.String()))
	}
	return nil
}
