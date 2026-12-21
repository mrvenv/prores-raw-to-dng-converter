// Package media says what a clip is, whichever format it comes in: its
// description, and the Source that a conversion reads it through.
package media

import (
	"context"
	"io"
	"time"
)

// ProResRAWCodec is Probe.Codec of ProRes RAW, as ffmpeg spells it.
const ProResRAWCodec = "prores_raw"

// CinemaDNGCodec is Probe.Codec of a folder of DNG frames.
const CinemaDNGCodec = "cinemadng"

// Probe describes an input clip.
type Probe struct {
	Codec           string
	Width, Height   int
	FrameRateN      int
	FrameRateD      int
	Frames          int
	Duration        float64
	TimeCode        string
	HasAudio        bool
	AudioSampleRate int
	// FormatTags and VideoTags are the container and video-stream metadata
	// exactly as the source has them.
	FormatTags map[string]string
	VideoTags  map[string]string
}

// FPS is the frame rate, or 0 when it is not known.
func (p Probe) FPS() float64 {
	if p.FrameRateD == 0 {
		return 0
	}
	return float64(p.FrameRateN) / float64(p.FrameRateD)
}

// Source is everything a conversion reads from a clip. The
// conversion runs no processes itself: ffmpeg.Tools is the desktop Source,
// running ffmpeg and ffprobe; a platform that cannot start processes (iOS, Android) supplies
// its own, backed by a linked decoder library or the system's decoder.
type Source interface {
	// ProbeFile describes the clip.
	ProbeFile(ctx context.Context, path string) (Probe, error)
	// Packets streams the raw ProRes RAW packets of the frames r of the first
	// video track, read with prr.PacketReader.
	Packets(ctx context.Context, path string, r Range) (Stream, error)
	// Frames streams the same frames decoded to bayer_rggb16le, full sensor
	// area, Width*Height*2 bytes each, in packet order.
	Frames(ctx context.Context, path string, r Range) (Stream, error)
	// ExtractAudio writes the first audio track as a 24-bit WAV.
	ExtractAudio(ctx context.Context, req AudioRequest) error
}

// Stream is the output of a running producer, such as an ffmpeg process.
type Stream interface {
	io.Reader
	// Wait must be called once reading stops, at EOF or early. It discards
	// the rest of the output, so the producer can finish, and reports how
	// the producer ended, with its own diagnostics.
	Wait() error
}

// AudioRequest describes an audio extraction.
type AudioRequest struct {
	Input string
	// WAV is the file to write, overwritten if it exists.
	WAV string
	// Start and Duration trim the audio; a Duration of 0 keeps all that
	// follows Start.
	Start, Duration time.Duration
}
