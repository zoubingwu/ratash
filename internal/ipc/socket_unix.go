//go:build darwin || linux

package ipc

import (
	"context"
	"errors"
	"net"
	"os"
	"syscall"
)

func check(path string) error {
	info, e := os.Lstat(path)
	if e != nil {
		return e
	}
	if info.Mode()&os.ModeSocket == 0 || info.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return os.ErrPermission
	}
	return nil
}

func Listen(path string) (net.Listener, error) {
	// The caller holds the singleton lease. Never unlink a live endpoint.
	if e := check(path); e == nil {
		c, err := net.Dial("unix", path)
		if err == nil {
			c.Close()
			return nil, os.ErrExist
		}
		if !errors.Is(err, syscall.ECONNREFUSED) {
			return nil, err
		}
		if err = os.Remove(path); err != nil {
			return nil, err
		}
	} else if !errors.Is(e, os.ErrNotExist) {
		return nil, e
	}
	l, e := net.Listen("unix", path)
	if e != nil {
		return nil, e
	}
	if e = os.Chmod(path, 0600); e != nil {
		l.Close()
		return nil, e
	}
	return l, nil
}

func authorized(c net.Conn) bool {
	raw, e := c.(*net.UnixConn).SyscallConn()
	if e != nil {
		return false
	}
	ok := false
	return raw.Control(func(fd uintptr) { ok = sameUser(int(fd)) }) == nil && ok
}

func connect(ctx context.Context, path string) (net.Conn, error) {
	if e := check(path); e != nil {
		return nil, e
	}
	c, e := (&net.Dialer{}).DialContext(ctx, "unix", path)
	if e == nil && !authorized(c) {
		c.Close()
		return nil, os.ErrPermission
	}
	return c, e
}
