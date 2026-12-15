package main

import (
	"testing"

	"fyne.io/fyne/v2/test"

	"rawconv/internal/ffmpeg"
)

func TestExposureLabelsRoundTrip(t *testing.T) {
	for _, stops := range exposureStops {
		if got := exposureByLabel(exposureText(stops)); got != stops {
			t.Errorf("%v: got %v back", stops, got)
		}
	}
}

// The exposure menu is for cameras the app does not recognise.
func TestExposureMenuFollowsClips(t *testing.T) {
	probeOf := func(maker, model string) *ffmpeg.Probe {
		return &ffmpeg.Probe{FormatTags: map[string]string{
			"com.apple.quicktime.make": maker, "com.apple.quicktime.model": model,
		}}
	}
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	if !u.exposure.Disabled() {
		t.Error("enabled with an empty list")
	}
	u.clips = []*clip{{probe: probeOf("Panasonic", "DC-GH7")}}
	u.updateExposure()
	if !u.exposure.Disabled() {
		t.Error("enabled for a recognised camera")
	}
	u.clips = append(u.clips, &clip{probe: probeOf("Nikon", "Z 9")})
	u.updateExposure()
	if u.exposure.Disabled() {
		t.Error("disabled with an unrecognised camera in the list")
	}
	u.exposure.SetSelected(exposureText(2))
	u.clips = u.clips[:1]
	u.updateExposure()
	if !u.exposure.Disabled() || u.exposure.Selected != exposureAuto {
		t.Errorf("after the unrecognised clip left: disabled=%v, %q", u.exposure.Disabled(), u.exposure.Selected)
	}
}
