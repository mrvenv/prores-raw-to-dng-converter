package convert

import (
	"fmt"

	"rawconv/internal/media"
)

// EstimateSize is about how many bytes of DNG frames converting a clip
// probed as p writes at frameBytes a frame, which Preview.FrameBytes measures
// and dng.Compression.EstimatedFrameBytes guesses, for the whole picture; o says
// which part of the clip is converted. The
// WAV and metadata.json are small next to them and left out. A clip whose
// frame count is unknown estimates to 0.
func EstimateSize(p media.Probe, frameBytes int64, o Options) int64 {
	r, ok := o.Range.Of(p.Frames)
	if !ok {
		return 0
	}
	return int64(float64(r.Frames(p.Frames)) * float64(frameBytes) * o.Crop.part(p.Width, p.Height))
}

// Decimal size units, as Finder and Explorer's drive sizes count them.
const (
	kilo = 1000
	mega = kilo * kilo
	giga = kilo * mega
	tera = kilo * giga
)

// FormatSize writes a byte count for people: "820 MB", "12.4 GB".
func FormatSize(bytes int64) string {
	switch {
	case bytes >= tera:
		return fmt.Sprintf("%.2f TB", float64(bytes)/tera)
	case bytes >= giga:
		return fmt.Sprintf("%.1f GB", float64(bytes)/giga)
	default:
		return fmt.Sprintf("%.0f MB", float64(bytes)/mega)
	}
}
