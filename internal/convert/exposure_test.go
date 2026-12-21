package convert

import (
	"math"
	"strings"
	"testing"

	"rawconv/internal/prr"
)

var gh7Camera = CameraInfo{Make: "Panasonic", Model: "DC-GH7"}

// gh7Header holds Panasonic GH7 header values.
var gh7Header = prr.Header{Gain: 8.1459, WBRed: 2.31934, WBBlue: 1.63281}

// gh7BaselineExposure is log2 of gh7Header's gain.
const gh7BaselineExposure = 3.02607

const tolerance = 1e-4

func TestExposureOffsets(t *testing.T) {
	const a7s3Gain, a7s3Exposure = 11.8, 3.56071
	for _, tc := range []struct {
		name   string
		camera CameraInfo
		gain   float64
		user   float64
		want   float64
	}{
		{"GH7", gh7Camera, gh7Header.Gain, 0, gh7BaselineExposure - 4},
		{"GH7 with a user offset", gh7Camera, gh7Header.Gain, 1.5, gh7BaselineExposure - 2.5},
		{"A7S III", CameraInfo{Make: "Sony", Model: "ILCE-7SM3"}, a7s3Gain, 0, a7s3Exposure},
		{"unknown camera", CameraInfo{}, a7s3Gain, 0, a7s3Exposure},
		{"unknown camera with a user offset", CameraInfo{}, a7s3Gain, -1, a7s3Exposure - 1},
	} {
		fw := frameWriter{camera: tc.camera, exposureOffset: tc.user}
		if got := fw.color(prr.Header{Gain: tc.gain}).BaselineExposure; math.Abs(got-tc.want) > tolerance {
			t.Errorf("%s: BaselineExposure %.5f, want %.5f", tc.name, got, tc.want)
		}
	}
}

func TestValidateExposureOffset(t *testing.T) {
	for _, ok := range []float64{0, -MaxExposureOffset, MaxExposureOffset} {
		if err := ValidateExposureOffset(ok); err != nil {
			t.Errorf("%v: %v", ok, err)
		}
	}
	for _, bad := range []float64{MaxExposureOffset + 0.1, -MaxExposureOffset - 0.1, math.NaN(), math.Inf(1)} {
		if ValidateExposureOffset(bad) == nil {
			t.Errorf("%v accepted", bad)
		}
	}
}

func TestExposureSummary(t *testing.T) {
	if got := exposureSummary(gh7Camera, 0); !strings.Contains(got, "-4.0 stops (set for Panasonic DC-GH7)") || strings.Contains(got, "your") {
		t.Errorf("GH7: %q", got)
	}
	if got := exposureSummary(gh7Camera, 1); !strings.Contains(got, "-3.0 stops (set for Panasonic DC-GH7; your setting adds +1.0)") {
		t.Errorf("GH7 with a user offset: %q", got)
	}
	if got := exposureSummary(CameraInfo{}, 0.5); !strings.Contains(got, "+0.5 stops (standard, this camera is not checked yet; your setting adds +0.5)") {
		t.Errorf("unknown camera: %q", got)
	}
}
