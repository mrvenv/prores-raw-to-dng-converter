package color

// standardExposureOffset is for every camera not in cameraExposureOffsets:
// the clip's own exposure, which is how Apple shows it.
const standardExposureOffset = 0

// cameraExposureOffsets are the stops added to BaselineExposure so a clip
// opens in DaVinci Resolve at the right exposure, by the UniqueCameraModel of its DNGs.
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

// CameraExposure is the offset of the camera with the given
// UniqueCameraModel, and whether it is a checked one rather than given the
// standard.
func CameraExposure(uniqueModel string) (stops float64, known bool) {
	if stops, known = cameraExposureOffsets[uniqueModel]; known {
		return stops, true
	}
	return standardExposureOffset, false
}
