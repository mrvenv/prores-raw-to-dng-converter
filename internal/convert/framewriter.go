package convert

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"rawconv/internal/color"
	"rawconv/internal/dng"
	"rawconv/internal/media"
	"rawconv/internal/noise"
	"rawconv/internal/prr"
	"rawconv/internal/timecode"
	"rawconv/internal/version"
)

// job is one decoded frame.
type job struct {
	idx int
	// pkt is the undecoded frame; only the preview keeps it.
	pkt []byte
	buf []byte
	hdr prr.Header
}

// frameNameFormat names frames <clip>_000000.dng, the CinemaDNG sequence
// layout Resolve expects.
const frameNameFormat = "%s_%06d.dng"

// frameWriter writes the DNG frames of one clip.
type frameWriter struct {
	outDir, base string
	probe        media.Probe
	tc           *timecode.TC
	compression  dng.Compression
	texture      float64 // Options.Texture as a factor
	// noise is measured once, from the first frame, for Options.Noise, and
	// noiseStrength is that as a factor.
	noise         noise.Model
	noiseStrength float64
	camera        CameraInfo
	// start is how many frames of the clip lie before the first one written.
	start int
	// exposureOffset is Options.ExposureOffset.
	exposureOffset float64
	// curveLevels and quantScale are set once, from the first frame, for
	// the curve and DCT ratio modes.
	curveLevels int
	quantScale  float64
	// ratio is what the ratio modes reach on the first frame.
	ratio float64
	// auto is measured once, from the first frame, when its header lacks
	// white balance or exposure.
	auto color.Auto
}

// measureColor measures auto colour from the first frame when its header
// needs it, and returns the colour the clip starts with.
func (w *frameWriter) measureColor(first job) color.Info {
	if color.NeedsAuto(first.hdr) {
		w.auto = color.Measure(first.buf, first.hdr)
	}
	return w.color(first.hdr)
}

// measureNoise measures the sensor's noise in the first frame. A frame from
// ProRes RAW shows less than the sensor had, but the curve goes mostly by how
// the noise changes with the light.
func (w *frameWriter) measureNoise(first job) {
	w.noise = noise.Measure(noise.Picture{
		Data: first.buf, Width: first.hdr.Width, Height: first.hdr.Height,
		BlackLevel: first.hdr.BlackLevel(), WhiteLevel: first.hdr.WhiteLevel(),
	})
}

// limited reports whether calibrate could not reach the mode's ratio.
func (w *frameWriter) limited() bool { return w.ratio < w.compression.TargetRatio() }

// frameBytes is about how many bytes first takes once compressed.
func (w *frameWriter) frameBytes(first job) (int64, error) {
	if w.ratio > 0 {
		return dng.BytesAtRatio(first.hdr.Width, first.hdr.Height, w.ratio), nil
	}
	return dng.ImageSize(w.frame(first))
}

// color is the DNG colour of a frame with header h, with the exposure
// offset of this camera or of the user.
func (w frameWriter) color(h prr.Header) color.Info {
	ci := color.FromHeader(h, w.auto)
	ci.BaselineExposure += exposureOffset(w.camera, w.exposureOffset)
	return ci
}

// logColor reports the first frame's header and the colour derived from
// it, warning when white balance or exposure had to be measured or left
// at a neutral default.
func logColor(opt Options, hdr prr.Header, ci color.Info, auto color.Auto) {
	opt.logf("header: vendor=%q %dx%d range=%d WB(R=%.4f B=%.4f) CCT=%dK gain=%.3f postWB=%v fallback=%v",
		hdr.Vendor, hdr.Width, hdr.Height, hdr.SenselValueRange, hdr.WBRed, hdr.WBBlue,
		hdr.WBCCT, hdr.Gain, ci.PostWB, ci.Fallback)
	switch {
	case ci.AutoWB:
		opt.logf("warning: the clip has no white balance; using auto white balance (R=%.3f B=%.3f)", auto.WBRed, auto.WBBlue)
	case !color.IsFactor(hdr.WBRed) || !color.IsFactor(hdr.WBBlue):
		opt.logf("warning: the clip has no white balance and none could be measured; set it in Resolve")
	}
	switch {
	case ci.AutoExposure:
		opt.logf("warning: the clip has no exposure gain; using auto exposure (%+.2f stops)", ci.BaselineExposure)
	case !color.IsFactor(hdr.Gain):
		opt.logf("warning: the clip has no exposure gain and none could be measured; set Exposure in Resolve")
	}
}

// recordedOnPrefix starts the ImageDescription naming an external recorder.
const recordedOnPrefix = "Recorded on "

// calibrate picks the setting of a ratio compression from the first
// frame, so the whole clip is stored with one setting (no quality flicker).
// It returns log lines describing the choice.
func (w *frameWriter) calibrate(first job) ([]string, error) {
	c := w.compression
	if c.IsDCT() {
		scale, ratio, err := dng.CalibrateQuant(w.frame(first))
		if err != nil {
			return nil, err
		}
		w.quantScale, w.ratio = scale, ratio
		report := []string{fmt.Sprintf("%v: quantisation x%.2f, estimated %.2f:1", c, scale, ratio)}
		if w.limited() {
			report = append(report, fmt.Sprintf("warning: %v is not reachable on this clip; using the coarsest table, about %.1f:1", c, ratio))
		}
		return report, nil
	}
	levels, ratio, err := dng.CalibrateLevels(w.frame(first))
	if err != nil {
		return nil, err
	}
	w.curveLevels, w.ratio = levels, ratio
	report := []string{fmt.Sprintf("%v: %d-level curve (%.1f bits), estimated %.2f:1", c, levels, math.Log2(float64(levels)), ratio)}
	if w.limited() {
		report = append(report, fmt.Sprintf("warning: %v would posterise this clip; stopping at its noise floor, about %.1f:1", c, ratio))
	}
	return report, nil
}

func (w frameWriter) write(j job) error {
	f := w.frame(j)
	path := filepath.Join(w.outDir, fmt.Sprintf(frameNameFormat, w.base, j.idx))
	fh, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("create frame: %w", err)
	}
	if err := dng.Write(fh, f); err != nil {
		_ = fh.Close() // the write error is the one worth reporting
		return fmt.Errorf("%s: %w", path, err)
	}
	return fh.Close()
}

// frame describes job j as a DNG frame.
func (w frameWriter) frame(j job) *dng.Frame {
	h, probe, cam := j.hdr, w.probe, w.camera
	ci := w.color(h)
	ucm := cam.UniqueModel()
	if ucm == "" {
		ucm = "ProRes RAW " + strings.TrimSpace(h.Vendor)
	}
	var description string
	if cam.Recorder != "" {
		description = recordedOnPrefix + cam.Recorder
	}
	var shot time.Time
	if !cam.Created.IsZero() && probe.FPS() > 0 {
		shot = cam.Created.Add(time.Duration(float64(w.start+j.idx) / probe.FPS() * float64(time.Second)))
	}
	f := &dng.Frame{
		Width: h.Width, Height: h.Height, Data: j.buf, Compression: w.compression, CurveLevels: w.curveLevels, QuantScale: w.quantScale,
		Noise: w.noise, NoiseStrength: w.noiseStrength, Texture: w.texture,
		Make: cam.Make, Model: cam.Model, UniqueCameraModel: ucm, Software: version.Software,
		Description: description, DateTime: shot,
		Exif:       dng.Exif{ISO: cam.ISO, FNumber: cam.FNumber, ExposureTime: cam.ExposureTime},
		BlackLevel: h.BlackLevel(), WhiteLevel: h.WhiteLevel(),
		ColorMatrix1: ci.ColorMatrix1, AsShotNeutral: ci.AsShotNeutral, BaselineExposure: ci.BaselineExposure,
		CropX: h.CropLeft, CropY: h.CropTop,
		CropW: h.Width - h.CropLeft - h.CropRight, CropH: h.Height - h.CropTop - h.CropBottom,
		FrameRateN: probe.FrameRateN, FrameRateD: probe.FrameRateD,
	}
	if w.tc != nil {
		b := w.tc.BCD(w.start + j.idx)
		f.TimeCode = &b
	}
	return f
}
