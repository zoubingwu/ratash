package main

import (
	"context"
	"encoding/binary"
	"path/filepath"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// A catalog read is a short sequence of one-request Unix sockets on a worker.
// Waiting on the descriptor directly avoids repeatedly waking Go's network
// poller and arming runtime timers. Long-lived subscriptions still use net.Conn.
type pageSocket struct {
	fd       int
	deadline time.Time
}

func (s pageSocket) wait(events int16) error {
	fds := [1]unix.PollFd{{Fd: int32(s.fd), Events: events}}
	for {
		left := time.Until(s.deadline)
		if left <= 0 {
			return errContact
		}
		n, err := unix.Poll(fds[:], int(left/time.Millisecond)+1)
		if err == unix.EINTR {
			continue
		}
		if err != nil || n == 0 || fds[0].Revents&events == 0 {
			return errContact
		}
		return nil
	}
}

func (s pageSocket) Read(b []byte) (int, error) {
	for time.Now().Before(s.deadline) {
		n, err := unix.Read(s.fd, b)
		if n > 0 {
			return n, nil
		}
		if err == unix.EINTR {
			continue
		}
		if err != unix.EAGAIN || s.wait(unix.POLLIN) != nil {
			break
		}
	}
	return 0, errContact
}

func (s pageSocket) send(b []byte) error {
	for len(b) > 0 {
		if time.Now().After(s.deadline) {
			return errContact
		}
		n, err := unix.Write(s.fd, b)
		if n > 0 {
			b = b[n:]
			continue
		}
		if err == unix.EINTR {
			continue
		}
		if err != unix.EAGAIN || s.wait(unix.POLLOUT) != nil {
			return errContact
		}
	}
	return nil
}

func (cl *client) readPage(ctx context.Context, op string, params any, buf *[]byte) (header, []byte, error) {
	h, data, err := cl.encode(op, params)
	if err != nil {
		return h, nil, err
	}
	path := filepath.Join(cl.root, "supervisor.sock")
	if ctx.Err() != nil || checkSocket(path) != nil {
		return h, nil, errContact
	}
	syscall.ForkLock.RLock()
	fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err == nil {
		unix.CloseOnExec(fd)
	}
	syscall.ForkLock.RUnlock()
	if err != nil {
		return h, nil, errContact
	}
	defer unix.Close(fd)
	if unix.SetNonblock(fd, true) != nil || unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_NOSIGPIPE, 1) != nil {
		return h, nil, errContact
	}
	defer interruptOnCancel(ctx, fd)()
	s := pageSocket{fd, time.Now().Add(15 * time.Second)}
	if err = unix.Connect(fd, &unix.SockaddrUnix{Name: path}); err != nil {
		if err != unix.EINPROGRESS || s.wait(unix.POLLOUT) != nil {
			return h, nil, errContact
		}
		if code, e := unix.GetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_ERROR); e != nil || code != 0 {
			return h, nil, errContact
		}
	}
	msg := make([]byte, 4+len(data))
	binary.BigEndian.PutUint32(msg, uint32(len(data)))
	copy(msg[4:], data)
	if ctx.Err() != nil || s.send(msg) != nil {
		return h, nil, errContact
	}
	frame, err := readFrame(s, buf)
	return h, frame, err
}

// Finish cancellation before close so a late callback cannot interrupt a new
// connection that happens to reuse this descriptor number.
func interruptOnCancel(ctx context.Context, fd int) func() {
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		unix.Shutdown(fd, unix.SHUT_RDWR)
		close(done)
	})
	return func() {
		if !stop() {
			<-done
		}
	}
}
