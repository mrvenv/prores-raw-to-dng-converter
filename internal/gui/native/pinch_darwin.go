package native

/*
#cgo LDFLAGS: -framework AppKit
void startWatchingPinch(void);
*/
import "C"

import "fyne.io/fyne/v2"

// onPinch is what WatchPinch was given; C code cannot hold a Go function.
var onPinch func(factor float64)

// WatchPinch calls zoom with every step of a pinch on the trackpad, on the UI
// thread. Fyne does not report pinches, so macOS is asked. Call it once.
func WatchPinch(zoom func(factor float64)) {
	onPinch = zoom
	C.startWatchingPinch()
}

// pinchedBy gets the change in size since the last step, 0 being none.
//
//export pinchedBy
func pinchedBy(change C.double) {
	fyne.Do(func() { onPinch(1 + float64(change)) })
}
