package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/test"

	"rawconv/internal/convert"
	"rawconv/internal/ffmpeg"
	"rawconv/internal/mov"
	"rawconv/internal/testclip"
)

func newTestUI(t *testing.T) *ui {
	t.Helper()
	a := test.NewTempApp(t)
	u := &ui{app: a, win: a.NewWindow("")}
	u.build()
	return u
}

func TestFormatShowsItsSettings(t *testing.T) {
	u := newTestUI(t)
	if !u.dngSettings.Visible() || u.rawSettings.Visible() {
		t.Error("CinemaDNG is not the default")
	}
	u.format.SetSelected(convert.FormatProResRAW.Label())
	if u.dngSettings.Visible() || !u.rawSettings.Visible() {
		t.Error("ProRes RAW shows the wrong settings")
	}
	u.win.Resize(fyne.NewSize(windowWidth, windowHeight))
	driver := fyne.CurrentApp().Driver()
	format, target := driver.AbsolutePositionForObject(u.format), driver.AbsolutePositionForObject(u.target)
	if target.Y < format.Y+u.format.Size().Height || u.target.Size().Width != targetWidth {
		t.Errorf("the size field is at %v, not below the format at %v", target, format)
	}
	u.target.SetText("30 GB")
	opt, err := u.options("out")
	if err != nil || opt.Format != convert.FormatProResRAW || opt.Target.String() != "30GB" {
		t.Errorf("%+v, %v", opt, err)
	}
	if prefs := u.app.Preferences(); prefs.String(prefFormat) != "prores-raw" || prefs.String(prefTarget) != "30 GB" {
		t.Error("the choice is not remembered")
	}
}

func TestProResRAWEstimateAndSpace(t *testing.T) {
	u := newTestUI(t)
	u.format.SetSelected(convert.FormatProResRAW.Label())
	probe := &ffmpeg.Probe{Width: 5728, Height: 3024, Frames: 100}
	u.clips = []*clip{{path: "a.mov", probe: probe, sourceSize: 60e9}, {path: "b.mov"}}
	u.updateEstimate()
	if want := "Total ≈ 30.0 GB for 1 clip (+1 not measured yet)"; u.estimate.Text != want {
		t.Errorf("got %q, want %q", u.estimate.Text, want)
	}
	opt, err := u.options(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := u.spaceNeeded(u.clips, opt); got != 30e9 {
		t.Errorf("space needed: %d", got)
	}
}

func TestRunExplainsBadTarget(t *testing.T) {
	u := newTestUI(t)
	u.outDir.SetText(t.TempDir())
	u.clips = []*clip{{path: "clip.mov"}}
	u.format.SetSelected(convert.FormatProResRAW.Label())
	u.target.SetText("half")
	u.run()
	if u.win.Canvas().Overlays().Top() == nil || u.stop != nil {
		t.Error("the size was not questioned")
	}
}

// movieSource is a clip that also exists as a file.
type movieSource struct {
	oneFrameSource
	pkt []byte
}

func (s movieSource) Packets(context.Context, string, int) (ffmpeg.Stream, error) {
	return byteStream{strings.NewReader(string(s.pkt))}, nil
}

func (s movieSource) Frames(context.Context, string, int) (ffmpeg.Stream, error) {
	return byteStream{strings.NewReader(strings.Repeat("\x00\x04", testclip.Standard.Width*testclip.Standard.Height))}, nil
}

func TestPreviewOfProResRAW(t *testing.T) {
	u := newTestUI(t)
	pkt := testclip.Packet(testclip.Standard)
	path := filepath.Join(t.TempDir(), "clip.mov")
	if err := os.WriteFile(path, testclip.Movie([][]byte{pkt}, testclip.Layout{Tag: mov.TagProResRAW}), 0o600); err != nil {
		t.Fatal(err)
	}
	preview, err := convert.LoadPreview(context.Background(), movieSource{pkt: pkt}, path)
	if err != nil {
		t.Fatal(err)
	}
	u.format.SetSelected(convert.FormatProResRAW.Label())
	p := newPreviewWindow(u, path, func() {})
	u.preview = p
	p.win.Show()
	p.loaded(preview, nil)
	expect := func(want string) {
		t.Helper()
		p.work.Wait()
		if !strings.HasPrefix(p.result.Text, want) || p.view.view.Restored == nil {
			t.Fatalf("the preview shows %q, want %q", p.result.Text, want)
		}
	}
	expect("50%")
	p.target.SetText("70%")
	expect("70%")
	if u.target.Text != "70%" {
		t.Errorf("main window still has %q", u.target.Text)
	}
	u.target.SetText("half")
	p.work.Wait()
	if !strings.HasPrefix(p.result.Text, "cannot preview") || p.view.view.Restored != nil {
		t.Errorf("a bad size shows %q", p.result.Text)
	}
	u.format.SetSelected(convert.FormatCinemaDNG.Label())
	expect("12-bit")
	if !p.dngSettings.Visible() || p.rawSettings.Visible() {
		t.Error("the preview kept the ProRes RAW settings")
	}
}
