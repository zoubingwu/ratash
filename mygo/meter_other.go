//go:build !darwin || !cgo

package main

func newMeter(uintptr) meterView { return nil }
