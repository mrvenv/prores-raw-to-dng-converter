package gui

import (
	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"fyne.io/fyne/v2/storage"
)

// pickerPart is how much of the window the file dialog covers.
const pickerPart = 0.92

// addFiles lets the user pick a clip.
func (u *ui) addFiles() {
	d := dialog.NewFileOpen(func(r fyne.URIReadCloser, err error) {
		if err != nil || r == nil {
			return
		}
		// Only the path is needed; the file was opened read-only, so a
		// close error loses nothing.
		_ = r.Close()
		u.addPath(r.URI().Path())
		u.clipsAdded()
	}, u.win)
	d.SetFilter(storage.NewExtensionFileFilter(clipFilterExtensions()))
	u.showPicker(d)
}

// addFolder lets the user pick a folder of clips.
func (u *ui) addFolder() {
	u.showPicker(dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err == nil && l != nil {
			u.addPath(l.Path())
			u.clipsAdded()
		}
	}, u.win))
}

// chooseOutDir lets the user pick the output folder.
func (u *ui) chooseOutDir() {
	d := dialog.NewFolderOpen(func(l fyne.ListableURI, err error) {
		if err == nil && l != nil {
			u.outDir.SetText(l.Path())
		}
	}, u.win)
	if l, err := storage.ListerForURI(storage.NewFileURI(u.outDir.Text)); err == nil {
		d.SetLocation(l)
	}
	u.showPicker(d)
}

// showPicker shows a file dialog that is as large as the window allows. Fyne
// draws it inside the window, small and with no edge to drag, so it follows
// the window's size instead (fitPicker).
func (u *ui) showPicker(d *dialog.FileDialog) {
	u.picker = d
	d.SetOnClosed(func() { u.picker, u.pickerOverlay = nil, nil })
	d.Show()
	u.pickerOverlay = u.win.Canvas().Overlays().Top()
	u.fitPicker()
}

// escapePicker cancels the open file dialog and reports whether it did. What
// lies on top of the dialog, such as its menu, is left to close first.
func (u *ui) escapePicker() bool {
	if u.picker == nil || u.win.Canvas().Overlays().Top() != u.pickerOverlay {
		return false
	}
	u.picker.Dismiss()
	return true
}

// fitPicker sizes the open file dialog, if any, for the window.
func (u *ui) fitPicker() {
	if u.picker == nil {
		return
	}
	size := u.win.Canvas().Size()
	u.picker.Resize(fyne.NewSize(size.Width*pickerPart, size.Height*pickerPart))
	for _, overlay := range u.win.Canvas().Overlays().List() {
		overlay.Refresh() // Fyne centres a dialog only then
	}
}
