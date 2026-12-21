//go:build !darwin && !windows

package main

import "fyne.io/fyne/v2"

// fillScreen does nothing here: the window opens at windowWidth by
// windowHeight and the window manager places it.
func fillScreen(fyne.Window) {}
