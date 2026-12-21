package convert

import (
	"fmt"
	"math"

	"rawconv/internal/color"
)

// MaxExposureOffset bounds Options.ExposureOffset, in stops either way.
const MaxExposureOffset = 5

// exposureOffset is the stops added to a clip from camera: the automatic
// ones plus the user's.
func exposureOffset(camera CameraInfo, user float64) float64 {
	stops, _ := color.CameraExposure(camera.UniqueModel())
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
	stops, known := color.CameraExposure(camera.UniqueModel())
	origin := "standard, this camera is not checked yet"
	if known {
		origin = "set for " + camera.UniqueModel()
	}
	if user != 0 {
		origin += fmt.Sprintf("; your setting adds %+.1f", user)
	}
	return fmt.Sprintf("exposure offset: %+.1f stops (%s)", stops+user, origin)
}
