package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

func reply(kind string, data object) object {
	return object{"data": object{"output": kind, "data": data}}
}

func TestRulePlacementAndPrivateInput(t *testing.T) {
	var out, errOut bytes.Buffer
	for _, args := range [][]string{
		{"rule", "add", "MATCH,DIRECT", "--json"},
		{"rule", "add", "--prepend", "--append", "MATCH,DIRECT", "--json"},
		{"profile", "add", "ftp://example.test/fake?token=private", "--json"},
		{"doctor", "--host", "https://private@example.test", "--json"},
		{"doctor", "--host=127.0.0.1", "--json"},
		{"doctor", "--host=host.test:443", "--json"},
	} {
		code := Run(t.Context(), args, nil, &out, &errOut, nil, nil)
		var result envelope
		if code != 2 || out.Len() != 0 || json.Unmarshal(errOut.Bytes(), &result) != nil || result.Error == nil || result.Error.Code != "usage" || result.Error.Retryable || strings.Contains(errOut.String(), "private") {
			t.Fatal("invalid usage response")
		}
		errOut.Reset()
	}
	const rule = "AND,((DOMAIN,Example.com),(NETWORK,TCP)),Proxy Group"
	call := func(ctx context.Context, op string, p object) (object, error) {
		want := object{"rule": rule, "placement": object{"position": "before", "anchor": "MATCH,DIRECT"}}
		if op != "preflight_rule_add" || !reflect.DeepEqual(p, want) {
			t.Fatal(op, p)
		}
		return object{"error": object{"code": "rule_busy", "message": "Try again", "retryable": true}}, nil
	}
	if code := Run(t.Context(), []string{"rule", "add", "--before=MATCH,DIRECT", rule, "--json"}, nil, &out, &errOut, call, nil); code != 4 || out.Len() != 0 || !strings.Contains(errOut.String(), `"retryable":true`) {
		t.Fatal(code, out.String(), errOut.String())
	}
}

func TestLifecycleProjection(t *testing.T) {
	var out, errOut bytes.Buffer
	const big = json.Number("18446744073709551614")
	call := func(ctx context.Context, op string, p object) (object, error) {
		if op != "stop" || len(p) != 0 {
			t.Fatal(op, p)
		}
		snapshot := object{
			"supervisor":       object{"lifecycle": "stopped", "started_at_unix_ms": big, "uptime_seconds": 12},
			"core":             object{"lifecycle": "stopped", "pid": nil},
			"tun":              object{"requested": true, "capable": false, "effective": false, "reason": "core_unavailable"},
			"traffic":          object{"state": "unavailable", "upload_bytes_per_second": 0, "download_bytes_per_second": 0},
			"connection_count": 1, "connections": []any{object{"host": "private"}},
			"apply_state": "idle", "runtime_generation": big,
			"probe_queue":   object{"active_node_count": 4, "in_flight_count": 0, "queue_depth": 0, "stale_node_count": 1, "overloaded": false, "estimated_full_pass_duration_ms": 0},
			"stream_health": object{"connections": "disconnected", "traffic": "disconnected", "logs": "disconnected"},
		}
		return reply("lifecycle", object{"action": "stop", "changed": false, "status": snapshot}), nil
	}
	code := Run(t.Context(), []string{"stop", "--json"}, nil, &out, &errOut, call, nil)
	var result envelope
	if code != 0 || errOut.Len() != 0 || json.Unmarshal(out.Bytes(), &result) != nil || result.Version != 1 || result.Data["changed"] != false {
		t.Fatal(code, out.String(), errOut.String())
	}
	snapshot := obj(result.Data["status"])
	if strings.Contains(out.String(), "private") || strings.Contains(out.String(), `"pid"`) || snapshot["runtime_generation"] != big.String() || obj(snapshot["probe_queue"])["stale_ratio"] != 0.25 {
		t.Fatal(out.String())
	}
}

func TestProxyPagesAdvanceIndependentlyAndRejectSnapshotChange(t *testing.T) {
	for _, change := range []bool{false, true} {
		var out, errOut bytes.Buffer
		calls := 0
		call := func(ctx context.Context, op string, p object) (object, error) {
			if op != "proxy_list_page" || p["group"] != "Manual" || p["groups_offset"] != calls || p["nodes_offset"] != calls*128 {
				t.Fatal(op, p)
			}
			id := uint64(1 << 63)
			if change {
				id += uint64(calls)
			}
			g := object{"id": "group", "name": "Manual", "proxy_type": "Selector", "selectable": true}
			groups := []any{}
			if calls == 0 {
				groups = append(groups, g)
			}
			nodes := make([]any, []int{128, 1}[calls])
			for i := range nodes {
				nodes[i] = object{"name": fmt.Sprint(i), "member_kind": "missing", "candidate_ids": []any{}, "availability": "unavailable", "selected": false, "freshness": "unavailable", "probe_status": "not_sampled"}
			}
			calls++
			return reply("proxy_page", object{"group": g, "snapshot_id": id, "groups_offset": p["groups_offset"], "nodes_offset": p["nodes_offset"], "groups_total": 1, "nodes_total": 129, "groups": groups, "nodes": nodes}), nil
		}
		code := Run(t.Context(), []string{"proxy", "list", "Manual", "--json"}, nil, &out, &errOut, call, nil)
		if change {
			if code != 3 || out.Len() != 0 || !strings.Contains(errOut.String(), "protocol_mismatch") {
				t.Fatal(code, out.String(), errOut.String())
			}
		} else {
			var result envelope
			if code != 0 || errOut.Len() != 0 || json.Unmarshal(out.Bytes(), &result) != nil || len(array(result.Data["nodes"])) != 129 || result.Data["snapshot_id"] != nil {
				t.Fatal(code, errOut.String())
			}
		}
	}
}

func TestLogGapResumesFromTailHorizon(t *testing.T) {
	var out, errOut bytes.Buffer
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	row := func(seq uint64) object {
		return object{"sequence": seq, "timestamp_unix_ms": 123, "level": "info", "source": "core_api", "message": "one\nline"}
	}
	call := func(ctx context.Context, op string, p object) (object, error) {
		if op != "log_tail" || p["after_sequence"] != uint64(1) {
			t.Fatal(op, p)
		}
		return object{"data": object{"records": []any{row(4)}, "sequence_horizon": uint64(6)}}, nil
	}
	follow := func(ctx context.Context, op string, p object, emit func(object) error) error {
		if op != "follow_logs" {
			t.Fatal(op)
		}
		if p["after_sequence"] != nil {
			if p["after_sequence"] != uint64(6) {
				t.Fatal(p)
			}
			cancel()
			return ctx.Err()
		}
		if err := emit(object{"stream": "heartbeat"}); err != nil {
			return err
		}
		if err := emit(object{"stream": "logs", "item": object{"kind": "record", "record": row(1)}}); err != nil {
			return err
		}
		return emit(object{"stream": "logs", "item": object{"kind": "gap", "after_sequence": 1, "latest_sequence": 6}})
	}
	code := Run(ctx, []string{"logs", "--follow", "--json"}, nil, &out, &errOut, call, follow)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if code != 130 || errOut.Len() != 0 || len(lines) != 2 {
		t.Fatal(code, out.String(), errOut.String())
	}
	for i, line := range lines {
		var result envelope
		if json.Unmarshal([]byte(line), &result) != nil || result.Version != 1 || result.Event == nil || result.Event.Sequence != []uint64{1, 4}[i] || result.Event.Message != "one\nline" {
			t.Fatal(line)
		}
	}
}

func TestFailedRecoveryStopsRetries(t *testing.T) {
	f := responseError(object{"error": object{
		"code": "external_operation_failed", "message": "Apply failed", "retryable": true,
		"details": object{"committed_generation": 4, "recovery": object{"status": "failed"}},
	}})
	if f.Retryable || f.Details["committed_generation"] != "4" || obj(f.Details["recovery"])["status"] != "failed" {
		t.Fatal(f)
	}
}

func TestAmbiguousProvidersAreNotSelectionOptions(t *testing.T) {
	call := func(context.Context, string, object) (object, error) {
		return object{"error": object{"code": "node_ambiguous", "message": "Ambiguous", "retryable": false, "details": object{"candidate_ids": []string{"a", "b"}}}}, nil
	}
	for _, op := range []string{"proxy_select", "latency_show"} {
		_, f := request(t.Context(), call, op, nil)
		if f.Code != "node_ambiguous" || (f.Details["candidate_ids"] == nil) != (op == "proxy_select") {
			t.Fatal(op, f)
		}
	}
}

func TestSubscriptionInputIsPrivate(t *testing.T) {
	const raw = "https://example.test/path?token=private"
	for _, input := range []string{raw + "\r\n", raw + "\n" + raw, raw + strings.Repeat("x", 8192)} {
		var out, errors bytes.Buffer
		called := false
		call := func(_ context.Context, op string, p object) (object, error) {
			called = true
			if op != "preflight_profile_add" || p["subscription_url"] != raw {
				t.Fatal("unexpected request")
			}
			return nil, fmt.Errorf("offline")
		}
		Run(t.Context(), []string{"profile", "add", "--stdin", "--json"}, strings.NewReader(input), &out, &errors, call, nil)
		if called != (input == raw+"\r\n") || out.Len() != 0 || strings.Contains(errors.String(), "private") {
			t.Fatal("subscription input mishandled")
		}
	}
}

func TestConnectionScope(t *testing.T) {
	var out, errs bytes.Buffer
	call := func(context.Context, string, object) (object, error) {
		return reply("status", object{
			"connection_count": 4, "stream_health": object{"connections": "healthy"},
			"connections": []any{
				object{"host": "other.test"},
				object{"host_source": "ip_only", "destination_ip": "fd7a:115c:a1e0::9", "destination_port": "22", "tailscale_name": "nas.team.ts.net"},
				object{"host": "example.com", "rule": "DOMAIN", "private": "secret"},
			},
		}), nil
	}
	code := Run(t.Context(), []string{"connections", "list", "--host", "EXAMPLE.com.", "--json"}, nil, &out, &errs, call, nil)
	if code != 0 || !strings.Contains(out.String(), `"truncated":true`) || !strings.Contains(out.String(), `"rule":"DOMAIN"`) || strings.Contains(out.String(), "other.test") || strings.Contains(out.String(), "secret") {
		t.Fatal(code, out.String(), errs.String())
	}
	for _, host := range []string{"NAS.team.ts.net.", "[fd7a:115c:a1e0:0:0:0:0:9]"} {
		out.Reset()
		code := Run(t.Context(), []string{"connections", "list", "--host", host}, nil, &out, &errs, call, nil)
		if code != 0 || !strings.Contains(out.String(), "nas.team.ts.net ([fd7a:115c:a1e0::9]:22)") || strings.Contains(out.String(), "example.com") {
			t.Fatal(code, out.String(), errs.String())
		}
	}
}

func TestScopedLogs(t *testing.T) {
	var out, errs bytes.Buffer
	call := func(context.Context, string, object) (object, error) {
		rows := []any{}
		for i, m := range []string{"first match", "second MATCH", "unrelated"} {
			rows = append(rows, object{"sequence": i + 1, "timestamp_unix_ms": 123, "level": "info", "source": "core_api", "message": m})
		}
		return object{"data": object{"records": rows, "gap": true}}, nil
	}
	if code := Run(t.Context(), []string{"logs", "--tail", "1", "--filter", "match", "--json"}, nil, &out, &errs, call, nil); code != 0 || strings.Contains(out.String(), "first") || !strings.Contains(out.String(), "second MATCH") || !strings.Contains(out.String(), `"truncated":true`) {
		t.Fatal(out.String(), errs.String())
	}
	out.Reset()
	idle := func(ctx context.Context, _ string, _ object, _ func(object) error) error {
		<-ctx.Done()
		return ctx.Err()
	}
	if code := Run(t.Context(), []string{"logs", "--follow", "--timeout", "10ms", "--json"}, nil, &out, &errs, call, idle); code != 0 || out.Len()+errs.Len() != 0 {
		t.Fatal(code)
	}
}

func TestAgentContract(t *testing.T) {
	for _, topic := range []string{"", "routing", "troubleshooting"} {
		args := []string{"help", "agent", "--json"}
		if topic != "" {
			args = append(args, topic)
		}
		var out, stderr bytes.Buffer
		var e envelope
		if Run(t.Context(), args, nil, &out, &stderr, nil, nil) != 0 || json.Unmarshal(out.Bytes(), &e) != nil || e.Version != 1 {
			t.Fatal(out.String(), stderr.String())
		}
		rows := map[string]object{}
		for _, v := range array(e.Data["commands"]) {
			row := obj(v)
			rows[str(row["command"])] = row
			if topic == "troubleshooting" && row["effect"] != "read" {
				t.Fatal(row)
			}
		}
		if rows["logs stats"]["effect"] != "read" || rows["logs status"]["effect"] != "read" {
			t.Fatal(topic)
		}
		if topic == "" && (rows["logs clear"]["effect"] != "write" || rows["logs config"]["effect"] != "write") {
			t.Fatal(rows)
		}
		if rows["doctor"] == nil || rows["route explain"] == nil {
			t.Fatal(topic)
		}
		if topic != "troubleshooting" && (rows["rule add"]["effect"] != "preview" || rows["apply"]["effect"] != "apply" || !strings.Contains(str(rows["proxy select"]["usage"]), "--expected-generation")) {
			t.Fatal(topic)
		}
		if topic == "" {
			for _, c := range commands {
				if c.operation != "" && rows[c.path] == nil {
					t.Fatal(c.path)
				}
			}
		}
	}
}

func TestArchivedLogWindow(t *testing.T) {
	args := []string{"logs", "--since", "2026-12-21 14:00", "--until", "2026-12-21 14:01", "--level", "warning", "--filter", "EXAMPLE", "--offset", "90000", "--json"}
	var out, errs bytes.Buffer
	call := func(ctx context.Context, op string, p object) (object, error) {
		if op != "log_history" || p["until"].(int64)-p["since"].(int64) != 60000 || p["level"] != "warn" || p["filter"] != "example" || p["offset"] != 90000 {
			t.Fatal(op, p)
		}
		return reply(op, object{"enabled": true, "minimum": "info", "days": 7, "max_mb": 500, "gap": true, "gap_reasons": []any{"missing_day"}, "next_offset": 90001, "truncated": true, "records": []any{object{"timestamp_unix_ms": p["since"], "level": "warn", "message": "example", "source": "core_api", "private": "hidden"}}}), nil
	}
	if code := Run(t.Context(), args, nil, &out, &errs, call, nil); code != 0 || !strings.Contains(out.String(), `"next_offset":90001`) || !strings.Contains(out.String(), "missing_day") || strings.Contains(out.String(), "hidden") {
		t.Fatal(code, out.String(), errs.String())
	}
	for _, args := range [][]string{{"logs", "--follow", "--since", "1h"}, {"logs", "--since", "1h", "--until", "2h"}, {"logs", "config", "--days", "0"}, {"logs", "clear", "--filter", "example"}} {
		if _, usage := parse(args); usage == "" {
			t.Fatal(args)
		}
	}
}
