package convert

import (
	"fmt"
	"math"

	"rawconv/internal/dng"
)

// MaxExposureOffset bounds Options.ExposureOffset, in stops either way.
const MaxExposureOffset = 5

// standardExposureOffset is for every camera not in cameraExposureOffsets:
// the clip's own exposure, which is how Apple shows it.
const standardExposureOffset = 0

// cameraExposureOffsets are the stops added to BaselineExposure so a clip
// opens in DaVinci Resolve at the right exposure, by CameraInfo.UniqueModel.
// Only cameras checked on real clips belong here.
var cameraExposureOffsets = map[string]float64{
	// Resolve recognises the GH7 by its name in the DNG, decodes it to a log
	// image and adds about 4 stops of its own; the same frame under another
	// camera name opens normally. DNGs of another converter also carry
	// log2(gain) - 4 for it (gain 8.1459 -> -0.97393).
	"Panasonic DC-GH7": -4,
	// Checked, needs none: another converter writes plain log2(gain) too.
	"Sony ILCE-7SM3": 0,
}

// cameraExposureOffset is the offset for camera, and whether the camera is
// a checked one rather than given the standard.
func cameraExposureOffset(camera CameraInfo) (stops float64, known bool) {
	if stops, known = cameraExposureOffsets[camera.UniqueModel()]; known {
		return stops, true
	}
	return standardExposureOffset, false
}

// exposureOffset is the stops added to a clip from camera: the automatic
// ones plus the user's.
func exposureOffset(camera CameraInfo, user float64) float64 {
	stops, _ := cameraExposureOffset(camera)
	return stops + user
}

// ValidateExposureOffset reports an offset Convert does not accept.
func ValidateExposureOffset(stops float64) error {
	if math.IsNaN(stops) || math.Abs(stops) > MaxExposureOffset {
		return fmt.Errorf("exposure offset %v is out of range: want -%d to %d stops", stops, MaxExposureOffset, MaxExposureOffset)
	}
	return nil
}

// exposureSummary describes for the log how the exposure of a clip from
// camera was chosen; user is the offset the user asked for.
func exposureSummary(camera CameraInfo, user float64) string {
	stops, known := cameraExposureOffset(camera)
	origin := "standard, this camera is not checked yet"
	if known {
		origin = "set for " + camera.UniqueModel()
	}
	if user != 0 {
		origin += fmt.Sprintf("; your setting adds %+.1f", user)
	}
	return fmt.Sprintf("exposure offset: %+.1f stops (%s)", stops+user, origin)
}

// clipExposure is the clip's own exposure in stops, given a DNG frame made
// from it: without what frameWriter added for the camera. An offset the user
// chose stays, as nothing in the file tells it apart.
func clipExposure(f *dng.Frame) float64 {
	if f.Software != Software {
		return f.BaselineExposure
	}
	return f.BaselineExposure - cameraExposureOffsets[f.UniqueCameraModel]
}
