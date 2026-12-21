//go:build !darwin

package native

// WatchPinch does nothing here: the systems report a pinch as scrolling with
// Ctrl held, or not at all.
func WatchPinch(func(factor float64)) {}
