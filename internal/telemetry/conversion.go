package telemetry

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"runtime"
	"time"

	"rawconv/internal/convert"
	"rawconv/internal/disk"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/version"
)

// Conversion is everything sent about one conversion. docs/PRIVACY.md lists
// these fields for users: change both together. Nothing that identifies the
// user or the footage belongs here: no file names, paths, dates, serial
// numbers or error texts, which contain paths.
type Conversion struct {
	Version        string  `json:"version"`
	System         string  `json:"system"` // e.g. "darwin/arm64"
	Camera         string  `json:"camera"`
	Recorder       string  `json:"recorder"`
	Resolution     string  `json:"resolution"` // e.g. "5728x3024"
	FPS            float64 `json:"fps"`
	Length         string  `json:"length"` // a range, see lengthRanges
	Compression    string  `json:"compression"`
	ExposureOffset float64 `json:"exposure_offset"` // the user's own, in stops
	Outcome        string  `json:"outcome"`
	Speed          float64 `json:"speed"` // frames per second, 0 if it failed
}

// Values of Conversion.Outcome.
const (
	outcomeDone         = "done"
	outcomeNotProResRAW = "error: not ProRes RAW"
	outcomeDecode       = "error: decoding"
	outcomeDiskFull     = "error: disk full"
	outcomePermission   = "error: no permission"
	outcomeOther        = "error: other"
)

const unknown = "unknown"

// lengthRanges are the clip lengths told apart, shortest first; the exact
// length could point to a particular clip.
var lengthRanges = []struct {
	below time.Duration
	name  string
}{
	{10 * time.Second, "under 10 s"},
	{time.Minute, "10-60 s"},
	{5 * time.Minute, "1-5 min"},
	{15 * time.Minute, "5-15 min"},
}

const longestRange = "over 15 min"

// Precision of the numbers sent: 23.976 fps, 4.2 frames per second.
const (
	fpsPrecision   = 1000
	speedPrecision = 10
)

// NewConversion describes a conversion with opt that took elapsed and ended
// with res and err.
func NewConversion(res convert.Result, err error, opt convert.Options, elapsed time.Duration) Conversion {
	c := Conversion{
		Version: version.Version, System: runtime.GOOS + "/" + runtime.GOARCH,
		Camera: orUnknown(res.Camera.PublicModel()), Recorder: orUnknown(res.Camera.Recorder),
		Resolution: unknown, FPS: round(res.Probe.FPS(), fpsPrecision), Length: lengthRange(res.Probe),
		Compression: compression(opt), ExposureOffset: opt.ExposureOffset,
		Outcome: outcome(err),
	}
	if res.Probe.Width > 0 {
		c.Resolution = fmt.Sprintf("%dx%d", res.Probe.Width, res.Probe.Height)
	}
	if err == nil && elapsed > 0 {
		c.Speed = round(float64(res.Frames)/elapsed.Seconds(), speedPrecision)
	}
	return c
}

// compression is the DNG compression, or "prores-raw" with the kind of
// target; its number could point to a particular clip.
func compression(opt convert.Options) string {
	if opt.Format == convert.FormatProResRAW {
		return opt.Format.String() + " " + opt.Target.Kind()
	}
	return opt.Compression.String()
}

func outcome(err error) string {
	switch {
	case err == nil:
		return outcomeDone
	case errors.Is(err, convert.ErrNotProResRAW):
		return outcomeNotProResRAW
	case disk.IsFull(err):
		return outcomeDiskFull
	case errors.Is(err, fs.ErrPermission):
		return outcomePermission
	case errors.Is(err, convert.ErrDecode):
		return outcomeDecode
	default:
		return outcomeOther
	}
}

func lengthRange(p ffmpeg.Probe) string {
	if p.Frames == 0 || p.FPS() == 0 {
		return unknown
	}
	length := time.Duration(float64(p.Frames) / p.FPS() * float64(time.Second))
	for _, r := range lengthRanges {
		if length < r.below {
			return r.name
		}
	}
	return longestRange
}

func orUnknown(s string) string {
	if s == "" {
		return unknown
	}
	return s
}

// round keeps 1/precision of v.
func round(v, precision float64) float64 { return math.Round(v*precision) / precision }
