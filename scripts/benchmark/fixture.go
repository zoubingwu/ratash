//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/control"
	"github.com/zoubingwu/ratash/internal/ipc"
	"github.com/zoubingwu/ratash/internal/lifecycle"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

// These helpers belong only to the benchmark executable. Neither the installed
// CLI nor the privileged service accepts a test endpoint or a test identity.
type fixtureRuntime struct {
	ep                config.Endpoint
	socket, candidate string
}

func (r *fixtureRuntime) Endpoint() config.Endpoint   { return r.ep }
func (r *fixtureRuntime) PID() int                    { return os.Getppid() }
func (r *fixtureRuntime) Restart() (bool, int, int64) { return false, 0, 0 }
func (r *fixtureRuntime) Stop(context.Context) error  { return nil }
func (r *fixtureRuntime) Close() error                { return nil }
func (r *fixtureRuntime) Validate(_ context.Context, c *config.Config, _ string) error {
	_, e := config.Verify(c.YAML, r.ep)
	return e
}
func (r *fixtureRuntime) Apply(ctx context.Context, c *config.Config, _ string, _ uint64) error {
	if e := state.Atomic(r.candidate, c.YAML); e != nil {
		return e
	}
	_, e := r.rpc(ctx, "apply")
	return e
}
func (r *fixtureRuntime) Status(ctx context.Context) (uint64, error) { return r.rpc(ctx, "status") }
func (r *fixtureRuntime) rpc(ctx context.Context, op string) (uint64, error) {
	resp, e := ipc.Call(ctx, r.socket, op, nil)
	if e != nil {
		return 0, e
	}
	value, ok := resp["data"].(json.Number)
	if !ok {
		return 0, errors.New("the fixture rejected its Runtime Generation")
	}
	return strconv.ParseUint(string(value), 10, 64)
}
func fixtureChild(parent context.Context, role string) error {
	root := os.Getenv("RATASH_STATE_DIR")
	if filepath.Dir(root) != "/tmp" || !strings.HasPrefix(filepath.Base(root), "ratash-bench-") {
		return os.ErrPermission
	}
	if _, e := os.Stat(filepath.Join(root, ".benchmark")); e != nil {
		return e
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	go func() { _, _ = io.Copy(io.Discard, os.Stdin); cancel() }()
	r := &fixtureRuntime{config.Endpoint{Path: filepath.Join(root, "mihomo.sock"), Secret: "fixture"}, filepath.Join(root, "runtime.sock"), filepath.Join(root, "candidate.yaml")}
	switch role {
	case "service":
		l, e := ipc.Listen(r.socket)
		if e != nil {
			return e
		}
		var generation atomic.Uint64
		fmt.Println("ready")
		return ipc.Serve(ctx, l, func(_ context.Context, op string, _ object, reply func(object) error) {
			if op == "apply" {
				b, err := os.ReadFile(r.candidate)
				if err == nil {
					_, err = config.Verify(b, r.ep)
				}
				if err != nil {
					_ = reply(object{"error": "invalid configuration"})
					return
				}
				generation.Add(1)
			}
			_ = reply(object{"data": generation.Load()})
		})
	case "supervisor":
		return lifecycle.Serve(ctx, func(context.Context) (control.Runtime, error) { return r, nil }, os.Stdout)
	case "observer":
		var sequence uint64
		e := ipc.Follow(ctx, filepath.Join(root, "supervisor.sock"), "subscribe_status", nil, func(m object) error {
			item, _ := m["item"].(object)
			n, e := strconv.ParseUint(fmt.Sprint(item["sequence"]), 10, 64)
			if e != nil || n == 0 || sequence != 0 && n != sequence+1 {
				return ipc.ErrProtocol
			}
			if sequence == 0 {
				if item["kind"] != "snapshot" {
					return ipc.ErrProtocol
				}
				fmt.Println("ready")
			}
			sequence = n
			return nil
		})
		if ctx.Err() != nil {
			return nil
		}
		return e
	}
	return errors.New("unknown fixture process")
}

type coreFixture struct {
	proxies                               []byte
	started, finished, active, peak, done atomic.Int64
}

func fixtures(ctx context.Context, root string, w *workload) (*coreFixture, *httptest.Server, error) {
	var profile bytes.Buffer
	profile.WriteString("proxies:\n")
	proxies := object{}
	members := make([]string, nodes)
	for i := range nodes {
		name := nodeName(i)
		fmt.Fprintf(&profile, "- {name: %s, type: socks5, server: 127.0.0.1, port: 1}\n", name)
		proxies[name] = object{"name": name, "type": "Socks5", "alive": true}
		members[i] = name
	}
	profile.WriteString("proxy-groups:\n- name: PROXY\n  type: select\n  proxies:\n")
	for _, name := range members {
		fmt.Fprintf(&profile, "  - %s\n", name)
	}
	profile.Write(w.data["rules.yaml"])
	proxies["PROXY"] = object{"name": "PROXY", "type": "Selector", "all": members, "now": members[0], "alive": true}
	raw, e := json.Marshal(object{"proxies": proxies})
	if e != nil {
		return nil, nil, e
	}
	f := &coreFixture{proxies: raw}
	l, e := net.Listen("unix", filepath.Join(root, "mihomo.sock"))
	if e != nil {
		return nil, nil, e
	}
	api := &http.Server{Handler: f, ReadHeaderTimeout: 5 * time.Second, BaseContext: func(net.Listener) context.Context { return ctx }}
	context.AfterFunc(ctx, func() { api.Close() })
	go api.Serve(l)
	subscriptions := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, req *http.Request) {
		rw.Header().Set("Content-Type", "text/yaml")
		if req.URL.Path == "/0.yaml" {
			rw.Write(profile.Bytes())
			return
		}
		io.WriteString(rw, "proxies: []\nrules:\n- MATCH,DIRECT\n")
	}))
	return f, subscriptions, nil
}

func (f *coreFixture) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer fixture" {
		http.Error(w, "unauthorized", 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	switch r.URL.Path {
	case "/version":
		io.WriteString(w, `{"meta":true,"version":"v1.19.28"}`)
	case "/proxies":
		w.Write(f.proxies)
	case "/providers/proxies":
		io.WriteString(w, `{"providers":{}}`)
	case "/connections", "/logs", "/traffic":
		stream(w, r)
	default:
		if !strings.HasPrefix(r.URL.Path, "/proxies/") || !strings.HasSuffix(r.URL.Path, "/delay") {
			http.NotFound(w, r)
			return
		}
		f.started.CompareAndSwap(0, time.Now().UnixNano())
		count := f.active.Add(1)
		for old := f.peak.Load(); count > old && !f.peak.CompareAndSwap(old, count); old = f.peak.Load() {
		}
		time.Sleep(5 * time.Millisecond)
		f.active.Add(-1)
		if f.done.Add(1) == nodes {
			f.finished.Store(time.Now().UnixNano())
		}
		io.WriteString(w, `{"delay":5}`)
	}
}

func stream(w http.ResponseWriter, r *http.Request) {
	ws, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
	if e != nil {
		return
	}
	defer ws.Close()
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for i := 0; ; i = (i + 1) % seconds {
		ws.SetWriteDeadline(time.Now().Add(3 * time.Second))
		switch r.URL.Path {
		case "/logs":
			for j := range logsPerSecond {
				level, message := logLine(i, j)
				if ws.WriteJSON(object{"type": level, "payload": message}) != nil {
					return
				}
			}
		case "/traffic":
			up, down := traffic(i)
			if ws.WriteJSON(object{"up": up, "down": down}) != nil {
				return
			}
		case "/connections":
			if ws.WriteJSON(object{"connections": []any{}}) != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func (f *fixtureRuntime) CheckRoutes(_ context.Context, _ *config.Config, _ []state.Selection, _ string, extra string) ([]mihomo.Check, error) {
	var checks []mihomo.Check
	for _, host := range mihomo.CheckHosts(extra) {
		checks = append(checks, mihomo.Check{Host: host, Passed: true})
	}
	return checks, nil
}
