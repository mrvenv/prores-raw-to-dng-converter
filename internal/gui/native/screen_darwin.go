package native

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework AppKit
#import <AppKit/AppKit.h>

// fillScreen gives the window the frame it had last time, no larger than the
// screen, or the whole screen between the menu bar and the Dock.
static void fillScreen(uintptr_t handle, const char *name) {
	NSWindow *window = (NSWindow *)handle;
	NSString *key = [NSString stringWithUTF8String:name];
	BOOL remembered = [window setFrameUsingName:key];
	NSScreen *screen = window.screen ? window.screen : NSScreen.mainScreen;
	NSRect frame = screen.visibleFrame;
	NSRect visible = NSIntersectionRect(window.frame, frame);
	if (remembered && !NSIsEmptyRect(visible)) {
		frame = visible;
	}
	[window setFrame:frame display:YES];
	[window setFrameAutosaveName:key];
}
*/
import "C"

import (
	"unsafe"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/driver"
)

// frameName is the name macOS remembers the window's frame under.
const frameName = "main"

// FillScreen opens win as large as the screen, or as the user left it. Fyne
// knows neither the screen nor the window's place, so macOS is asked. Call it
// on the UI thread, once win shows.
func FillScreen(win fyne.Window) {
	native, ok := win.(driver.NativeWindow)
	if !ok {
		return
	}
	native.RunNative(func(context any) {
		mac, ok := context.(driver.MacWindowContext)
		if !ok || mac.NSWindow == 0 {
			return
		}
		name := C.CString(frameName)
		defer C.free(unsafe.Pointer(name))
		C.fillScreen(C.uintptr_t(mac.NSWindow), name)
	})
}
