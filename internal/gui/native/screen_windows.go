package native

import (
	"syscall"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
)

// showMaximized is SW_MAXIMIZE of the Win32 ShowWindow function.
const showMaximized = 3

var showWindow = syscall.NewLazyDLL("user32.dll").NewProc("ShowWindow")

// FillScreen maximises win. Call it on the UI thread, once win shows.
func FillScreen(win fyne.Window) {
	native, ok := win.(driver.NativeWindow)
	if !ok {
		return
	}
	native.RunNative(func(context any) {
		if windows, ok := context.(driver.WindowsWindowContext); ok && windows.HWND != 0 {
			// The result only says whether the window was visible before.
			_, _, _ = showWindow.Call(windows.HWND, showMaximized)
		}
	})
}
