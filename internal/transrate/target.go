package transrate

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Target is how large a transcoded clip should become. The zero Target is
// not set.
type Target struct {
	kind  targetKind
	ratio float64 // of the source file, for targetRatio
	bytes int64   // of the whole file, for targetSize
}

type targetKind int

const (
	targetNone targetKind = iota
	targetRatio
	targetSize
	targetStandard
	targetLossless
)

// standardBitsPerSensel is the bitrate of ordinary ProRes RAW, as opposed
// to HQ. It was measured on a Panasonic GH7 clip: 5728x3024, 29.97 fps,
// 1616 Mbit/s. The Sony/Atomos HQ sample has 5.2.
const standardBitsPerSensel = 3.1

const bitsPerByte = 8

// StandardName names the standard target on the command line and in names of
// output files.
const StandardName = "standard"

// LosslessName names the target that keeps every frame as it is.
const LosslessName = "lossless"

// Ratio aims at a part of the source file's size, over 0 and up to 1.
func Ratio(ratio float64) (Target, error) {
	if !(ratio > 0 && ratio <= 1) { // also refuses NaN
		return Target{}, fmt.Errorf("target ratio %v is not over 0 and up to 1", ratio)
	}
	return Target{kind: targetRatio, ratio: ratio}, nil
}

// FileSize aims at a file of about bytes bytes.
func FileSize(bytes int64) (Target, error) {
	if bytes <= 0 {
		return Target{}, errors.New("target size must be over 0")
	}
	return Target{kind: targetSize, bytes: bytes}, nil
}

// Standard aims at the usual bitrate of ProRes RAW that is not HQ.
func Standard() Target { return Target{kind: targetStandard} }

// Lossless copies the frames instead of quantising them again.
func Lossless() Target { return Target{kind: targetLossless} }

// IsLossless reports whether t is Lossless.
func (t Target) IsLossless() bool { return t.kind == targetLossless }

// IsSet reports whether t aims at anything.
func (t Target) IsSet() bool { return t.kind != targetNone }

// IsStandard reports whether t is Standard.
func (t Target) IsStandard() bool { return t.kind == targetStandard }

// Kind names what sort of target t is, without its numbers.
func (t Target) Kind() string {
	switch t.kind {
	case targetRatio:
		return "ratio"
	case targetSize:
		return "size"
	case targetStandard:
		return StandardName
	case targetLossless:
		return LosslessName
	default:
		return ""
	}
}

const (
	percent       = 100
	percentSuffix = "%"
)

// sizeUnits are decimal, as Finder and drive makers count, largest first.
var sizeUnits = []struct {
	letter string
	bytes  int64
}{{"T", 1e12}, {"G", 1e9}, {"M", 1e6}, {"K", 1e3}}

// String is t as ParseTarget reads it: "50%", "30GB", "standard".
func (t Target) String() string {
	switch t.kind {
	case targetRatio:
		// Rounding hides that 0.07*100 is not exactly 7.
		const precision = 1e6
		return strconv.FormatFloat(math.Round(t.ratio*percent*precision)/precision, 'f', -1, 64) + percentSuffix
	case targetSize:
		for _, u := range sizeUnits {
			if t.bytes >= u.bytes && t.bytes%(u.bytes/1e3) == 0 {
				return strconv.FormatFloat(float64(t.bytes)/float64(u.bytes), 'f', -1, 64) + u.letter + "B"
			}
		}
		return strconv.FormatInt(t.bytes, 10) + "B"
	default:
		return t.Kind()
	}
}

// ParseTarget reads "50%", a size as ParseSize does, "standard" or "lossless".
func ParseTarget(s string) (Target, error) {
	s = strings.TrimSpace(s)
	if strings.EqualFold(s, StandardName) {
		return Standard(), nil
	}
	if strings.EqualFold(s, LosslessName) {
		return Lossless(), nil
	}
	if number, ok := strings.CutSuffix(s, percentSuffix); ok {
		v, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
		if err != nil {
			return Target{}, fmt.Errorf("%q is not a percentage", s)
		}
		return Ratio(v / percent)
	}
	return ParseSize(s)
}

// ParseSize reads a file size such as "30G", "30 GB" or "800M" in decimal
// units. The unit is required: a bare number is more likely a mistake than
// bytes.
func ParseSize(s string) (Target, error) {
	number := strings.ToUpper(strings.TrimSpace(s))
	number = strings.TrimSuffix(number, "B")
	unit := int64(0)
	for _, u := range sizeUnits {
		if rest, ok := strings.CutSuffix(number, u.letter); ok {
			number, unit = rest, u.bytes
			break
		}
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(number), 64)
	if err != nil || unit == 0 || math.IsNaN(v) || v*float64(unit) >= math.MaxInt64 {
		return Target{}, fmt.Errorf("%q is not a size such as 30G", s)
	}
	return FileSize(int64(math.Round(v * float64(unit))))
}

// Clip is what a target is worked out from.
type Clip struct {
	Width, Height, Frames int
	// FileBytes is the source file's size, VideoBytes the part of it that
	// is video.
	FileBytes, VideoBytes int64
}

// VideoBudget is how many bytes of video reach t for clip c: what the file
// may take, less the audio and metadata that are copied. It is never more
// than the source has; 0 or less cannot be reached.
func (t Target) VideoBudget(c Clip) int64 {
	other := c.FileBytes - c.VideoBytes
	budget := c.VideoBytes
	switch t.kind {
	case targetRatio:
		budget = int64(t.ratio*float64(c.FileBytes)) - other
	case targetSize:
		budget = t.bytes - other
	case targetStandard:
		sensels := float64(c.Width) * float64(c.Height) * float64(c.Frames)
		budget = int64(sensels * standardBitsPerSensel / bitsPerByte)
	}
	return min(budget, c.VideoBytes)
}

// Budget shares out a clip's bytes among its frames, in order. Each gets a
// part in proportion to its size in the source; what a frame leaves over or
// overdraws is spread over the rest.
type Budget struct{ budget, source int64 }

// NewBudget shares budget bytes among frames that take source bytes.
func NewBudget(budget, source int64) *Budget { return &Budget{budget, source} }

// Share is what the next frame, of size bytes in the source, may take.
func (b *Budget) Share(size int) int {
	if b.source <= 0 {
		return 0
	}
	return int(float64(max(b.budget, 0)) * float64(size) / float64(b.source))
}

// Spend records that a frame of size bytes in the source took spent bytes.
func (b *Budget) Spend(size, spent int) {
	b.source -= int64(size)
	b.budget -= int64(spent)
}
