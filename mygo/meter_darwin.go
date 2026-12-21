package main

/*
#cgo CFLAGS: -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include "meter_darwin.h"
*/
import "C"

import (
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

type nativeMeter C.uintptr_t

func newMeter(window uintptr) meterView {
	handle := nativeMeter(C.ratash_meter_new(C.uintptr_t(window)))
	if handle == 0 {
		return nil
	}
	return handle
}

func (m nativeMeter) close() { C.ratash_meter_close(C.uintptr_t(m)) }

func (m nativeMeter) show(active, traffic, count bool) {
	C.ratash_meter_show(C.uintptr_t(m), C.bool(active), C.bool(traffic), C.bool(count))
}

func rgb(c ui.Color) C.uint32_t {
	return C.uint32_t(uint32(c.R)<<16 | uint32(c.G)<<8 | uint32(c.B))
}

func (m nativeMeter) place(slot int, r ui.Rect, color, accent ui.Color) {
	C.ratash_meter_place(C.uintptr_t(m), C.int(slot), C.float(r.X), C.float(r.Y), C.float(r.W), C.float(r.H), rgb(color), rgb(accent))
}

func (m nativeMeter) post(s status, since int64, samples *history) {
	var frame C.RatashReading
	values := [...]string{elapsed(time.Now().UnixMilli() - since), rate(s, false), rate(s, true), strconv.Itoa(s.Count)}
	for i, label := range values {
		for j := range min(len(label), len(frame.labels[i])-1) {
			frame.labels[i][j] = C.uint8_t(label[j])
		}
	}
	peak := float32(samples.peak())
	for i, sample := range samples {
		frame.up[i], frame.down[i] = C.float(float32(sample.Up)/peak), C.float(float32(sample.Down)/peak)
	}
	C.ratash_meter_post(C.uintptr_t(m), frame)
}
