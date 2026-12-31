package cli

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/zoubingwu/ratash/internal/state"
)

func obj(v any) object { m, _ := v.(object); return m }

func str(v any) string { s, _ := v.(string); return s }

func array(v any) []any {
	if ss, ok := v.([]string); ok {
		a := make([]any, len(ss))
		for i, s := range ss {
			a[i] = s
		}
		return a
	}
	a, _ := v.([]any)
	return a
}

func unsigned(v any) (uint64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, e := strconv.ParseUint(string(n), 10, 64)
		return i, e == nil
	case uint64:
		return n, true
	case int:
		return uint64(n), n >= 0
	case int64:
		return uint64(n), n >= 0
	}
	return 0, false
}

func isUint(v any) bool { _, ok := unsigned(v); return ok }

func count(v any) int {
	if n, ok := unsigned(v); ok && n <= 1<<31-1 {
		return int(n)
	}
	return -1
}

// Only expose public V1 fields. IPC uses integer counters, while the CLI
// represents generations, revisions and timestamps as exact decimal strings.
func fields(m object, names ...string) {
	for k, v := range m {
		switch {
		case v == nil || !slices.Contains(names, k):
			delete(m, k)
		case k == "revision" || strings.HasSuffix(k, "_generation") || strings.HasSuffix(k, "_unix_ms"):
			m[k] = fmt.Sprint(v)
		}
	}
}

func identity(v any) bool {
	if v == nil {
		return true
	}
	m := obj(v)
	fields(m, "id", "name")
	return str(m["id"]) != "" && str(m["name"]) != ""
}

func group(m object) bool {
	fields(m, "id", "name", "proxy_type", "selectable", "selected_node", "source_name", "current_member")
	return str(m["id"]) != "" && str(m["name"]) != "" && identity(m["selected_node"])
}

func profile(m object) bool {
	fields(m, "id", "name", "subscription_url", "active", "refresh_state", "last_success_at_unix_ms", "next_refresh_at_unix_ms", "last_error",
		"total_bytes", "remaining_bytes", "expires_at_unix_ms")
	url := str(m["subscription_url"])
	if !state.ValidURL(url) {
		return false
	}
	m["subscription_url"] = state.Redact(url)
	fields(obj(m["last_error"]), "stage", "message")
	return str(m["id"]) != "" && str(m["name"]) != ""
}

func recovery(m object) bool {
	fields(m, "status", "restored_generation", "message")
	return str(m["status"]) != ""
}

func runtimeApply(m object) bool {
	fields(m, "status", "candidate_generation", "committed_generation", "recovery")
	return str(m["status"]) != "" && recovery(obj(m["recovery"]))
}

func latency(m object) bool {
	fields(m, "node_id", "node_name", "delay_ms", "sampled_at_unix_ms", "freshness", "probe_status", "probe_generation")
	return str(m["node_id"]) != "" && str(m["node_name"]) != ""
}

func status(m object) bool {
	if m == nil {
		return false
	}
	fields(m, "supervisor", "core", "tun", "active_profile", "primary_proxy_group", "selected_node", "latency", "traffic", "connection_count", "upload_total_bytes", "download_total_bytes", "memory_bytes", "runtime_generation", "apply_state", "runtime_apply", "selection_restore_pending", "probe_queue", "stream_health")
	sup, core := obj(m["supervisor"]), obj(m["core"])
	if str(sup["lifecycle"]) == "" || str(core["lifecycle"]) == "" || !identity(m["active_profile"]) || !identity(m["selected_node"]) {
		return false
	}
	fields(sup, "lifecycle", "started_at_unix_ms", "uptime_seconds", "health_reasons")
	fields(core, "lifecycle", "pid", "instance_generation", "restart")
	fields(obj(m["tun"]), "requested", "capable", "effective", "reason")
	fields(obj(m["latency"]), "node_id", "delay_ms", "sampled_at_unix_ms", "state", "probe_generation")
	fields(obj(m["traffic"]), "upload_bytes_per_second", "download_bytes_per_second", "sampled_at_unix_ms", "state")
	fields(obj(m["stream_health"]), "traffic", "connections", "logs")

	// Older V1 replies predate restart diagnostics and the full apply snapshot.
	if sup["health_reasons"] == nil {
		sup["health_reasons"] = []any{}
	}
	if core["restart"] == nil {
		core["restart"] = object{"pending": false, "attempts": 0}
	}
	fields(obj(core["restart"]), "pending", "attempts", "backoff_ms", "diagnostic")
	if m["selection_restore_pending"] == nil {
		m["selection_restore_pending"] = false
	}
	for _, k := range []string{"upload_total_bytes", "download_total_bytes"} {
		if m[k] == nil {
			m[k] = 0
		}
	}
	if m["runtime_apply"] == nil {
		m["runtime_apply"] = object{"phase": m["apply_state"], "committed_generation": m["runtime_generation"], "recovery": object{"status": "not_required"}}
	}
	apply := obj(m["runtime_apply"])
	fields(apply, "phase", "candidate_generation", "committed_generation", "recovery")
	if str(apply["phase"]) == "" || !recovery(obj(apply["recovery"])) {
		return false
	}
	if m["probe_queue"] == nil {
		m["probe_queue"] = object{"active_node_count": 0, "queue_depth": 0, "in_flight_count": 0, "overloaded": false, "estimated_full_pass_duration_ms": 0, "stale_node_count": 0}
	}
	queue := obj(m["probe_queue"])
	active, stale := count(queue["active_node_count"]), count(queue["stale_node_count"])
	waiting, running := count(queue["queue_depth"]), count(queue["in_flight_count"])
	if active < 0 || stale < 0 || stale > active || waiting < 0 || running < 0 ||
		waiting+running > active || (queue["oldest_due_age_ms"] != nil) != (waiting > 0) {
		return false
	}
	fields(queue, "active_node_count", "queue_depth", "in_flight_count", "overloaded", "oldest_due_age_ms", "estimated_full_pass_duration_ms")
	queue["stale_ratio"] = float64(stale) / float64(max(active, 1))
	return true
}

// project consumes the private response, so neither text nor JSON can expose
// connection records, subscription credentials or internal pagination state.
func project(kind string, m object) bool {
	checkFields(m)
	switch kind {
	case "lifecycle":
		fields(m, "action", "changed", "status")
		_, ok := m["changed"].(bool)
		return ok && str(m["action"]) != "" && status(obj(m["status"]))
	case "log_history", "log_status", "log_stats", "log_clear", "log_config":
		return historyView(kind, m)
	case "logs":
		fields(m, "records", "dropped_total", "gap", "sequence_horizon", "truncated", "earliest_unix_ms", "latest_unix_ms")
		_, ok := m["records"].([]logRecord)
		return ok
	case "route":
		fields(m, "host", "evidence", "runtime_generation", "revision", "stream_health", "observed_at_unix_ms", "observations", "static_candidates", "truncated")
		if str(m["host"]) == "" || array(m["observations"]) == nil || array(m["static_candidates"]) == nil {
			return false
		}
		for _, v := range array(m["observations"]) {
			row := obj(v)
			fields(row, "id", "network", "host", "host_source", "sniffed_host", "destination_port",
				"rule", "rule_payload", "chains", "local_rule")
			fields(obj(row["local_rule"]), "index", "rule_string", "policy_target")
		}
		for _, v := range array(m["static_candidates"]) {
			fields(obj(v), "index", "rule_string", "policy_target")
		}
		return m["evidence"] == "observed" || m["evidence"] == "unknown"
	case "connections":
		fields(m, "connections", "connection_count", "truncated", "runtime_generation", "stream_health")
		return array(m["connections"]) != nil
	case "doctor":
		_, ok := m["healthy"].(bool)
		return ok
	case "status":
		return status(m)
	case "profiles":
		fields(m, "profiles")
		for _, row := range array(m["profiles"]) {
			if !profile(obj(row)) {
				return false
			}
		}
		return array(m["profiles"]) != nil
	case "profile_mutation":
		fields(m, "action", "profile", "runtime_apply", "checks")
		return str(m["action"]) != "" && profile(obj(m["profile"])) && (m["runtime_apply"] == nil || runtimeApply(obj(m["runtime_apply"])))
	case "proxies", "groups":
		fields(m, "runtime_generation", "group", "groups", "nodes")
		for _, row := range array(m["groups"]) {
			if !group(obj(row)) {
				return false
			}
		}
		if kind == "groups" {
			delete(m, "group")
			delete(m, "nodes")
			return array(m["groups"]) != nil
		}
		for _, row := range array(m["nodes"]) {
			n := obj(row)
			fields(n, "id", "name", "member_kind", "source", "candidate_ids", "proxy_type", "availability", "selected", "delay_ms", "sampled_at_unix_ms", "freshness", "probe_status")
			fields(obj(n["source"]), "kind", "provider_name")
			n["selectable"] = obj(m["group"])["selectable"] == true && n["availability"] == "available" && str(n["id"]) != ""
			if n["member_kind"] == "ambiguous" {
				delete(n, "candidate_ids")
			}
			if str(n["name"]) == "" || str(n["member_kind"]) == "" {
				return false
			}
		}
		return group(obj(m["group"])) && array(m["nodes"]) != nil && array(m["groups"]) != nil
	case "proxy_selection":
		fields(m, "group_id", "group", "previous_node", "selected_node", "persisted", "recovery", "checks")
		return m["selected_node"] != nil && identity(m["selected_node"]) && identity(m["previous_node"]) && recovery(obj(m["recovery"]))
	case "probe":
		fields(m, "runtime_generation", "probe_generation", "requested", "completed", "failed", "timed_out", "sample")
		return count(m["requested"]) > 0 && (m["sample"] == nil || latency(obj(m["sample"])))
	case "latencies":
		fields(m, "samples")
		samples := array(m["samples"])
		if samples == nil || len(samples) > 10000 {
			return false
		}
		for _, row := range samples {
			if !latency(obj(row)) {
				return false
			}
		}
		return true
	case "latency":
		fields(m, "sample")
		return latency(obj(m["sample"]))
	case "rules":
		fields(m, "mode", "runtime_generation", "initialized", "revision", "rules")
		initialized, ok := m["initialized"].(bool)
		entries := array(m["rules"])
		if !ok || entries == nil || initialized != (m["revision"] != nil) || !initialized && len(entries) != 0 {
			return false
		}
		for i, row := range entries {
			r := obj(row)
			fields(r, "index", "rule_string", "rule_type", "payload", "policy_target", "params", "policy_target_validation")
			if count(r["index"]) != i || str(r["rule_string"]) == "" {
				return false
			}
		}
		return true
	case "configuration", "configuration_mutation":
		fields(m, "runtime_generation", "local_path", "sections", "base", "action", "runtime_apply", "checks")
		return identity(m["base"]) && settings(m) && (kind == "configuration" || runtimeApply(obj(m["runtime_apply"])))
	case "preflight":
		fields(m, "sections", "checks", "group", "group_id", "previous_node", "selected_node", "profile", "start_core", "operation", "changed", "restart_core", "preflight_id", "expires_at_unix_ms", "runtime_generation", "action", "changed_rule", "previous_rule", "previous_position", "resulting_position", "possible_shadow")
		_, ok := m["changed"].(bool)
		if m["operation"] == "config_import" {
			return ok && settings(m)
		}
		if m["selected_node"] != nil {
			return ok && str(m["group_id"]) != "" && identity(m["selected_node"]) && identity(m["previous_node"])
		}
		return ok && str(m["operation"]) != "" && (str(m["changed_rule"]) != "" || profile(obj(m["profile"])))
	case "rule_mutation":
		fields(m, "action", "changed_rule", "previous_rule", "resulting_position", "runtime_apply", "checks")
		return str(m["action"]) != "" && str(m["changed_rule"]) != "" && runtimeApply(obj(m["runtime_apply"]))
	}
	return false
}

func checkFields(m object) {
	for _, v := range array(m["checks"]) {
		fields(obj(v), "host", "passed", "required", "http_status", "elapsed_ms", "failure_stage", "reason")
	}
}

func errorDetails(d object) object {
	checkFields(d)
	if ids := d["application_candidate_ids"]; ids != nil {
		d["candidate_ids"] = ids
	}
	fields(d, "checks", "conflicting_rule", "conflicting_position", "candidate_ids", "selector", "candidates", "stage", "candidate_generation", "committed_generation", "recovery", "lifecycle_stage", "failure_category")
	if candidates := array(d["candidates"]); candidates != nil {
		ids := make([]any, 0, len(candidates))
		for _, v := range candidates {
			if !identity(v) || v == nil {
				return nil
			}
			ids = append(ids, obj(v)["id"])
		}
		if d["candidate_ids"] == nil {
			d["candidate_ids"] = ids
		}
	}
	if d["recovery"] != nil {
		if !recovery(obj(d["recovery"])) {
			return nil
		}
		// The error contract preserves null generation values.
		for _, key := range []string{"candidate_generation", "committed_generation"} {
			if _, ok := d[key]; !ok {
				d[key] = nil
			}
		}
	}
	return d
}

func settings(m object) bool {
	for _, section := range array(m["sections"]) {
		s := obj(section)
		fields(s, "title", "rows")
		if str(s["title"]) == "" || array(s["rows"]) == nil {
			return false
		}
		for _, v := range array(s["rows"]) {
			fields(obj(v), "label", "value")
		}
	}
	return len(array(m["sections"])) > 0
}
