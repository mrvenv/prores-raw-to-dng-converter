//go:build !darwin

package main

// watchPinch does nothing here: the systems report a pinch as scrolling with
// Ctrl held, or not at all.
func watchPinch(func(factor float64)) {}
