package main

/*
#cgo LDFLAGS: -framework ServiceManagement
#include "status_darwin.h"
*/
import "C"

import (
	"context"
	"net"
	"time"

	"golang.org/x/sys/unix"
)

// While the menu has no live values, keep the stream on a single sleeping
// thread. A duplicate descriptor lets cancellation wake poll even when the
// normal net.Conn close callback runs first.
func (p *packet) waitForChange(ctx context.Context, w *subscription, limit time.Duration) error {
	c, ok := p.Conn.(*net.UnixConn)
	if !ok || w.current.Traffic.State != "fresh" {
		return nil
	}
	raw, err := c.SyscallConn()
	if err != nil {
		return errContact
	}
	var fd int
	var dupErr error
	if raw.Control(func(f uintptr) { fd, dupErr = unix.FcntlInt(f, unix.F_DUPFD_CLOEXEC, 0) }) != nil || dupErr != nil {
		return nil
	}
	defer unix.Close(fd)
	defer interruptOnCancel(ctx, fd)()
	if p.SetReadDeadline(time.Time{}) != nil {
		return errContact
	}
	s := &w.current
	summary := C.RatashSummary{
		sequence: C.uint64_t(w.seq), timestamp: C.int64_t(s.at),
		up: C.uint64_t(s.Traffic.Up), down: C.uint64_t(s.Traffic.Down), count: C.uint64_t(s.Count),
	}
	left := C.ratash_wait_for_change(C.int(fd), C.uint64_t(p.ID), &summary, C.int(limit.Milliseconds()))
	if left <= 0 || p.SetReadDeadline(time.Now().Add(time.Duration(left)*time.Millisecond)) != nil {
		return errContact
	}
	w.seq, s.at = uint64(summary.sequence), int64(summary.timestamp)
	s.Traffic.Up, s.Traffic.Down, s.Count = uint64(summary.up), uint64(summary.down), int(summary.count)
	return nil
}

func openAtLogin() bool { return C.ratash_open_at_login() != 0 }
