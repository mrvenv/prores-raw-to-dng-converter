package main

import (
	"path/filepath"
	"strings"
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

func TestFileURL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "My clips #1")
	u, err := fileURL(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := u.String(); !strings.HasPrefix(got, "file:///") || !strings.HasSuffix(got, "My%20clips%20%231") {
		t.Errorf("got %s", got)
	}
}

// A list that cannot fit on the disk must not start without asking.
func TestRunAsksWhenDiskIsTooSmall(t *testing.T) {
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	u.outDir.SetText(t.TempDir())
	u.clips = []*clip{{path: "clip.mov", probe: &ffmpeg.Probe{Width: 5728, Height: 3024, Frames: 1e9}}}
	u.run()
	if u.win.Canvas().Overlays().Top() == nil {
		t.Error("no question was asked")
	}
	if u.stop != nil {
		t.Error("the conversion started")
	}
}
