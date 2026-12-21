//go:build cgo

package main

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func trayStream(t *testing.T) (*packet, *os.File) {
	t.Helper()
	fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	peer := os.NewFile(uintptr(fds[1]), "server")
	t.Cleanup(func() { peer.Close() })
	f := os.NewFile(uintptr(fds[0]), "client")
	conn, err := net.FileConn(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	return &packet{Conn: conn, header: header{1, 7}}, peer
}

func TestTrayPreservesDeltaOrder(t *testing.T) {
	p, server := trayStream(t)
	send := func(id, seq int, event string) {
		body := fmt.Appendf(nil, `{"protocol_version":1,"request_id":%d,"stream":"status","item":{"sequence":%d,"timestamp_unix_ms":%d,"kind":"event","event":%s}}`, id, seq, time.Now().UnixMilli(), event)
		if _, err := server.Write(append(binary.BigEndian.AppendUint32(nil, uint32(len(body))), body...)); err != nil {
			t.Fatal(err)
		}
	}
	var w subscription
	w.seq = 1
	w.current.at = 1
	w.current.Supervisor.Lifecycle, w.current.Core.Lifecycle = "ready", "ready"
	w.current.Traffic.State = "fresh"
	send(7, 2, `{"traffic":{"state":"fresh","upload_bytes_per_second":17},"supervisor":{"uptime_seconds":1}}`)
	send(7, 3, `{"traffic":{"download_bytes_per_second":34},"connection_count":99}`)
	send(7, 4, `{"tun":{"effective":false},"core":{"lifecycle":"stopped"}}`)
	send(7, 6, `{"traffic":{"upload_bytes_per_second":42}}`)
	send(8, 5, `{"connection_count":6}`)
	read := func() streamFrame {
		t.Helper()
		if err := p.waitForChange(t.Context(), &w, time.Second); err != nil {
			t.Fatal(err)
		}
		var buf []byte
		var frame streamFrame
		if err := p.read(&buf, &frame); err != nil {
			t.Fatal(err)
		}
		return frame
	}
	frame := read()
	if w.seq != 3 || frame.Item.Sequence != 4 {
		t.Fatalf("unexpected handoff at %d -> %d", w.seq, frame.Item.Sequence)
	}
	s, err := w.merge(frame)
	if err != nil || s.Core.Lifecycle != "stopped" || s.Traffic.Up != 17 || s.Traffic.Down != 34 || s.Count != 99 {
		t.Fatal("coalescing lost traffic or a lifecycle change", err)
	}
	if _, err = w.merge(read()); err != errReply {
		t.Fatal("sequence gap was hidden")
	}
	if read().header == p.header {
		t.Fatal("request mismatch was hidden")
	}
}

func TestSocketCancellationInterruptsWait(t *testing.T) {
	p, _ := trayStream(t)
	var w subscription
	w.current.Traffic.State = "fresh"
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- p.waitForChange(ctx, &w, 5*time.Second) }()
	cancel()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("canceled wait succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("a closed window left a blocked subscription")
	}
}

func TestCancelPartialCatalogRead(t *testing.T) {
	root, err := os.MkdirTemp("/tmp", "ratash-pages-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	server, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(root, "supervisor.sock"), Net: "unix"})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	server.SetDeadline(time.Now().Add(3 * time.Second))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := (&client{root: root}).nodes(ctx, scope{}, "")
		done <- err
	}()
	conn, err := server.AcceptUnix()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	var buf []byte
	if _, err := readFrame(conn, &buf); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte{0, 0, 0, 32, '{'}); err != nil {
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if err != errContact {
			t.Fatalf("unexpected result for a canceled page: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("navigation left the catalog reader waiting for a partial frame")
	}
}
