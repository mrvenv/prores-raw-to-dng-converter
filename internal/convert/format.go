package convert

import (
	"errors"
	"fmt"
	"strings"

	"rawconv/internal/cdng"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/transrate"
)

// Format is what a conversion writes.
type Format int

// The output formats.
const (
	FormatCinemaDNG Format = iota
	// FormatProResRAW is the same clip with fewer bits per frame, or a
	// CinemaDNG clip as ProRes RAW.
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
		return "ProRes RAW"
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
	errNoTexture  = errors.New("this compression smooths no texture; psy-RD is for the resolve-* modes and ProRes RAW")
	errNoCurve    = errors.New("this compression loses nothing that a noise model could help with; choose 12bit, a ratio or ProRes RAW")
	errWholeClips = errors.New("ProRes RAW output is always the whole clip; the number of frames cannot be limited")
)

// Validate reports settings that cannot be used.
func (o Options) Validate() error {
	if o.Format != FormatProResRAW {
		if o.KeepTexture && !TextureApplies(o.Format, o.Compression) {
			return errNoTexture
		}
		if o.NoiseAware && !NoiseApplies(o.Format, o.Compression, true) {
			return errNoCurve
		}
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

// TextureApplies reports whether KeepTexture changes what is made: only DCT
// compression smooths texture away. c is for CinemaDNG.
func TextureApplies(f Format, c dng.Compression) bool { return f == FormatProResRAW || c.IsDCT() }

// NoiseApplies reports whether NoiseAware changes what is made. c is for
// CinemaDNG; fromDNG is whether the source is. ProRes RAW made from ProRes
// RAW is left out: there quantisation has changed the noise, and no CinemaDNG
// is involved whose curve it could shape.
func NoiseApplies(f Format, c dng.Compression, fromDNG bool) bool {
	if f == FormatProResRAW {
		return fromDNG
	}
	return c.HasCurve()
}

// errOnlyProResRAW: CinemaDNG was asked for from CinemaDNG.
var errOnlyProResRAW = errors.New("a CinemaDNG clip can only be converted to ProRes RAW")

// Accepts reports why a clip probed as p cannot be converted to f, or nil.
func (f Format) Accepts(p media.Probe) error {
	switch {
	case p.Codec == media.CinemaDNGCodec && f != FormatProResRAW:
		return errOnlyProResRAW
	case p.Codec != media.CinemaDNGCodec && p.Codec != media.ProResRAWCodec:
		return fmt.Errorf("codec is %q, %w", p.Codec, ErrNotProResRAW)
	}
	return nil
}

// pathPercent spells "%" in output names: shells and URLs give it a meaning
// of its own.
const pathPercent = "pct"

// Endings of output names that keep versions with other tuning apart.
const (
	keepTextureSuffix = "-psy"
	noiseAwareSuffix  = "-noise"
)

// outputName is the name of the folder and files made from input: see
// OutputName, or "clip_prores-raw-50pct"; both end in "-psy-noise" with
// that tuning.
func (o Options) outputName(input string) string {
	name := OutputName(input, o.Compression)
	if o.Format == FormatProResRAW {
		name = clipName(input) + nameSeparator + o.Format.String() + "-" + strings.ReplaceAll(o.Target.String(), "%", pathPercent)
	}
	if o.KeepTexture {
		name += keepTextureSuffix
	}
	if o.usesNoise(input) {
		name += noiseAwareSuffix
	}
	return name
}

// usesNoise reports whether NoiseAware changes what is made from input.
func (o Options) usesNoise(input string) bool {
	return o.NoiseAware && NoiseApplies(o.Format, o.Compression, cdng.IsClip(input))
}

// EstimateProResRAW is about how large the clip probed as p, a file of
// sourceSize bytes, becomes with target t. Its audio is so small next to
// the video that all of the file counts as video.
func EstimateProResRAW(p media.Probe, sourceSize int64, t transrate.Target) int64 {
	return max(t.VideoBudget(transrate.Clip{
		Width: p.Width, Height: p.Height, Frames: p.Frames, FileBytes: sourceSize, VideoBytes: sourceSize,
	}), 0)
}
