//go:build darwin || linux

package service

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
)

func TestTransferLiveSession(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	dir := t.TempDir()
	ep := config.Endpoint{Path: filepath.Join(dir, "controller"), Secret: "fixture"}
	key := runtimeKey{12, hexDigest([]byte("fixture"))}
	srv := &server{control: dir, candidates: make(chan *candidate), binary: asset{SHA: hexDigest([]byte("core"))}}
	// A pipe closing is the guardian's stop signal. It must outlive both owners.
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	defer writer.Close()
	child := &process{identity: identity{PID: 0}, control: writer, done: make(chan struct{})}
	go func() { var b [1]byte; reader.Read(b[:]); close(child.done) }()
	session := &ownerSession{server: srv, ep: ep, current: &bundle{key: key}, child: child, instance: 4}
	a, b := net.Pipe()
	old := &Client{conn: a, canTransfer: true}
	defer old.Close()
	exited := make(chan struct{})
	peer := func(pid int) identity { return identity{1, pid, processStart(pid)} }
	go func() { defer close(exited); session.run(ctx, b, dir, peer(os.Getppid())) }()
	ticket := hexDigest([]byte("ticket"))
	if old.Handoff(ctx, ticket, 12, 5) || old.Handoff(ctx, ticket, 11, 4) {
		t.Fatal("stale instance or generation accepted")
	}
	for _, scenario := range []string{"wrong ticket", "rejected proposal", "accept"} {
		reject := scenario != "accept"
		offered := ticket
		if scenario == "wrong ticket" {
			offered = hexDigest([]byte("other"))
		}
		client, remote := net.Pipe()
		go func() {
			defer remote.Close()
			var hello request
			if readMessage(remote, &hello, maxManifest) == nil && hello.Operation == "attach" {
				srv.offer(ctx, remote, peer(os.Getpid()), hello.Ticket)
			}
		}()
		result := make(chan bool, 1)
		go func() { result <- old.Handoff(ctx, ticket, 12, 4) }()
		next, err := attach(ctx, client, offered, func(endpoint config.Endpoint, generation uint64, digest string) error {
			if offered != ticket {
				t.Error("disclosed controller to unrelated candidate")
			}
			if endpoint != ep || generation != key.generation || digest != key.digest {
				t.Error("incorrect proposal")
			}
			if reject {
				return errors.New("reject candidate")
			}
			return nil
		})
		if (<-result) == reject || (err != nil) != reject {
			t.Fatalf("reject=%t: %v", reject, err)
		}
		if reject {
			if id, e := old.Status(ctx); e != nil || id != 4 {
				t.Fatal("lost incumbent", e)
			}
			continue
		}
		if _, e := old.Status(ctx); e == nil {
			t.Fatal("old owner still active")
		}
		if id, e := next.Status(ctx); e != nil || id != 4 || next.current != key || !child.alive() {
			t.Fatal("Core changed", e)
		}
		next.Close()
	}
	select {
	case <-exited:
		if child.alive() {
			t.Fatal("ordinary disconnect did not stop guardian")
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
