//go:build ratash_contract

package main

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

// Exercise the repository's production Go transport. The fixture has no lifecycle
// adapter, Profile source, Core, privileged service or installed CLI.
func TestSupervisorContract(t *testing.T) {
	name, base := "contract", "/tmp"
	if runtime.GOOS == "windows" {
		name, base = "contract.exe", ""
	}
	path, err := filepath.Abs(filepath.Join("../target/mygo", name))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.MkdirTemp(base, "ratash-ipc-")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(root)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, root)
	cmd.Dir, cmd.Stderr = root, os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err = cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		in.Close()
		if err := cmd.Wait(); err != nil {
			t.Error(err)
		}
	}()
	if line, err := bufio.NewReader(out).ReadString('\n'); err != nil || line != "ready\n" {
		t.Fatal("IPC fixture did not start", err)
	}

	cl := client{root: root}
	checkProxyStream(t, ctx, &cl, func() error {
		_, err := in.Write([]byte("probe\n"))
		return err
	})
	cfg, err := cl.configuration(ctx, 7)
	if err != nil || cfg.Base.Name != "Work" || len(cfg.Sections) != 1 || cfg.Sections[0].Rows[0].Value != "rule" {
		t.Fatal(cfg, err)
	}
	if _, err = cl.configuration(ctx, 8); !errors.Is(err, errReply) {
		t.Fatal("accepted stale configuration", err)
	}
	tail, err := cl.logs(ctx, nil)
	if err != nil || len(tail.Records) != 1 || tail.Records[0].Message != "fixture" {
		t.Fatal("unexpected log tail", tail, err)
	}
	unavailable := func(op string, err error) {
		t.Helper()
		var f *failure
		if !errors.As(err, &f) || f.Code != "operation_unavailable" || f.Message != "The lifecycle service is not connected" {
			t.Fatalf("%s did not reach the fixture application: %#v", op, err)
		}
	}
	_, err = cl.nodes(ctx, scope{}, "")
	unavailable("proxy", err)
	cat, err := cl.nodes(ctx, scope{}, "Primary")
	if err != nil {
		t.Fatal(err)
	}
	if n := cat.selected; n == nil || n.ID != "auto" || n.readingID() != "tokyo" || n.Delay == nil || *n.Delay != 95 || n.canTest() {
		t.Fatal("missing selected URLTest member on the second page", n)
	}
	if cat.nodes[1].Target != nil {
		t.Fatal("used a selection from a different snapshot")
	}
	for _, kind := range []string{"profile", "rule"} {
		_, err = cl.list(ctx, kind)
		unavailable(kind, err)
	}
	for _, op := range []string{"profile_add", "profile_refresh", "profile_use", "profile_remove", "proxy_select", "delay_probe"} {
		a := action{op: op, generation: 7, profile: "Work", url: "https://subscriptions.example/path", node: "Tokyo", group: "Primary"}
		unavailable(op, cl.run(ctx, a))
	}
}

func checkProxyStream(t *testing.T, ctx context.Context, cl *client, publish func() error) {
	t.Helper()
	var legacy []*packet
	var buf []byte
	for _, feed := range []string{summaryFeed, fullFeed} {
		p, err := cl.open(ctx, feed, nil, 5*time.Second)
		if err != nil {
			t.Fatal(err)
		}
		defer p.close()
		var f streamFrame
		if err := p.read(&buf, &f); err != nil || f.header != p.header || f.Item.Kind != "snapshot" {
			t.Fatalf("%s snapshot: %v", feed, err)
		}
		var sub subscription
		s, err := sub.merge(f)
		if err != nil || feed == summaryFeed && len(s.Connections) != 0 ||
			feed == fullFeed && (len(s.Connections) != 301 || s.Connections[300].destination != "last.example.test") {
			t.Fatalf("%s connections: %d, %v", feed, len(s.Connections), err)
		}
		legacy = append(legacy, p)
	}
	read, stop := context.WithCancel(ctx)
	defer stop()
	var delay time.Duration
	var frames []update
	err := cl.stream(read, proxyFeed, func(u update) bool {
		frames = append(frames, u)
		if len(frames) == 1 {
			if err := publish(); err != nil {
				t.Fatal(err)
			}
		} else if len(frames) == 3 {
			stop()
		}
		return false
	}, &delay)
	if len(frames) != 3 || !frames[0].initial || !frames[0].push || frames[0].changes != nil ||
		frames[0].status.Core.Lifecycle != "unconfigured" || frames[0].status.Tun.Reason.Value != "no_active_profile" ||
		frames[1].initial || frames[2].changes != nil {
		t.Fatalf("expected a baseline, a single update and a clean next event, got %d frames: %v", len(frames), err)
	}
	p := frames[1].changes
	if p == nil || p.Snapshot != ^uint64(0) || p.Generation != 7 || len(p.Nodes) != 1 ||
		p.Nodes[0].Probe != "succeeded" || p.Nodes[0].Delay == nil || *p.Nodes[0].Delay != 999 {
		t.Fatalf("unexpected Node update: %+v", p)
	}
	for _, p := range legacy {
		var f streamFrame
		if err := p.read(&buf, &f); err != nil || f.Item.Sequence != 2 || bytes.Contains(f.Item.Event, []byte("proxy_update")) {
			t.Fatal("a legacy subscriber received the wrong projection", err)
		}
	}
}
