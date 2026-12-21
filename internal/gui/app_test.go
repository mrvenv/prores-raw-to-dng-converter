package gui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2/test"

	"rawconv/internal/dng"
	"rawconv/internal/media"
)

func TestExposureLabelsRoundTrip(t *testing.T) {
	for _, stops := range exposureStops {
		if got := exposureByLabel(exposureText(stops)); got != stops {
			t.Errorf("%v: got %v back", stops, got)
		}
	}
}

func TestExposureStartsAutomatic(t *testing.T) {
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	if u.exposure.Disabled() || u.exposure.Selected != exposureAuto {
		t.Errorf("disabled=%v, %q", u.exposure.Disabled(), u.exposure.Selected)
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
	u.clips = []*clip{{path: "clip.mov", probe: &media.Probe{Width: 5728, Height: 3024, Frames: 1e9}}}
	u.run()
	if u.win.Canvas().Overlays().Top() == nil {
		t.Error("no question was asked")
	}
	if u.stop != nil {
		t.Error("the conversion started")
	}
}

// The estimate goes by measured frames and leaves out clips without one.
func TestEstimateUsesMeasuredFrames(t *testing.T) {
	const frameBytes = 5_000_000
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	u.compression.SetSelected(dng.Ratio8.Label())
	probe := &media.Probe{Codec: media.ProResRAWCodec, Width: 5728, Height: 3024, Frames: 100}
	u.clips = []*clip{{probe: probe, sourceSize: 2e9}}
	u.updateEstimate()
	if u.estimate.Text != estimateMeasuring {
		t.Errorf("before measuring: %q", u.estimate.Text)
	}
	u.clips = append(u.clips, &clip{probe: probe, sourceSize: 1e9, frameBytes: map[dngSetting]int64{{compression: dng.Ratio8}: frameBytes}})
	u.updateEstimate()
	if want := "1.0 GB → ≈ 500 MB\n1 clip (+1 not measured yet)"; u.estimate.Text != want {
		t.Errorf("got %q, want %q", u.estimate.Text, want)
	}
}

func TestMeasureFrame(t *testing.T) {
	const want = testFrameSide * testFrameSide * 2
	got, err := measureFrame(context.Background(), oneFrameSource{}, "clip.mov", dngSetting{compression: dng.Uncompressed})
	if err != nil || got != want {
		t.Errorf("got %d, %v, want %d", got, err, want)
	}
}
