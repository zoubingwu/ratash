//go:build linux || darwin

package control

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/zoubingwu/ratash/internal/cli"
	"github.com/zoubingwu/ratash/internal/conninfo"
	"github.com/zoubingwu/ratash/internal/ipc"
	"github.com/zoubingwu/ratash/internal/mihomo"
)

type cliFixture struct {
	*fixtureRuntime
	app   *Supervisor
	url   string
	call  func(int, ...string) object
	stdin *bytes.Buffer
}

func cliSession(t *testing.T) cliFixture {
	t.Helper()
	r, root := fixture(t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "proxy-groups:\n  - {name: Manual, type: select, proxies: [DIRECT]}\nrules:\n  - DOMAIN-SUFFIX,example.com,Manual\n  - MATCH,Manual\n")
	}))
	t.Cleanup(source.Close)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	t.Cleanup(cancel)
	app, err := Open(ctx, root, func(context.Context) (Runtime, error) { return r, nil })
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { app.Close() })
	socket := filepath.Join(root, "supervisor.sock")
	listener, err := ipc.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- ipc.Serve(ctx, listener, app.Handle) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	})
	request := func(ctx context.Context, op string, p object) (object, error) { return ipc.Call(ctx, socket, op, p) }
	var stdin bytes.Buffer
	run := func(want int, args ...string) object {
		t.Helper()
		var stdout, stderr bytes.Buffer
		code := cli.Run(ctx, append(args, "--json"), &stdin, &stdout, &stderr, request, nil)
		if code != want || (stdout.Len() == 0) != (code != 0) || (stderr.Len() == 0) != (code == 0) {
			t.Fatal(args, code, stdout.String(), stderr.String())
		}
		var response object
		if json.Unmarshal(append(stdout.Bytes(), stderr.Bytes()...), &response) != nil {
			t.Fatal("invalid CLI response")
		}
		if code != 0 {
			return response["error"].(object)
		}
		return response["data"].(object)
	}
	return cliFixture{r, app, source.URL + "/one.yaml", run, &stdin}
}

func TestRulePreflight(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	original := f.app.current()
	for _, args := range [][]string{
		{"--append", "DOMAIN,other.test,DIRECT"},
		{"--before", "MATCH,Manual", "DOMAIN,api.example.com,DIRECT"},
	} {
		warning := f.call(0, append([]string{"rule", "add", "--dry-run"}, args...)...)
		if warning["possible_shadow"] == nil {
			t.Fatal(warning)
		}
	}
	problem := f.call(4, "rule", "add", "--prepend", "MATCH,DIRECT")
	if problem["code"] != "rule_shadowed" || problem["details"].(object)["conflicting_rule"] == nil {
		t.Fatal(problem)
	}
	f.call(0, "rule", "add", "--before", "MATCH,Manual", "DOMAIN,notexample.com,DIRECT", "--dry-run")
	args := []string{"rule", "add", "--before", "MATCH,Manual", "DOMAIN,other.test,DIRECT"}
	f.call(4, "rule", "add", "--prepend", "DOMAIN,other.test,missing")
	f.call(5, append(args, "--expected-generation", "0")...)
	dry := f.call(0, append(args, "--dry-run")...)
	same := f.call(0, "rule", "replace", "MATCH,Manual", "MATCH,Manual")
	if dry["preflight_id"] != nil || same["changed"] != false || same["preflight_id"] != nil {
		t.Fatal(dry, same)
	}
	preview := f.call(0, append(args, "--expected-generation", "1")...)
	if preview["restart_core"] != true || preview["resulting_position"] != float64(1) || f.app.current() != original || !slices.Equal(f.history(), []uint64{1}) {
		t.Fatal(preview)
	}
	id := preview["preflight_id"].(string)
	f.call(4, "apply", "unknown")
	result := f.call(0, "apply", id)
	if result["changed_rule"] != args[4] || !slices.Equal(f.history(), []uint64{1, 2}) {
		t.Fatal(result)
	}
	f.call(4, "apply", id)
	stale := f.call(0, "rule", "remove", args[4])
	_, err := f.app.execute(t.Context(), input{op: "proxy_select", group: "Manual", node: "core-a"})
	if err != nil {
		t.Fatal(err)
	}
	f.call(4, "apply", stale["preflight_id"].(string))
	if len(f.app.current().Rules) != 3 {
		t.Fatal("stale mutation applied")
	}
}

func (f cliFixture) apply(args ...string) object {
	p := f.call(0, args...)
	return f.call(0, "apply", p["preflight_id"].(string))
}

func TestProfilePreflight(t *testing.T) {
	f := cliSession(t)
	add := f.call(0, "profile", "add", f.url)
	if add["start_core"] != true || f.app.current().Active() != nil || len(f.history()) != 0 {
		t.Fatal(add)
	}
	first := f.call(0, "apply", add["preflight_id"].(string))["profile"].(object)
	other := f.apply("profile", "add", f.url+"?two")["profile"].(object)
	f.apply("profile", "refresh", other["id"].(string))
	if len(f.history()) != 2 || f.app.current().ActiveID != first["id"] {
		t.Fatal(f.history())
	}
	use := f.call(0, "profile", "use", other["id"].(string))
	if len(f.history()) != 2 || use["restart_core"] != true {
		t.Fatal(use)
	}
	f.call(0, "apply", use["preflight_id"].(string))
	f.apply("profile", "refresh", other["id"].(string))
	if len(f.history()) != 3 || f.app.current().ActiveID != other["id"] {
		t.Fatal(f.history())
	}
}

func TestSaveCurrentDefault(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	args := []string{"proxy", "select", "Manual", "provider-only", "--expected-generation", "1"}
	preview := f.call(0, args...)
	if preview["changed"] != true || len(f.app.current().Active().Selections) != 0 {
		t.Fatal(preview)
	}
	f.call(0, "apply", preview["preflight_id"].(string))
	again := f.call(0, args...)
	if again["changed"] != false || again["preflight_id"] != nil || len(f.app.current().Active().Selections) != 1 {
		t.Fatal(again)
	}
}

func TestSelectionPreflight(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	f.call(2, "proxy", "select", "Manual", "core-a")
	f.call(5, "proxy", "select", "Manual", "core-a", "--expected-generation", "2")
	ambiguous := f.call(4, "proxy", "select", "Manual", "shared", "--expected-generation", "1")
	if ambiguous["details"].(object)["selectable"] != false {
		t.Fatal(ambiguous)
	}
	preview := f.call(0, "proxy", "select", "Manual", "core-a", "--expected-generation", "1")
	if f.selects.Load() != 0 || preview["restart_core"] != false {
		t.Fatal(preview)
	}
	result := f.call(0, "apply", preview["preflight_id"].(string))
	if f.selects.Load() != 1 || result["persisted"] != true || len(f.history()) != 1 {
		t.Fatal(result)
	}
}

func TestRequiredHostFailurePreservesRuntime(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	old := f.app.current()
	args := []string{"rule", "add", "--prepend", "DOMAIN,extra.test,DIRECT", "--check-host", "service.example.com"}
	preview := f.call(0, args...)
	if len(preview["checks"].([]any)) != 7 {
		t.Fatal(preview)
	}
	f.failedHost.Store("service.example.com")
	f.call(5, "apply", preview["preflight_id"].(string))
	f.call(4, "apply", preview["preflight_id"].(string))
	rejected := f.call(5, args...)
	if rejected["code"] != "connectivity_failed" || len(rejected["details"].(object)["checks"].([]any)) != 7 || f.app.current() != old || len(f.history()) != 1 {
		t.Fatal(rejected)
	}
	f.failedHost.Store("github.com")
	duplicate := f.call(5, "proxy", "select", "Manual", "core-a", "--expected-generation", "1", "--check-host", "GitHub.com")
	details := duplicate["details"].(object)
	checks := details["checks"].([]any)
	if details["failure_category"] != "required_host_failed" || len(checks) != 6 || checks[1].(object)["required"] != true {
		t.Fatal(duplicate)
	}
	if f.selects.Load() != 0 {
		t.Fatal("changed live selection")
	}
}

func TestAdvisoryFailuresAllowRepair(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	f.failedHost.Store("github.com")
	preview := f.call(0, "rule", "add", "--prepend", "DOMAIN,store.example.com,DIRECT", "--check-host", "service.example.com")
	checks := preview["checks"].([]any)
	if checks[1].(object)["required"] != false || checks[1].(object)["reason"] != "timeout" || checks[6].(object)["required"] != true {
		t.Fatal(preview)
	}
	f.failedHost.Store("*")
	f.call(5, "apply", preview["preflight_id"].(string))
	repair := f.call(0, "rule", "add", "--prepend", "DOMAIN,store.example.com,DIRECT")
	for _, check := range repair["checks"].([]any) {
		if check.(object)["passed"] != false || check.(object)["required"] != false {
			t.Fatal(repair)
		}
	}
	f.failedHost.Store("github.com")
	applied := f.call(0, "apply", repair["preflight_id"].(string))
	checks = applied["checks"].([]any)
	if checks[0].(object)["passed"] != true || checks[1].(object)["reason"] != "timeout" || len(f.history()) != 2 {
		t.Fatal(applied)
	}
}

func TestScopedCatalog(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	groups := f.call(0, "proxy", "groups", "--filter", "man")
	if groups["runtime_generation"] != "1" || len(groups["groups"].([]any)) != 1 {
		t.Fatal(groups)
	}
	rules := f.call(0, "rule", "list", "--target", "Manual", "--offset", "1", "--limit", "1")
	if rules["matched"] != float64(2) || rules["rules"].([]any)[0].(object)["index"] != float64(1) {
		t.Fatal(rules)
	}
	members := f.call(0, "proxy", "list", "Manual", "--filter", "CORE", "--limit", "1", "--sort", "delay")
	if members["groups"] != nil || members["runtime_generation"] != "1" || len(members["nodes"].([]any)) != 1 {
		t.Fatal(members)
	}
}

func TestWaitForProbe(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	f.call(5, "latency", "probe", "core-a", "--expected-generation", "2")
	single := f.call(0, "latency", "probe", "core-a", "--wait")
	if single["completed"] != float64(1) || single["sample"].(object)["delay_ms"] != float64(23) {
		t.Fatal(single)
	}
	all := f.call(0, "latency", "probe", "--wait")
	if all["requested"] != all["completed"] || all["sample"] != nil || all["timed_out"] != false {
		t.Fatal(all)
	}
}

func observedRoute(t *testing.T, f cliFixture) object {
	t.Helper()
	for deadline := time.Now().Add(2 * time.Second); ; {
		snapshot := f.call(0, "route", "explain", "example.com")
		if snapshot["evidence"] == "observed" {
			return snapshot["observations"].([]any)[0].(object)
		}
		if time.Now().After(deadline) {
			t.Fatal(snapshot)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNestedRouteEvidence(t *testing.T) {
	f := cliSession(t)
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, `sub-rules:
  nested: ["DOMAIN-SUFFIX,example.com,DIRECT"]
rules: ["SUB-RULE,(NETWORK,TCP),nested", "DOMAIN-SUFFIX,example.com,REJECT"]
`)
	}))
	defer source.Close()
	f.apply("profile", "add", source.URL+"/nested.yaml")
	row := observedRoute(t, f)
	if row["local_rule"] != nil || row["rule"] == nil {
		t.Fatal(row)
	}
}

func TestRouteEvidence(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	row := observedRoute(t, f)
	if row["local_rule"].(object)["index"] != float64(0) || len(row["chains"].([]any)) != 2 {
		t.Fatal(row)
	}
	unknown := f.call(0, "route", "explain", "api.example.com")
	if unknown["evidence"] != "unknown" || len(unknown["static_candidates"].([]any)) != 2 {
		t.Fatal(unknown)
	}
	f.app.mu.Lock()
	f.app.telemetry.flowsAt = 1
	f.app.mu.Unlock()
	stale := f.call(0, "route", "explain", "example.com")
	if stale["stream_health"] != "stale" || stale["evidence"] != "unknown" {
		t.Fatal(stale)
	}
	if result := f.call(0, "doctor"); result["connection_names"] != nil {
		t.Fatal("stale connection counts", result)
	}
}

func TestConnectionNameEvidence(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	observedRoute(t, f)
	result := f.call(0, "doctor")
	names, _ := result["connection_names"].(object)
	if names["sampled"] != float64(5) || names["named"] != float64(4) || names["ip_only"] != float64(1) ||
		names["sniffed"] != float64(2) || names["fake_ip"] != float64(1) || result["connections"] != nil {
		t.Fatal(result)
	}
	rows := f.call(0, "connections", "list")["connections"].([]any)
	sources := []string{"fake_ip", "sniffed", "ip_only", "sniffed", "unknown"}
	if len(rows) != len(sources) {
		t.Fatal(rows)
	}
	for i, want := range sources {
		if rows[i].(object)["host_source"] != want {
			t.Fatal(rows)
		}
	}
	for _, host := range []string{"mapped.example.test", "DIFFERENT.example.test."} {
		matches := f.call(0, "connections", "list", "--host", host)["connections"].([]any)
		route := f.call(0, "route", "explain", host)
		if len(matches) != 1 || matches[0].(object)["host"] != "mapped.example.test" ||
			matches[0].(object)["sniffed_host"] != "different.example.test" || route["evidence"] != "observed" {
			t.Fatal(matches, route)
		}
	}
}

func TestConnectionDisplayHints(t *testing.T) {
	const frame = `{"connections":[
		{"metadata":{"destinationIP":"fd7a:115c:a1e0::9","destinationPort":"22","sourceIP":"fdfe:dcba:9876::1","sourcePort":"49999"},"rule":"Match","chains":["DIRECT"]},
		{"metadata":{"destinationIP":"100.100.100.100","destinationPort":"53"}},
		{"metadata":{"host":"[2001:db8::1]","sniffHost":"hello.example.test","process":"C:\\private\\browser.exe","processPath":"private"}},
		{"metadata":{"host":"origin.example.test","destinationIP":"fd7a:115c:a1e0::9","dnsMode":"hosts"}},
		{"metadata":{"destinationIP":"100.64.0.99"}}
	]}`
	flows, err := mihomo.DecodeConnections([]byte(frame))
	if err != nil {
		t.Fatal(err)
	}
	s := &Supervisor{telemetry: telemetry{flows: flows, flowsAt: time.Now().UnixMilli(), streams: map[string]string{"connections": "healthy"}}}
	lookups := 0
	lookup := func(context.Context) conninfo.Names {
		lookups++
		return conninfo.Names{netip.MustParseAddr("fd7a:115c:a1e0::9"): "nas.team.ts.net"}
	}
	m := s.snapshot(mihomo.MaxConnections)
	labelConnections(t.Context(), m, lookup)
	b, err := json.Marshal(m["connections"])
	var rows []object
	if err != nil || json.Unmarshal(b, &rows) != nil || len(rows) != 5 || bytes.Contains(b, []byte("private")) ||
		bytes.Contains(b, []byte("49999")) || bytes.Contains(b, []byte("fdfe:")) {
		t.Fatal("lost a connection or exposed private metadata")
	}
	if rows[0]["tailscale_name"] != "nas.team.ts.net" || rows[0]["host"] != nil || rows[0]["host_source"] != "ip_only" ||
		rows[0]["destination_ip"] != "fd7a:115c:a1e0::9" || rows[0]["rule"] != "Match" ||
		rows[1]["tailscale_name"] != "Tailscale DNS" || rows[2]["process"] != "browser.exe" ||
		rows[2]["host"] != "hello.example.test" || rows[2]["destination_ip"] != "2001:db8::1" ||
		rows[3]["host"] != "origin.example.test" || rows[3]["host_source"] != "hosts" || rows[4]["tailscale_name"] != nil {
		t.Fatal(rows)
	}
	s.telemetry.flowsAt = 1
	stale := s.snapshot(mihomo.MaxConnections)
	labelConnections(t.Context(), stale, lookup)
	if lookups != 1 || stale["connections"].([]mihomo.Connection)[0].Host != nil {
		t.Fatal("looked up stale data or changed Core evidence")
	}
}

func TestConnectionsBeyondLegacySnapshot(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	observedRoute(t, f)
	// The last connection must be searchable even after the old sample is full.
	frame := `{"connections":[` + strings.Repeat(`{"metadata":{"destinationIP":"2001:db8::1"}},`, 300) +
		`{"metadata":{"sniffHost":"last.example.test"}}]}`
	flows, err := mihomo.DecodeConnections([]byte(frame))
	if err != nil {
		t.Fatal(err)
	}
	f.app.mu.Lock()
	f.app.telemetry.flows = flows
	f.app.mu.Unlock()
	if got := len(f.app.Status()["connections"].([]mihomo.Connection)); got != 256 {
		t.Fatalf("legacy status has %d rows", got)
	}
	list := f.call(0, "connections", "list")
	if len(list["connections"].([]any)) != 301 || list["truncated"] != false {
		t.Fatal("incomplete connection snapshot")
	}
	matches := f.call(0, "connections", "list", "--host", "last.example.test")
	if len(matches["connections"].([]any)) != 1 || f.call(0, "route", "explain", "last.example.test")["evidence"] != "observed" {
		t.Fatal(matches)
	}
}

func TestDoctorDoesNotConnect(t *testing.T) {
	f := cliSession(t)
	result := f.call(0, "doctor")
	issues := result["issues"].([]any)
	if result["healthy"] != false || len(issues) != 1 || issues[0] != "no_active_profile" || result["connections"] != nil || len(f.history()) != 0 {
		t.Fatal(result)
	}
}

func TestDoctorWithIdleLogStream(t *testing.T) {
	f := cliSession(t)
	f.quietLogs.Store(true)
	f.apply("profile", "add", f.url)
	for deadline := time.Now().Add(2 * time.Second); ; {
		result := f.call(0, "doctor")
		network, _ := result["network"].(object)
		core, _ := network["core"].(object)
		if result["healthy"] == true && core != nil {
			if core["proxy"] != "http" || core["port"] != float64(7890) || core["fake_ip_range"] != "198.18.0.1/16" || core["authentication"] != nil || network["proxy"] != nil {
				t.Fatal(network)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal(result["issues"])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestSubscriptionRuleOverrides(t *testing.T) {
	f := cliSession(t)
	const (
		a   = "DOMAIN,a.test,DIRECT"
		b   = "DOMAIN,b.test,DIRECT"
		c   = "DOMAIN,c.test,DIRECT"
		x   = "DOMAIN,x.test,DIRECT"
		y   = "DOMAIN,b.test,REJECT"
		end = "MATCH,DIRECT"
	)
	var source atomic.Value
	publish := func(rules ...string) { source.Store("rules:\n  - " + strings.Join(rules, "\n  - ") + "\n") }
	publish(a, b, end)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, source.Load().(string))
	}))
	defer server.Close()
	first := f.apply("profile", "add", server.URL+"/first.yaml")["profile"].(object)["id"].(string)
	f.apply("rule", "add", "--before", end, x)
	f.apply("rule", "remove", a)
	f.apply("rule", "replace", b, y)
	check := func(want ...string) {
		t.Helper()
		saved, err := f.app.store.Load()
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(saved.Rules, want) || !slices.Equal(f.app.current().Rules, want) || saved.Overrides == nil || len(saved.Overrides.Edits) != 3 {
			t.Fatal(saved.Rules, saved.Overrides)
		}
	}
	check(y, x, end)
	publish(c, a, b, end)
	before := f.app.current()
	preview := f.call(0, "profile", "refresh", first)
	check(y, x, end)
	f.reject.Store(true)
	f.call(5, "apply", preview["preflight_id"].(string))
	check(y, x, end)
	f.apply("profile", "refresh", first)
	check(c, y, x, end)
	current := f.app.current()
	raw, err := f.app.store.Snapshot(current.Active())
	if err != nil || string(raw) != source.Load().(string) || current.RulesRevision != before.RulesRevision+1 {
		t.Fatal("snapshot or revision mismatch", err)
	}
	publish(a, c)
	second := f.apply("profile", "add", server.URL+"/second.yaml")["profile"].(object)["id"].(string)
	check(c, y, x, end)
	f.apply("profile", "use", second)
	check(c)
	f.apply("profile", "use", first)
	check(c, y, x, end)
}

func TestLocalConfigurationPreflight(t *testing.T) {
	f := cliSession(t)
	first := f.apply("profile", "add", f.url)["profile"].(object)["id"].(string)
	second := f.apply("profile", "add", f.url+"?two")["profile"].(object)["id"].(string)
	current := f.call(0, "config", "show")
	if current["base"].(object)["id"] != first || current["runtime_generation"] != "2" {
		t.Fatal(current)
	}
	path := current["local_path"].(string)
	read := func(path string) string {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	raw := filepath.Join(filepath.Dir(path), "subscriptions", second+".yaml")
	original := read(raw)
	local := "mode: global\nproxies:\n  - {name: Office, type: socks5, server: 127.0.0.1, port: 9000, password: sensitive, dialer-proxy: " + second + "::Manual}\nrules:\n  - DOMAIN,office.test,Office\n"
	preview := func(code int, generation, body string) object {
		f.stdin.WriteString(body)
		return f.call(code, "config", "import", "--stdin", "--expected-generation", generation)
	}
	preview(5, "1", local)
	p := preview(0, "2", local)
	if p["restart_core"] != true || read(path) == local {
		t.Fatal(p)
	}
	f.reject.Store(true)
	f.call(5, "apply", p["preflight_id"].(string))
	if read(path) == local || read(raw) != original {
		t.Fatal("failed apply changed an input")
	}
	result := f.call(0, "apply", preview(0, "2", local)["preflight_id"].(string))
	if read(path) != local || read(raw) != original || result["action"] != "configured" {
		t.Fatal(result)
	}
	for _, v := range []object{p, result, f.call(0, "config", "show")} {
		data, _ := json.Marshal(v)
		if bytes.Contains(data, []byte("sensitive")) {
			t.Fatal("leaked node credential")
		}
	}
	if len(f.call(0, "route", "explain", "office.test")["static_candidates"].([]any)) != 0 {
		t.Fatal("global mode used rules")
	}
	f.apply("profile", "use", second)
	if !slices.Equal(f.app.current().Rules, []string{"DOMAIN,office.test,local::Office", "DOMAIN-SUFFIX,example.com," + second + "::Manual", "MATCH," + second + "::Manual"}) {
		t.Fatal(f.app.current().Rules)
	}
	f.apply("profile", "use", first)
	f.call(4, "profile", "remove", second)
	if read(raw) != original {
		t.Fatal("removed referenced source")
	}
	f.call(0, "apply", preview(0, "5", "{}")["preflight_id"].(string))
	f.apply("profile", "remove", second)
	if _, err := os.Stat(raw); !os.IsNotExist(err) {
		t.Fatal("removed subscription retained", err)
	}
}

func TestDesktopRoutingMode(t *testing.T) {
	f := cliSession(t)
	f.apply("profile", "add", f.url)
	socket := filepath.Join(f.app.root, "supervisor.sock")
	call := func(op string, args object) object {
		t.Helper()
		reply, err := ipc.Call(t.Context(), socket, op, args)
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	before := f.app.current()
	change := object{"mode": "global", "expected_generation": before.Generation}
	if result := call("routing_mode", change); result["error"] != nil {
		t.Fatal(result)
	}
	after := f.app.current()
	if after.Generation != before.Generation+1 || after.Mode != "global" || after.RulesRevision != before.RulesRevision {
		t.Fatal("mode did not commit independently of the rules")
	}
	if result := call("routing_mode", change); result["error"] == nil {
		t.Fatal("accepted a stale menu action")
	}
	snapshot := call("tray_snapshot", nil)["data"].(object)["data"].(object)
	if snapshot["mode"] != "global" || snapshot["runtime_generation"] != json.Number("2") {
		t.Fatal(snapshot)
	}
}
