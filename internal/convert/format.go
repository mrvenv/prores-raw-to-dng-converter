package convert

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"rawconv/internal/ffmpeg"
	"rawconv/internal/transrate"
)

// Format is what a conversion writes.
type Format int

// The output formats.
const (
	FormatCinemaDNG Format = iota
	// FormatProResRAW is the same clip with fewer bits per frame.
	FormatProResRAW
)

// Formats lists the output formats in the order to offer them.
var Formats = []Format{FormatCinemaDNG, FormatProResRAW}

// String is the format's name on the command line and in output names.
func (f Format) String() string {
	if f == FormatProResRAW {
		return "prores-raw"
	}
	return "dng"
}

// Label is the format's name for people.
func (f Format) Label() string {
	if f == FormatProResRAW {
		return "ProRes RAW (smaller)"
	}
	return "CinemaDNG"
}

// ParseFormat is the format whose String is s.
func ParseFormat(s string) (Format, error) {
	for _, f := range Formats {
		if f.String() == s {
			return f, nil
		}
	}
	return 0, fmt.Errorf("unknown format %q", s)
}

// Errors of Options.Validate.
var (
	errNoTarget   = errors.New("ProRes RAW output needs a target size")
	errWholeClips = errors.New("ProRes RAW output is always the whole clip; the number of frames cannot be limited")
)

// Validate reports settings that cannot be used.
func (o Options) Validate() error {
	if o.Format != FormatProResRAW {
		return ValidateExposureOffset(o.ExposureOffset)
	}
	if !o.Target.IsSet() {
		return errNoTarget
	}
	if o.MaxFrames > 0 {
		return errWholeClips
	}
	return nil
}

// pathPercent spells "%" in output names: shells and URLs give it a meaning
// of its own.
const pathPercent = "pct"

// outputName is the name of the folder and files made from input: see
// OutputName, or "clip_prores-raw-50pct".
func (o Options) outputName(input string) string {
	if o.Format != FormatProResRAW {
		return OutputName(input, o.Compression)
	}
	clip := strings.TrimSuffix(filepath.Base(input), filepath.Ext(input))
	return clip + nameSeparator + o.Format.String() + "-" + strings.ReplaceAll(o.Target.String(), "%", pathPercent)
}

// EstimateProResRAW is about how large the clip probed as p, a file of
// sourceSize bytes, becomes with target t. Its audio is so small next to
// the video that all of the file counts as video.
func EstimateProResRAW(p ffmpeg.Probe, sourceSize int64, t transrate.Target) int64 {
	return max(t.VideoBudget(transrate.Clip{
		Width: p.Width, Height: p.Height, Frames: p.Frames, FileBytes: sourceSize, VideoBytes: sourceSize,
	}), 0)
}
