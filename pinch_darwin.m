#import <AppKit/AppKit.h>

#include "_cgo_export.h"

// startWatchingPinch passes pinches in the app's windows on to Go.
void startWatchingPinch(void) {
	[NSEvent addLocalMonitorForEventsMatchingMask:NSEventMaskMagnify
	                                      handler:^NSEvent *(NSEvent *event) {
		pinchedBy(event.magnification);
		return event;
	}];
}
