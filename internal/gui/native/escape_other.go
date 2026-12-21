//go:build !darwin

package native

import "fyne.io/fyne/v2"

// WatchEscape calls pressed, on the UI thread, when Escape is pressed while no
// widget of win has the focus. A focused one keeps the key to itself.
func WatchEscape(win fyne.Window, pressed func() bool) {
	win.Canvas().SetOnTypedKey(func(e *fyne.KeyEvent) {
		if e.Name == fyne.KeyEscape {
			pressed()
		}
	})
}
