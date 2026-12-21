package gui

import (
	"math"
	"os"
	"path/filepath"
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/test"
	"fyne.io/fyne/v2/widget"

	"rawconv/internal/convert"
	"rawconv/internal/dng"
)

// near reports whether two lengths differ by no more than tolerance.
func near(got, want, tolerance float32) bool {
	return math.Abs(float64(got-want)) <= float64(tolerance)
}

// addTestClips queues empty files with the given names.
func addTestClips(t *testing.T, u *ui, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	u.addPath(dir)
	u.clipsAdded()
}

func TestSelectAndRemoveClips(t *testing.T) {
	u := newTestUI(t)
	expect := func(name string) {
		t.Helper()
		if u.preview.name.Text != name || !u.preview.content.Visible() || u.hint.Visible() {
			t.Errorf("the preview shows %q, want %q", u.preview.name.Text, name)
		}
	}
	addTestClips(t, u, "a.mov", "b.mov", "c.mov", "notes.txt")
	expect("a.mov")
	u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDown})
	expect("b.mov")
	u.list.TypedKey(&fyne.KeyEvent{Name: fyne.KeyDelete})
	expect("c.mov")
	u.busy = true
	u.removeSelected()
	u.busy = false
	if len(u.clips) != 2 {
		t.Errorf("%d clips left: removed one during a conversion, or not the selected one", len(u.clips))
	}
	u.removeSelected()
	expect("a.mov")
	u.removeSelected()
	if u.selected != nil || u.preview.content.Visible() || !u.hint.Visible() {
		t.Error("the empty list does not invite to add clips")
	}
}

// A folder of frames is one clip, whether it, a folder around it or one of
// its frames is dropped, and it can only become ProRes RAW.
func TestAddDNGFolder(t *testing.T) {
	card := t.TempDir()
	dir := filepath.Join(card, "A001")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	frame := filepath.Join(dir, "A001_0.dng")
	if err := os.WriteFile(frame, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dropped := range []string{card, dir, frame} {
		u := newTestUI(t)
		u.addPath(dropped)
		u.clipsAdded()
		if len(u.clips) != 1 || u.clips[0].path != dir {
			t.Errorf("%s: %d clips", dropped, len(u.clips))
		}
		if u.selectedFormat() != convert.FormatProResRAW {
			t.Errorf("%s: the format is still CinemaDNG", dropped)
		}
	}
}

// Only the preview grows with the window, and the sizes are remembered.
func TestPanesKeepTheirSize(t *testing.T) {
	u := newTestUI(t)
	const tolerance = 8 // the thickness of Fyne's divider
	for _, size := range []fyne.Size{{Width: 1200, Height: 800}, {Width: 2500, Height: 1400}, {Width: 1300, Height: 900}} {
		u.win.Resize(size)
		list, log := u.listSplit.split.Leading.Size().Width, u.logSplit.split.Trailing.Size().Height
		if !near(list, listWidth, tolerance) || !near(log, logHeight, tolerance) {
			t.Errorf("at %v the list is %v wide and the log %v high", size, list, log)
		}
	}
	u.listSplit.split.SetOffset(0.5)
	dragged := float32(u.listSplit.size())
	u.win.Resize(fyne.NewSize(1700, 900))
	if !near(float32(u.listSplit.size()), dragged, tolerance) {
		t.Errorf("the list is %v wide, want %v as dragged", u.listSplit.size(), dragged)
	}
	u.saveLayout()
	if got := float32(u.app.Preferences().Float(prefListWidth)); !near(got, dragged, tolerance) {
		t.Errorf("remembered %v, want %v", got, dragged)
	}
}

func TestPickerFollowsWindow(t *testing.T) {
	// On arm64 Go fuses a multiplication and a subtraction into one rounding,
	// so the same sum done here and in Fyne may differ in the last bit.
	const tolerance = 0.01
	u := newTestUI(t)
	d := dialog.NewFolderOpen(func(fyne.ListableURI, error) {}, u.win)
	u.win.Resize(fyne.NewSize(1200, 800))
	u.showPicker(d)
	for _, size := range []fyne.Size{{Width: 1200, Height: 800}, {Width: 2000, Height: 1200}, {Width: 1300, Height: 700}} {
		u.win.Resize(size)
		popUp := test.WidgetRenderer(u.win.Canvas().Overlays().Top().(fyne.Widget)).Objects()[1]
		covered := fyne.NewSize(size.Width*pickerPart, size.Height*pickerPart)
		corner := fyne.NewPos((size.Width-covered.Width)/2, (size.Height-covered.Height)/2)
		got, at := popUp.Size(), popUp.Position()
		if !near(got.Width, covered.Width, tolerance) || !near(got.Height, covered.Height, tolerance) ||
			!near(at.X, corner.X, tolerance) || !near(at.Y, corner.Y, tolerance) {
			t.Errorf("in a window of %v the dialog is %v at %v, want %v at %v", size, got, at, covered, corner)
		}
	}
	d.Hide()
	if u.picker != nil {
		t.Error("the closed dialog is still kept")
	}
}

func TestEscapeClosesPicker(t *testing.T) {
	u := newTestUI(t)
	if u.escapePicker() {
		t.Error("Escape was used without a dialog")
	}
	cancelled := false
	u.showPicker(dialog.NewFolderOpen(func(l fyne.ListableURI, err error) { cancelled = l == nil && err == nil }, u.win))
	overlays := u.win.Canvas().Overlays()
	menu := widget.NewLabel("on top")
	overlays.Add(menu)
	if u.escapePicker() || u.picker == nil {
		t.Error("the dialog closed under what is on top of it")
	}
	overlays.Remove(menu)
	if !u.escapePicker() || !cancelled || u.picker != nil || overlays.Top() != nil {
		t.Errorf("the dialog is still open (cancelled %v)", cancelled)
	}
}

func TestSettingsStayInPlace(t *testing.T) {
	u := newTestUI(t)
	u.win.Resize(fyne.NewSize(windowWidth, windowHeight))
	place := func() [2]fyne.Position {
		driver := fyne.CurrentApp().Driver()
		return [2]fyne.Position{driver.AbsolutePositionForObject(u.format), driver.AbsolutePositionForObject(u.outDir)}
	}
	before, width := place(), u.settings.Size().Width
	u.format.SetSelected(convert.FormatProResRAW.Label())
	u.showEstimate("60.0 GB → ≈ 30.0 GB\n1 clip (+1 not measured yet)")
	if after := place(); after != before || u.settings.Size().Width != width || width != settingsWidth {
		t.Errorf("the settings moved from %v to %v, width %v to %v", before, after, width, u.settings.Size().Width)
	}
}

func TestTuningChecks(t *testing.T) {
	u := newTestUI(t)
	u.format.SetSelected(convert.FormatProResRAW.Label())
	u.clips = []*clip{{path: "a.mov"}}
	u.refreshList()
	if !u.noiseAware.check.Disabled() || u.keepTexture.check.Disabled() {
		t.Error("a movie: want only the texture option")
	}
	u.clips = append(u.clips, &clip{path: "frames"})
	u.refreshList()
	if u.noiseAware.check.Disabled() {
		t.Error("the noise option is off for a CinemaDNG clip")
	}
	u.keepTexture.check.SetChecked(true)
	u.noiseAware.check.SetChecked(true)
	if opt, err := u.options(""); err != nil || opt.Texture == 0 || opt.Noise == 0 {
		t.Errorf("%+v, %v", opt, err)
	}
	if !u.app.Preferences().Bool(prefKeepTexture) || !u.app.Preferences().Bool(prefNoiseAware) {
		t.Error("the choice is not remembered")
	}
	u.format.SetSelected(convert.FormatCinemaDNG.Label())
	for c, want := range map[dng.Compression][2]bool{
		dng.LosslessJPEG: {false, false}, dng.LosslessJPEG12: {false, true}, dng.Ratio5: {false, true}, dng.ResolveRatio8: {true, true},
	} {
		u.compression.SetSelected(c.Label())
		opt, err := u.options("")
		if err != nil || opt.Validate() != nil || (opt.Texture > 0) != want[0] || (opt.Noise > 0) != want[1] {
			t.Errorf("CinemaDNG %v: texture %v, noise %v, want %v (%v)", c, opt.Texture, opt.Noise, want, err)
		}
	}
}
