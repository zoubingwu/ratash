package cli

import (
	"context"
	"encoding/json"

	"github.com/zoubingwu/ratash/internal/doctor"
)

func diagnose(ctx context.Context, call callFunc, m object, host string) (object, *failure) {
	names := obj(m["connection_names"])
	var settings *doctor.Settings
	if network := obj(m["network"]); network != nil {
		raw, err := json.Marshal(network)
		if err != nil || json.Unmarshal(raw, &settings) != nil {
			return nil, protocol("Invalid network settings")
		}
	}
	if !status(m) {
		return nil, protocol("The Supervisor status is invalid")
	}
	sup, core, tun := obj(m["supervisor"]), obj(m["core"]), obj(m["tun"])
	apply, streams := obj(m["runtime_apply"]), obj(m["stream_health"])
	queue := obj(m["probe_queue"])
	issues := []string{}
	if sup["lifecycle"] != "ready" {
		issues = append(issues, "supervisor_not_ready")
	}
	if core["lifecycle"] == "unconfigured" {
		issues = append(issues, "no_active_profile")
	} else {
		if core["lifecycle"] != "ready" {
			issues = append(issues, "core_not_ready")
		}
		if tun["effective"] != true {
			issues = append(issues, "tun_not_effective")
		}
		for _, key := range []string{"connections", "traffic", "logs"} {
			if streams[key] != "healthy" {
				issues = append(issues, key+"_stream_unhealthy")
			}
		}
	}
	if tun != nil && settings != nil && !settings.TUN {
		tun["effective"], tun["reason"] = false, "tun_disabled"
	}
	if obj(apply["recovery"])["status"] == "failed" {
		issues = append(issues, "recovery_failed")
	}
	if queue["overloaded"] == true {
		issues = append(issues, "probe_queue_overloaded")
	}
	if m["selection_restore_pending"] == true {
		issues = append(issues, "selection_restore_pending")
	}
	fields(m, "supervisor", "core", "tun", "active_profile", "runtime_generation", "runtime_apply", "stream_health", "probe_queue", "selection_restore_pending")
	if names != nil && streams["connections"] == "healthy" {
		fields(names, "sampled", "total", "truncated", "named", "ip_only", "unknown", "sniffed", "fake_ip", "observed_at_unix_ms")
		m["connection_names"] = names
	}
	if host != "" || core["lifecycle"] == "ready" {
		report := doctor.Inspect(ctx, settings, host)
		if host != "" {
			// A restart during the probes invalidates both TUN ownership
			// and the identity of the loopback listener.
			result, f := request(ctx, call, "get_status", object{})
			if f != nil {
				return nil, f
			}
			after := obj(result["data"])
			if result["output"] != "status" || !status(after) {
				return nil, protocol("Invalid status after network probes")
			}
			if m["runtime_generation"] != after["runtime_generation"] ||
				core["instance_generation"] != obj(after["core"])["instance_generation"] ||
				core["lifecycle"] != obj(after["core"])["lifecycle"] ||
				sup["started_at_unix_ms"] != obj(after["supervisor"])["started_at_unix_ms"] {
				return nil, &failure{Code: "operation_unavailable", Message: "Runtime changed during network probes. Run doctor again.", Retryable: true}
			}
		}
		m["network"] = report
		issues = append(issues, report.Issues...)
	}
	m["healthy"] = len(issues) == 0
	m["issues"] = issues
	return m, nil
}
