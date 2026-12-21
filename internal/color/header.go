package color

import (
	"fmt"
	"math"

	"rawconv/internal/dng"
	"rawconv/internal/prr"
	"rawconv/internal/version"
)

// ToHeader is the ProRes RAW frame header that describes f, the
// inverse of FromHeader. The header names no vendor.
func ToHeader(f *dng.Frame) (prr.Header, error) {
	neutral := f.AsShotNeutral
	if !IsFactor(neutral[0]) || !IsFactor(neutral[1]) || !IsFactor(neutral[2]) {
		return prr.Header{}, fmt.Errorf("the DNG has no usable white balance: %v", neutral)
	}
	h := prr.Header{
		Width: f.Width, Height: f.Height, SenselValueRange: f.WhiteLevel - f.BlackLevel,
		CropLeft: f.CropX, CropTop: f.CropY, CropRight: f.Width - f.CropX - f.CropW, CropBottom: f.Height - f.CropY - f.CropH,
		WBRed: neutral[1] / neutral[0], WBBlue: neutral[1] / neutral[2], Gain: math.Exp2(clipExposure(f)),
	}
	if f.BlackLevel != h.BlackLevel() {
		return prr.Header{}, fmt.Errorf("a black level of %d is not supported", f.BlackLevel)
	}
	// ProRes RAW's matrix takes white-balanced colours, DNG's gives raw ones.
	balanced := Matrix(f.ColorMatrix1)
	for i := range 3 {
		balanced[i] *= h.WBRed
		balanced[6+i] *= h.WBBlue
	}
	toXYZ, ok := balanced.Inverse()
	if !ok {
		return prr.Header{}, fmt.Errorf("the DNG's colour matrix cannot be inverted: %v", f.ColorMatrix1)
	}
	white := toXYZ.MulVec([3]float64{1, 1, 1})
	for i := range toXYZ {
		h.ColorMatrix[i] = toXYZ[i] / white[1] // white has a Y of 1
	}
	return h, nil
}

// clipExposure is the clip's own exposure in stops, given a DNG frame made
// from it: without what the conversion added for the camera. An offset the user
// chose stays, as nothing in the file tells it apart.
func clipExposure(f *dng.Frame) float64 {
	if f.Software != version.Software {
		return f.BaselineExposure
	}
	return f.BaselineExposure - cameraExposureOffsets[f.UniqueCameraModel]
}
