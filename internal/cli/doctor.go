package cli

// Use one snapshot and never start the Supervisor to diagnose a connection.
func diagnose(m object) (object, *failure) {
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
	m["healthy"] = len(issues) == 0
	m["issues"] = issues
	return m, nil
}
