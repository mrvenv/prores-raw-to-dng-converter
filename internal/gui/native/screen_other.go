//go:build !darwin && !windows

package native

import "fyne.io/fyne/v2"

// FillScreen does nothing here: the window opens at the size Fyne
// gave it and the window manager places it.
func FillScreen(fyne.Window) {}
