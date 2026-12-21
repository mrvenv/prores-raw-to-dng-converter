package convert

import (
	"errors"
	"fmt"
	"strconv"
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
	errLossless   = errors.New("lossless output copies the frames, so psy-RD and the noise model have nothing to work on")
	errStrength   = errors.New("psy-RD goes from 0 to 200 percent, the noise model from 0 to 100")
	errOutside    = errors.New("the part to convert lies outside the clip")
	errNoLossless = errors.New("a CinemaDNG clip has no ProRes RAW frames to copy; choose a size")
)

// Validate reports settings that cannot be used.
func (o Options) Validate() error {
	if o.Texture < 0 || o.Texture > MaxTexture || o.Noise < 0 || o.Noise > MaxNoise {
		return errStrength
	}
	if o.Range.First < 0 || o.Range.Count < 0 {
		return errOutside
	}
	if o.Format != FormatProResRAW {
		if o.Texture > 0 && !TextureApplies(o.Format, o.Compression) {
			return errNoTexture
		}
		if o.Noise > 0 && !NoiseApplies(o.Format, o.Compression, true) {
			return errNoCurve
		}
		return ValidateExposureOffset(o.ExposureOffset)
	}
	if !o.Target.IsSet() {
		return errNoTarget
	}
	if o.Target.IsLossless() && (o.Texture > 0 || o.Noise > 0) {
		return errLossless
	}
	return nil
}

// TextureApplies reports whether Texture changes what is made: only DCT
// compression smooths texture away. c is for CinemaDNG.
func TextureApplies(f Format, c dng.Compression) bool { return f == FormatProResRAW || c.IsDCT() }

// NoiseApplies reports whether Noise changes what is made. c is for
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
	textureSuffix = "-psy"
	noiseSuffix   = "-noise"
)

// Endings of output names that keep parts of one clip apart.
const (
	rangeSuffixFormat = "_f%d-%d" // first and last frame, counted from 0
	cropSuffix        = "_crop"
)

// outputName is the name of the folder and files made from input: see
// OutputName, or "clip_prores-raw-50pct"; both end in "-psy-noise" with
// that tuning, or "-psy150-noise50" at another strength, and in
// "_f100-249_crop16to9" for a part of the clip.
func (o Options) outputName(input string) string {
	name := OutputName(input, o.Compression)
	if o.Format == FormatProResRAW {
		name = clipName(input) + nameSeparator + o.Format.String() + "-" + strings.ReplaceAll(o.Target.String(), "%", pathPercent)
	}
	name += strengthSuffix(textureSuffix, o.Texture) + strengthSuffix(noiseSuffix, o.noiseFor(input))
	if r := o.Range; !r.IsWhole() {
		name += fmt.Sprintf(rangeSuffixFormat, r.First, r.First+max(r.Count, 1)-1)
	}
	if o.Crop.IsSet() {
		name += cropSuffix + strings.ReplaceAll(o.Crop.String(), ratioSeparator, pathRatioSeparator)
	}
	return name
}

// strengthSuffix is the ending for tuning at a strength in percent.
func strengthSuffix(name string, strength int) string {
	switch strength {
	case 0:
		return ""
	case UsualStrength:
		return name
	default:
		return name + strconv.Itoa(strength)
	}
}

// noiseFor is Noise where it changes what is made from input, else 0.
func (o Options) noiseFor(input string) int {
	if !NoiseApplies(o.Format, o.Compression, cdng.IsClip(input)) {
		return 0
	}
	return o.Noise
}

// factor turns a strength in percent into a factor.
func factor(percent int) float64 { return float64(percent) / UsualStrength }

// EstimateProResRAW is about how large the clip probed as p, a file of
// sourceSize bytes, becomes with o. Its audio is so small next to the video
// that all of the file counts as video.
func EstimateProResRAW(p media.Probe, sourceSize int64, o Options) int64 {
	r, ok := o.Range.Of(p.Frames)
	if !ok {
		return 0
	}
	frames, area := r.Frames(p.Frames), o.Crop.part(p.Width, p.Height)
	size := int64(float64(sourceSize) * area * float64(frames) / float64(max(p.Frames, 1)))
	return max(o.Target.VideoBudget(transrate.Clip{
		Width: int(float64(p.Width) * area), Height: p.Height, Frames: frames, FileBytes: size, VideoBytes: size,
	}), 0)
}
