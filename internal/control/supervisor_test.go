//go:build linux || darwin

package control

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/ipc"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

type fixtureRuntime struct {
	ep          config.Endpoint
	instance    uint64
	generations []uint64
	reject      atomic.Bool
	failedHost  atomic.Value
	quietLogs   atomic.Bool
	mu          sync.Mutex
	selects     atomic.Int32
}

func (f *fixtureRuntime) Endpoint() config.Endpoint { return f.ep }
func (f *fixtureRuntime) Validate(_ context.Context, c *config.Config, _ string) error {
	_, e := config.Verify(c.YAML, f.ep)
	return e
}

func (f *fixtureRuntime) Apply(_ context.Context, _ *config.Config, _ string, gen uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.generations = append(f.generations, gen)
	if f.reject.Swap(false) {
		return errors.New("injected apply failure")
	}
	f.instance++
	return nil
}

func (f *fixtureRuntime) Stop(context.Context) error             { return nil }
func (f *fixtureRuntime) Close() error                           { return nil }
func (f *fixtureRuntime) Status(context.Context) (uint64, error) { return f.instance, nil }
func (f *fixtureRuntime) PID() int                               { return 42 }
func (f *fixtureRuntime) Restart() (bool, int, int64)            { return false, 0, 0 }

func (f *fixtureRuntime) history() []uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.generations)
}

func fixture(t *testing.T) (*fixtureRuntime, string) {
	t.Helper()
	root, e := os.MkdirTemp("/tmp", "ratash-go-*")
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	path := filepath.Join(root, "controller.sock")
	f := &fixtureRuntime{ep: config.Endpoint{Path: path, Secret: "fixture"}}
	listener, e := net.Listen("unix", path)
	if e != nil {
		t.Fatal(e)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture" {
			w.WriteHeader(401)
			return
		}
		path := r.URL.Path
		if websocket.IsWebSocketUpgrade(r) {
			upgrader := websocket.Upgrader{}
			conn, err := upgrader.Upgrade(w, r, nil)
			if err != nil {
				return
			}
			defer conn.Close()
			if path == "/logs" {
				if f.quietLogs.Load() {
					_, _, _ = conn.ReadMessage()
					return
				}
				path = "/log"
			}
			data, e := os.ReadFile("../../fixtures/mihomo/v1.19.35" + path + ".json")
			if e != nil {
				t.Error(e)
				return
			}
			if conn.WriteMessage(websocket.TextMessage, data) == nil {
				_, _, _ = conn.ReadMessage()
			}
			return
		}
		if r.Method == "PUT" && path == "/proxies/Manual/" {
			f.selects.Add(1)
			w.WriteHeader(204)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch path {
		case "/configs":
			io.WriteString(w, `{"tun":{"enable":true},"mixed-port":7890,"ipv6":true,"authentication":["private"]}`)
		case "/proxies", "/version", "/providers/proxies":
			if path == "/providers/proxies" {
				path = "/providers"
			}
			b, err := os.ReadFile("../../fixtures/mihomo/v1.19.35" + path + ".json")
			if err != nil {
				t.Error(err)
				return
			}
			w.Write(b)
		default:
			io.WriteString(w, `{"delay":23}`)
		}
	})}
	go server.Serve(listener)
	t.Cleanup(func() { server.Close() })
	return f, root
}

func TestSupervisorTransactionsAndDesktopStream(t *testing.T) {
	f, root := fixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	var header atomic.Value
	header.Store("upload=1; download=50; total=200; expire=1800000000")
	src := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if value := header.Load().(string); value != "" {
			w.Header().Set("Subscription-Userinfo", value)
		}
		io.WriteString(w, "proxy-groups:\n  - {name: Manual, type: select, proxies: [DIRECT]}\nrules:\n  - MATCH,Manual\n")
	}))
	defer src.Close()
	factory := func(context.Context) (Runtime, error) { return f, nil }
	app, e := Open(ctx, root, factory)
	if e != nil {
		t.Fatal(e)
	}
	defer func() {
		if app != nil {
			app.Close()
		}
	}()
	socket := filepath.Join(root, "supervisor.sock")
	listener, e := ipc.Listen(socket)
	if e != nil {
		t.Fatal(e)
	}
	serve, stop := context.WithCancel(ctx)
	done := make(chan error, 1)
	go func() { done <- ipc.Serve(serve, listener, app.Handle) }()
	defer stop()
	request := func(op string, args object, code string) object {
		t.Helper()
		m, err := ipc.Call(ctx, socket, op, args)
		if err != nil {
			t.Fatal(op, err)
		}
		if fail, ok := m["error"].(object); ok {
			if fail["code"] != code {
				t.Fatalf("%s: %v", op, fail)
			}
			return fail
		}
		if code != "" {
			t.Fatalf("%s unexpectedly succeeded", op)
		}
		return m["data"].(object)["data"].(object)
	}
	if request("get_status", nil, "")["core"].(object)["lifecycle"] != "unconfigured" {
		t.Fatal("non-empty Supervisor")
	}
	first := request("profile_add", object{"subscription_url": src.URL + "/One.yaml?key=private"}, "")["profile"].(object)
	if first["subscription_url"] != src.URL || strings.Contains(first["name"].(string), "One") || first["active"] != true {
		t.Fatal("incorrect Profile summary")
	}
	checkProbes := func(generation int) {
		t.Helper()
		coreID := mihomo.NodeID("core", "core-a")
		var ids []string
		for _, row := range request("latency_list", nil, "")["samples"].([]any) {
			if sample := row.(object); sample["node_name"] == "core-a" {
				ids = append(ids, sample["node_id"].(string))
			}
		}
		if !slices.Equal(ids, []string{coreID}) {
			t.Fatalf("unexpected probe targets for core-a: %v", ids)
		}
		if request("latency_show", object{"node": "core-a"}, "")["sample"].(object)["node_id"] != coreID {
			t.Fatal("latency lookup lost the Core identity")
		}
		request("run_delay_probe", object{"expected_generation": generation, "node": "core-a"}, "")
		request("latency_show", object{"node": "shared"}, "node_ambiguous")
		request("run_delay_probe", object{"expected_generation": generation, "node": "shared"}, "node_ambiguous")
	}
	checkProbes(1)
	second := request("profile_add", object{"subscription_url": src.URL + "/Two.yaml"}, "")["profile"].(object)
	checkProbes(2)
	if second["active"] != false || len(f.history()) != 2 {
		t.Fatal("second Profile did not contribute to the runtime")
	}
	if second["remaining_bytes"] != json.Number("149") || second["expires_at_unix_ms"] != json.Number("1800000000000") {
		t.Fatal(second)
	}
	refreshUsage := func(value string) object {
		header.Store(value)
		request("profile_refresh", object{"profile": second["id"]}, "")
		return request("profile_list", nil, "")["profiles"].([]any)[1].(object)
	}
	if row := refreshUsage("total=200; upload=201; download=0"); row["remaining_bytes"] != json.Number("0") || row["expires_at_unix_ms"] != nil {
		t.Fatal(row)
	}
	if row := refreshUsage("total=200; upload=bad; download=0"); row["remaining_bytes"] != nil || row["total_bytes"] != json.Number("200") {
		t.Fatal(row)
	}
	if row := refreshUsage(""); row["total_bytes"] != nil {
		t.Fatal(row)
	}
	request("profile_remove", object{"profile": first["id"]}, "profile_active")
	request("proxy_select", object{"expected_generation": 2, "group": "Manual", "node": "shared"}, "node_ambiguous")
	request("proxy_select", object{"expected_generation": 2, "group": "Manual", "node": "core-a"}, "")
	if f.selects.Load() != 1 {
		t.Fatal("selection lost")
	}
	f.reject.Store(true)
	rule := object{"rule": "DOMAIN,example.com,DIRECT", "placement": object{"position": "prepend"}, "expected_generation": 2}
	failure := request("rule_add", rule, "external_operation_failed")
	if failure["details"].(object)["recovery"].(object)["status"] != "succeeded" || !slices.Equal(f.history(), []uint64{1, 2, 3, 2}) {
		t.Fatal(failure, f.history())
	}
	if len(app.current().Rules) != 1 || f.selects.Load() != 2 {
		t.Fatal("failed to restore selection or rule set")
	}
	request("rule_add", rule, "")
	request("rule_add", rule, "operation_unavailable")
	request("delay_probe", object{"expected_generation": 1}, "operation_unavailable")
	request("profile_use", object{"profile": second["id"]}, "")
	request("profile_refresh", object{"profile": second["id"]}, "")
	request("profile_use", object{"profile": first["id"]}, "")
	if len(app.current().Rules) != 2 || f.selects.Load() < 4 {
		t.Fatal("switch lost edits or selection")
	}
	page := request("proxy_list_page", object{"group": "Manual", "groups_offset": 0, "nodes_offset": 0}, "")
	if len(page["nodes"].([]any)) != 5 {
		t.Fatal(page)
	}
	var gotDelta bool
	errDone := errors.New("received increment")
	err := ipc.Follow(ctx, socket, "subscribe_proxies", nil, func(frame object) error {
		item := frame["item"].(object)
		if item["kind"] == "snapshot" {
			if len(item["snapshot"].(object)["connections"].([]any)) != 0 {
				t.Fatal("detail in summary")
			}
			request("delay_probe", object{"node": "core-a", "expected_generation": app.current().Generation}, "")
			return nil
		}
		event := item["event"].(object)
		if _, ok := event["connections"]; ok {
			t.Fatal("summary carried connections")
		}
		delta, ok := event["proxy_update"].(object)
		if !ok {
			return nil
		}
		if delta["snapshot_id"] != page["snapshot_id"] {
			t.Fatal("unstable snapshot")
		}
		for _, v := range delta["nodes"].([]any) {
			row := v.(object)
			if row["name"] != nil || row["source"] != nil {
				t.Fatal("catalog leaked into incremental event")
			}
			if row["id"] == mihomo.NodeID("core", "core-a") && row["delay_ms"] == json.Number("23") {
				gotDelta = true
				return errDone
			}
		}
		return nil
	})
	if err != errDone || !gotDelta {
		t.Fatal("missing delta", err)
	}
	stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := app.Close(); err != nil {
		t.Fatal(err)
	}
	app = nil
	app, e = Open(ctx, root, factory)
	if e != nil {
		t.Fatal(e)
	}
	if app.current().Generation != 6 || len(app.current().Rules) != 2 || app.current().ActiveID != first["id"] {
		t.Fatal("reopen lost the committed pointer")
	}
}

func TestProbeWaitAfterRequeue(t *testing.T) {
	p := &probe{id: "node"}
	s := &Supervisor{
		st:     &state.State{Generation: 1},
		view:   &mihomo.Catalog{Nodes: map[string]mihomo.Node{"node": {Name: "Example"}}},
		probes: probeQueue{nodes: map[string]*probe{p.id: p}, due: deadlines{p}, wake: make(chan struct{}, 1)},
	}
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	done := make(chan object, 1)
	go func() {
		result, _ := s.manualProbe(ctx, input{node: p.id, expected: &s.st.Generation, wait: true})
		done <- result
	}()
	select {
	case <-s.probes.wake:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	s.mu.Lock()
	at := time.Now().UnixMilli()
	p.reading = mihomo.Reading{Time: &at, Freshness: "unavailable", Status: "queued"}
	s.mu.Unlock()
	result := <-done
	data, _ := result["data"].(object)
	if data["completed"] != 1 || data["failed"] != 1 || data["sample"].(object)["probe_status"] != "failed" {
		t.Fatal(result)
	}
}

func loadV1Fixture(t *testing.T, root string) {
	t.Helper()
	b, e := os.ReadFile("../state/testdata/v1.json")
	if e != nil {
		t.Fatal(e)
	}
	var files map[string]string
	if e = json.Unmarshal(b, &files); e != nil {
		t.Fatal(e)
	}
	for name, value := range files {
		dest := filepath.Join(root, "state", name)
		if e = os.MkdirAll(filepath.Dir(dest), 0700); e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(dest, []byte(value), 0600); e != nil {
			t.Fatal(e)
		}
	}
}
func TestV1UpgradeRebindsTheController(t *testing.T) {
	f, root := fixture(t)
	loadV1Fixture(t, root)
	app, e := Open(t.Context(), root, func(context.Context) (Runtime, error) { return f, nil })
	if e != nil {
		t.Fatal(e)
	}
	defer app.Close()
	st := app.current()
	if st.Generation != 9 || len(st.Profiles) != 2 || len(st.Rules) != 2 || st.Active().Name != "Primary" || f.selects.Load() != 1 {
		t.Fatal("V1 state failed to migrate")
	}
	if !strings.Contains(string(st.Config), f.ep.Path) || strings.Contains(string(st.Config), "fixture-session") {
		t.Fatal("reused old endpoint")
	}
}

func (f *fixtureRuntime) CheckRoutes(_ context.Context, _ *config.Config, _ []state.Selection, _ string, extra string) ([]mihomo.Check, error) {
	var checks []mihomo.Check
	failed := f.failedHost.Load()
	for _, host := range mihomo.CheckHosts(extra) {
		check := mihomo.Check{Host: host, Passed: failed != "*" && failed != host}
		if !check.Passed {
			check.Reason = "timeout"
		}
		checks = append(checks, check)
	}
	return checks, nil
}

func TestReconnectCommittedProfile(t *testing.T) {
	f, root := fixture(t)
	loadV1Fixture(t, root)
	ctx := t.Context()
	attempts := 0
	app, err := Open(ctx, root, func(context.Context) (Runtime, error) {
		attempts++
		if attempts <= 2 {
			return nil, errors.New("service offline")
		}
		return f, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	app.tx.Lock()
	defer app.tx.Unlock()
	if app.StartupError() == nil || app.Identity().Instance != 0 {
		t.Fatal("failed startup shown as connected")
	}
	var retry runtimeRetry
	app.reconcile(time.Now(), &retry)
	app.reconcile(retry.next, &retry)
	if attempts != 2 || retry.delay != 10*time.Second {
		t.Fatal("missing backoff", attempts, retry)
	}
	app.reconcile(retry.next.Add(-time.Second), &retry)
	if attempts != 2 {
		t.Fatal("retried early")
	}
	app.reconcile(retry.next, &retry)
	if app.Identity().Instance == 0 || !retry.next.IsZero() {
		t.Fatal("did not restore saved profile")
	}
	f.instance = 0
	app.reconcile(time.Now(), &retry)
	if app.Identity().Instance != 0 {
		t.Fatal("missed runtime loss")
	}
	app.reconcile(retry.next, &retry)
	if app.Identity().Instance == 0 || !slices.Equal(f.history(), []uint64{9, 10}) {
		t.Fatal("did not replace lost runtime", f.history())
	}
}

func TestLiveLogPrivacy(t *testing.T) {
	var logs logBuffer
	logs.append(logRecord{Level: "debug", Message: "GET https://example.test/private?key=private"})
	rows := logs.tail(nil)["records"].([]logRecord)
	if len(rows) != 1 || rows[0].Message != "GET https://example.test/[redacted]" {
		t.Fatal("live logs must redact before delivery")
	}
}

type transferRuntime struct {
	*fixtureRuntime
	accept bool
	stops  int
}

func (r *transferRuntime) Handoff(_ context.Context, _ string, gen, id uint64) bool {
	return r.accept && gen == 9 && id == r.instance
}
func (r *transferRuntime) Stop(context.Context) error { r.stops++; return nil }

func TestSupervisorAdoptsLiveCore(t *testing.T) {
	f, root := fixture(t)
	loadV1Fixture(t, root)
	r := &transferRuntime{fixtureRuntime: f}
	factory := func(context.Context) (Runtime, error) { return r, nil }
	old, err := Open(t.Context(), root, factory)
	if err != nil {
		t.Fatal(err)
	}
	before := old.Identity()
	st := old.current()
	if old.Handoff(t.Context(), "ticket", before.Instance) || old.ctx.Err() != nil {
		t.Fatal("failed handoff interrupted incumbent")
	}
	if _, err := InspectRuntime(t.Context(), root, r.ep, st.Generation+1, st.ConfigID); err == nil {
		t.Fatal("adopted stale state")
	}
	adopt, err := InspectRuntime(t.Context(), root, r.ep, st.Generation, st.ConfigID)
	if err != nil {
		t.Fatal(err)
	}
	r.accept = true
	if !old.Handoff(t.Context(), "ticket", before.Instance) {
		t.Fatal("handoff rejected")
	}
	old.Handle(t.Context(), "routing_mode", object{"mode": "global", "expected_generation": json.Number("9")}, func(reply object) error {
		if reply["error"] == nil {
			t.Error("retiring Supervisor accepted a mutation")
		}
		return nil
	})
	if err := old.Close(); err != nil || r.stops != 0 {
		t.Fatal("retiring Supervisor stopped Core", err)
	}
	next, err := adopt.Start(t.Context(), root, factory, r)
	if err != nil {
		t.Fatal(err)
	}
	after := next.Identity()
	if after.PID != before.PID || after.Instance != before.Instance || after.Generation != before.Generation ||
		after.Endpoint != before.Endpoint || len(f.history()) != 1 || f.selects.Load() != 1 {
		t.Fatal("runtime changed during adoption", before, after)
	}
	if err := next.Close(); err != nil || r.stops != 1 {
		t.Fatal("ordinary shutdown did not stop Core", err)
	}
}
