#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>

#include "_cgo_export.h"

// startWatchingEscape offers the Escape key to Go before the window gets it,
// and keeps it from the window if Go has used it.
void startWatchingEscape(void) {
	[NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskKeyDown
	                                      handler:^NSEvent *(NSEvent *event) {
		if (event.keyCode == kVK_Escape && escapePressed()) {
			return nil;
		}
		return event;
	}];
}
