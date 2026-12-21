package native

/*
#cgo LDFLAGS: -framework AppKit
void startWatchingEscape(void);
*/
import "C"

import "fyne.io/fyne/v2"

// onEscape is what WatchEscape was given; C code cannot hold a Go function.
var onEscape func() bool

// WatchEscape calls pressed, on the UI thread, when Escape is pressed. If it
// returns true, nothing else gets the key. Fyne gives keys only to the focused
// widget, and its lists drop Escape, so macOS is asked. Call it once.
func WatchEscape(_ fyne.Window, pressed func() bool) {
	onEscape = pressed
	C.startWatchingEscape()
}

// escapePressed is called by macOS on the main thread, which is Fyne's UI
// thread, and has to answer at once: so it does without fyne.Do.
//
//export escapePressed
func escapePressed() C.int {
	if onEscape() {
		return 1
	}
	return 0
}
