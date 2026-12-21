package convert

import (
	"math"
	"testing"

	"rawconv/internal/dng"
	"rawconv/internal/prr"
)

// A header turned into DNG tags and back describes the same picture, also
// for a camera whose DNGs carry an exposure offset.
func TestHeaderFromDNG(t *testing.T) {
	want := prr.Header{
		Width: 5728, Height: 3024, CropLeft: 8, CropRight: 16, CropTop: 4, CropBottom: 2, SenselValueRange: 63487,
		WBRed: 2.31934, WBBlue: 1.63281, Gain: 8.1459,
		ColorMatrix: [9]float64{0.6601, 0.1731, 0.1172, 0.2610, 0.8169, -0.0779, -0.0417, -0.1348, 1.2656},
	}
	camera := CameraInfo{Make: "Panasonic", Model: "DC-GH7"}
	color := ColorFromHeader(want, AutoColor{})
	f := &dng.Frame{
		Width: want.Width, Height: want.Height, CropX: 8, CropY: 4, CropW: 5728 - 24, CropH: 3024 - 6,
		BlackLevel: want.BlackLevel(), WhiteLevel: want.WhiteLevel(), Software: Software, UniqueCameraModel: camera.UniqueModel(),
		ColorMatrix1: color.ColorMatrix1, AsShotNeutral: color.AsShotNeutral,
		BaselineExposure: color.BaselineExposure + exposureOffset(camera, 0),
	}
	got, err := HeaderFromDNG(f)
	if err != nil {
		t.Fatal(err)
	}
	const tolerance = 1e-3 // the camera's white has a Y of 1 only about so exactly
	near := func(name string, got, want float64) {
		if math.Abs(got-want) > tolerance {
			t.Errorf("%s is %v, want %v", name, got, want)
		}
	}
	for i := range want.ColorMatrix {
		near("matrix", got.ColorMatrix[i], want.ColorMatrix[i])
	}
	near("red", got.WBRed, want.WBRed)
	near("blue", got.WBBlue, want.WBBlue)
	near("gain", got.Gain, want.Gain)
	want.ColorMatrix, want.WBRed, want.WBBlue, want.Gain = got.ColorMatrix, got.WBRed, got.WBBlue, got.Gain
	if got != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
	f.AsShotNeutral[0] = 0
	if _, err := HeaderFromDNG(f); err == nil {
		t.Error("no error without white balance")
	}
}
