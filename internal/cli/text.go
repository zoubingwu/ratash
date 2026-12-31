package cli

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"net"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/zoubingwu/ratash/internal/doctor"
)

func control(r rune) bool {
	return unicode.IsControl(r) || r == 0x61c || r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}

func safe(s string) string {
	if strings.IndexFunc(s, control) < 0 {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if control(r) {
				fmt.Fprintf(&b, "\\u{%x}", r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

func text(v any) string {
	if v == nil {
		return "none"
	}
	if s, ok := v.(string); ok {
		return safe(s)
	}
	return safe(fmt.Sprint(v))
}

func yes(v any) string {
	if v == true {
		return "yes"
	}
	return "no"
}

func marker(v any) string {
	if v == true {
		return "*"
	}
	return "-"
}

func delay(v any) string {
	if v == nil {
		return "none"
	}
	return text(v) + "ms"
}

func label(v any) string {
	if v == nil {
		return "none"
	}
	m := obj(v)
	return text(m["name"]) + " (" + text(m["id"]) + ")"
}

func joined(values any) string {
	a := array(values)
	if len(a) == 0 {
		return "none"
	}
	out := make([]string, len(a))
	for i, v := range a {
		out[i] = text(v)
	}
	return strings.Join(out, ", ")
}

type printer struct{ *bufio.Writer }

func (p printer) line(format string, args ...any) { fmt.Fprintf(p, format+"\n", args...) }

func (p printer) status(m object) {
	sup := obj(m["supervisor"])
	p.line("Supervisor: %s", text(sup["lifecycle"]))
	p.line("Health Reasons: %s", joined(sup["health_reasons"]))
	p.line("Core: %s", text(obj(m["core"])["lifecycle"]))
	p.line("Uptime: %ss", text(sup["uptime_seconds"]))
}

func (p printer) recovery(m object) {
	p.line("Recovery: %s", text(m["status"]))
	if m["restored_generation"] != nil {
		p.line("Restored Generation: %s", text(m["restored_generation"]))
	}
	if m["message"] != nil {
		p.line("Recovery Message: %s", text(m["message"]))
	}
}

func (p printer) apply(m object) {
	if m == nil {
		return
	}
	p.line("Runtime Apply: %s", text(m["status"]))
	p.generations(m)
}

func (p printer) generations(m object) {
	p.line("Candidate Generation: %s", text(m["candidate_generation"]))
	p.line("Committed Generation: %s", text(m["committed_generation"]))
	p.recovery(obj(m["recovery"]))
}

func (p printer) latency(m object) {
	p.line("- %s (%s) delay=%s sampled_at=%s freshness=%s probe=%s generation=%s",
		text(m["node_name"]), text(m["node_id"]), delay(m["delay_ms"]), text(m["sampled_at_unix_ms"]), text(m["freshness"]), text(m["probe_status"]), text(m["probe_generation"]))
}

func trafficSize(n uint64) string {
	v := float64(n)
	for _, unit := range [...]string{"B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"} {
		if v < 1024 {
			return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64) + " " + unit
		}
		v /= 1024
	}
	return fmt.Sprintf("%d B", n)
}

func (p printer) profiles(m object) {
	rows := array(m["profiles"])
	p.line("Profiles: %d", len(rows))
	for _, v := range rows {
		profile := obj(v)
		p.line("%s %s", marker(profile["active"]), label(v))
		p.line("  Subscription URL: %s", text(profile["subscription_url"]))
		if total, ok := unsigned(profile["total_bytes"]); ok {
			if left, ok := unsigned(profile["remaining_bytes"]); ok {
				p.line("  Traffic: %s of %s remaining", trafficSize(left), trafficSize(total))
			} else {
				p.line("  Traffic limit: %s", trafficSize(total))
			}
		}
		if ms, err := strconv.ParseInt(str(profile["expires_at_unix_ms"]), 10, 64); err == nil {
			p.line("  Expires: %s", time.UnixMilli(ms).Format(time.RFC3339))
		}
		p.line("  Refresh: %s", text(profile["refresh_state"]))
		p.line("  Last Success: %s", text(profile["last_success_at_unix_ms"]))
		p.line("  Next Refresh: %s", text(profile["next_refresh_at_unix_ms"]))
		if last := obj(profile["last_error"]); last != nil {
			p.line("  Last Error: %s: %s", text(last["stage"]), text(last["message"]))
		}
	}
}

func (p printer) proxies(m object) {
	g := obj(m["group"])
	p.line("Proxy Group: %s", text(g["name"]))
	p.line("Type: %s", text(g["proxy_type"]))
	p.line("Selectable: %s", yes(g["selectable"]))
	p.line("Selected Node: %s", label(g["selected_node"]))
	rows := array(m["nodes"])
	p.line("Nodes: %d", len(rows))
	for _, v := range rows {
		n := obj(v)
		typ := n["proxy_type"]
		if typ == nil {
			typ = "unknown"
		}
		p.line("%s %s type=%s member=%s availability=%s selectable=%s delay=%s freshness=%s probe=%s",
			marker(n["selected"]), label(v), text(typ), text(n["member_kind"]), text(n["availability"]), yes(n["selectable"]), delay(n["delay_ms"]), text(n["freshness"]), text(n["probe_status"]))
		if src := obj(n["source"]); src != nil {
			name := text(src["kind"])
			if name == "provider" {
				name += ":" + text(src["provider_name"])
			}
			p.line("  Source: %s", name)
		}
		if ids := array(n["candidate_ids"]); len(ids) > 0 {
			p.line("  Candidate IDs:")
			for _, id := range ids {
				p.line("  - %s", text(id))
			}
		}
	}
}

func (p printer) rules(m object) {
	p.line("Initialized: %s", yes(m["initialized"]))
	p.line("Revision: %s", text(m["revision"]))
	rows := array(m["rules"])
	p.line("Rules: %d", len(rows))
	for _, v := range rows {
		r := obj(v)
		p.line("- %s: %s", text(r["index"]), text(r["rule_string"]))
		p.line("  Type: %s | Policy Target: %s | Validation: %s", text(r["rule_type"]), text(r["policy_target"]), text(r["policy_target_validation"]))
		if r["payload"] != nil {
			p.line("  Payload: %s", text(r["payload"]))
		}
		if len(array(r["params"])) > 0 {
			p.line("  Params: %s", joined(r["params"]))
		}
	}
}

func connectionDestination(row object) string {
	host, addr := str(row["host"]), str(row["destination_ip"])
	if peer := str(row["tailscale_name"]); peer != "" && str(row["host_source"]) == "ip_only" {
		host = peer
	}
	if addr == "" || host == addr {
		addr, host = host, ""
	}
	if addr == "" {
		return "unknown"
	}
	if port := str(row["destination_port"]); port != "" {
		addr = net.JoinHostPort(addr, port)
	}
	if host != "" {
		return safe(host + " (" + addr + ")")
	}
	return safe(addr)
}

func connectionRule(row object) string {
	return strings.TrimSpace(text(row["rule"]) + " " + safe(str(row["rule_payload"])))
}

func nameSource(row object) string {
	source := str(row["host_source"])
	peer := str(row["tailscale_name"])
	switch source {
	case "":
		return ""
	case "fake_ip":
		source = "Fake-IP"
	case "ip_only":
		source = "IP only"
		if peer != "" {
			source, peer = "Tailscale", ""
		}
	case "dns_mapping":
		source = "DNS mapping"
	}
	detail := " | Name source: " + safe(source)
	if sniffed := str(row["sniffed_host"]); sniffed != "" {
		detail += " | Sniffed: " + safe(sniffed)
	}
	if peer != "" {
		detail += " | Tailscale: " + safe(peer)
	}
	if process := str(row["process"]); process != "" {
		detail += " | Process: " + safe(process)
	}
	return detail
}

func human(w io.Writer, kind string, m object) error {
	p := printer{bufio.NewWriter(w)}
	if generation := m["runtime_generation"]; generation != nil {
		p.line("Runtime Generation: %s", text(generation))
	}
	if m["matched"] != nil {
		p.line("Matches: %s of %s | Offset: %s | Truncated: %s", text(m["matched"]), text(m["total"]), text(m["offset"]), yes(m["truncated"]))
	}
	if kind == "preflight" {
		p.line("Preview only. No change applied.")
	}
	p.checks(m)
	switch kind {
	case "log_history", "log_status", "log_stats", "log_clear", "log_config":
		p.history(kind, m)
	case "logs":
		if m["truncated"] == true {
			p.line("Recent logs truncated | gap %s | dropped %s", yes(m["gap"]), text(m["dropped_total"]))
		}
		for _, r := range m["records"].([]logRecord) {
			p.line("%d %-5s %-8s %s", r.Timestamp, strings.ToUpper(r.Level), r.Source, singleLine(r.Message))
		}
	case "route":
		p.line("%s: %s | stream=%s | truncated=%s", text(m["host"]), text(m["evidence"]), text(m["stream_health"]), yes(m["truncated"]))
		for _, v := range array(m["observations"]) {
			r := obj(v)
			detail := nameSource(r)
			if r["sniffed_host"] != nil {
				detail = " | Destination: " + text(r["host"]) + detail
			}
			p.line("Observed: %s | %s%s", connectionRule(r), joined(r["chains"]), detail)
			if local := obj(r["local_rule"]); local != nil {
				p.line("Local rule %s: %s", text(local["index"]), text(local["rule_string"]))
			}
		}
		for _, v := range array(m["static_candidates"]) {
			r := obj(v)
			p.line("Candidate %s: %s", text(r["index"]), text(r["rule_string"]))
		}
	case "connections":
		p.line("Connection stream: %s | Truncated: %s", text(m["stream_health"]), yes(m["truncated"]))
		for _, v := range array(m["connections"]) {
			r := obj(v)
			p.line("%s %s | %s | %s%s", text(r["network"]), connectionDestination(r),
				connectionRule(r), joined(r["chains"]), nameSource(r))
		}
	case "doctor":
		p.status(m)
		p.line("TUN reported effective: %s", yes(obj(m["tun"])["effective"]))
		if names := obj(m["connection_names"]); names != nil {
			p.line("Connections sampled: %s of %s | Named: %s (Fake-IP: %s, sniffed: %s) | IP only: %s | Unknown: %s",
				text(names["sampled"]), text(names["total"]), text(names["named"]), text(names["fake_ip"]),
				text(names["sniffed"]), text(names["ip_only"]), text(names["unknown"]))
		}
		if report, ok := m["network"].(doctor.Report); ok {
			p.network(report)
		}
		p.line("Healthy: %s", yes(m["healthy"]))
		p.line("Issues: %s", joined(m["issues"]))
		p.recovery(obj(obj(m["runtime_apply"])["recovery"]))
	case "status":
		p.status(m)
	case "lifecycle":
		p.line("Action: %s", text(m["action"]))
		p.line("Changed: %s", yes(m["changed"]))
		p.status(obj(m["status"]))
	case "profiles":
		p.profiles(m)
	case "profile_mutation":
		p.line("Profile %s: %s", text(m["action"]), label(m["profile"]))
		p.line("Subscription URL: %s", text(obj(m["profile"])["subscription_url"]))
		p.apply(obj(m["runtime_apply"]))
	case "groups":
		for _, row := range array(m["groups"]) {
			g := obj(row)
			p.line("%s | %s | selected=%s", label(row), text(g["proxy_type"]), label(g["selected_node"]))
		}
	case "proxies":
		p.proxies(m)
	case "proxy_selection":
		p.line("Proxy Group: %s", text(m["group"]))
		p.line("Selected Node: %s", label(m["selected_node"]))
		p.line("Previous Node: %s", label(m["previous_node"]))
		p.line("Persisted: %s", yes(m["persisted"]))
		p.recovery(obj(m["recovery"]))
	case "probe":
		p.line("Delay Probes: %s completed of %s, %s failed", text(m["completed"]), text(m["requested"]), text(m["failed"]))
		if m["timed_out"] == true {
			p.line("Deadline reached. Remaining probes are still scheduled.")
		}
		if m["sample"] != nil {
			p.latency(obj(m["sample"]))
		}
	case "latencies":
		rows := array(m["samples"])
		p.line("Latency Samples: %d", len(rows))
		for _, v := range rows {
			p.latency(obj(v))
		}
	case "latency":
		p.latency(obj(m["sample"]))
	case "rules":
		p.rules(m)
	case "configuration", "configuration_mutation":
		if m["base"] != nil {
			p.line("Base: %s", label(m["base"]))
			p.line("Local YAML: %s", text(m["local_path"]))
			p.line("Generation: %s", text(m["runtime_generation"]))
		}
		p.settings(m)
		if m["runtime_apply"] != nil {
			p.apply(obj(m["runtime_apply"]))
		}
	case "preflight":
		if m["selected_node"] != nil {
			p.line("Group %s: %s -> %s", text(m["group"]), label(m["previous_node"]), label(m["selected_node"]))
		} else if m["sections"] != nil {
			p.settings(m)
		} else if m["profile"] != nil {
			p.line("Profile %s: %s", text(m["action"]), label(m["profile"]))
			if m["start_core"] == true {
				p.line("Applying starts the Core and enables TUN.")
			}
		} else {
			p.line("Rule %s: %s", text(m["action"]), text(m["changed_rule"]))
			if m["previous_rule"] != nil {
				p.line("Previous Rule: %s", text(m["previous_rule"]))
			}
			p.line("Position: %s -> %s", text(m["previous_position"]), text(m["resulting_position"]))
		}
		if m["possible_shadow"] != nil {
			p.line("Check for rule overlap with %s. The Policy Target may allow fallthrough.", text(m["possible_shadow"]))
		}
		if m["changed"] == false {
			p.line("Already up to date.")
		}
		if m["restart_core"] == true {
			p.line("Applying restarts the Core and can interrupt traffic.")
		}
		if m["preflight_id"] != nil {
			p.line("To commit within five minutes, run ratash apply %s", text(m["preflight_id"]))
		}
	case "rule_mutation":
		p.line("Rule %s: %s", text(m["action"]), text(m["changed_rule"]))
		if m["previous_rule"] != nil {
			p.line("Previous Rule: %s", text(m["previous_rule"]))
		}
		p.line("Resulting Position: %s", text(m["resulting_position"]))
		p.apply(obj(m["runtime_apply"]))
	}
	return p.Flush()
}

func humanError(w io.Writer, f *failure) error {
	p := printer{bufio.NewWriter(w)}
	p.line("%s", safe(f.Message))
	d := f.Details
	switch {
	case d["stage"] == "connectivity":
		p.checks(d)
	case d["conflicting_rule"] != nil:
		p.line("Conflict at %s: %s", text(d["conflicting_position"]), text(d["conflicting_rule"]))
	case d["candidates"] != nil:
		name := map[string]string{"profile": "Profile", "proxy_group": "Proxy Group", "node": "Node", "rule": "Rule"}[str(d["selector"])]
		p.line("%s candidates:", name)
		for _, v := range array(d["candidates"]) {
			p.line("- %s", label(v))
		}
	case d["candidate_ids"] != nil:
		p.line("Candidate profile IDs:")
		for _, id := range array(d["candidate_ids"]) {
			p.line("- %s", text(id))
		}
	case d["stage"] != nil:
		p.line("Runtime Apply Stage: %s", text(d["stage"]))
		p.generations(d)
	case d["lifecycle_stage"] != nil:
		p.line("Lifecycle Stage: %s", text(d["lifecycle_stage"]))
		p.line("Failure Category: %s", text(d["failure_category"]))
	}
	return p.Flush()
}

func (p printer) checks(m object) {
	var warnings int
	for _, item := range array(m["checks"]) {
		check := obj(item)
		label := text(check["host"])
		if check["required"] == true {
			label += " (required)"
		} else if check["required"] == false && check["passed"] == false {
			warnings++
		}
		reason := text(check["reason"])
		if stage := check["failure_stage"]; stage != nil {
			reason += " stage=" + text(stage)
		}
		p.line("%s passed=%s http=%s elapsed=%sms reason=%s", label, yes(check["passed"]), text(check["http_status"]), text(check["elapsed_ms"]), reason)
	}
	if warnings > 0 && m["failure_category"] == nil {
		p.line("Warning: advisory HTTPS checks failed for %d of %d hosts. Review the affected routes.", warnings, len(array(m["checks"])))
	}
}

func (p printer) settings(m object) {
	for _, section := range array(m["sections"]) {
		s := obj(section)
		p.line("%s", text(s["title"]))
		for _, row := range array(s["rows"]) {
			p.line("  %s: %s", text(obj(row)["label"]), text(obj(row)["value"]))
		}
	}
}

func (p printer) network(r doctor.Report) {
	p.line("Sampled routing: %s", r.Routing)
	if s := r.Core; s != nil {
		p.line("Ratash TUN: %s | IPv6: %s | TUN IPv6: %s | DNS IPv6: %s", safe(s.Device), yes(s.IPv6), yes(s.TUNIPv6), yes(s.DNSIPv6))
	}
	if dns := r.DNS; dns.TailscaleVPN != "" && (dns.TailscaleVPN != "not_detected" || dns.TailscaleResolver != "none") {
		p.line("Tailscale VPN: %s | Tailscale DNS candidate: %s", strings.ReplaceAll(dns.TailscaleVPN, "_", " "), dns.TailscaleResolver)
	}
	if r.DNS.ResolverScope != "" {
		p.line("DNS resolver scope: %s", r.DNS.ResolverScope)
	}
	if r.Host != "" {
		p.line("Host: %s | Fake-IP answers: %s", safe(r.Host), strings.ReplaceAll(r.DNS.FakeIP, "_", " "))
	}
	if r.DNSError != "" {
		p.line("System DNS: %s", r.DNSError)
	}
	outcome := func(resp *doctor.Response) string {
		if resp.Error != "" {
			return resp.Error
		}
		return fmt.Sprintf("HTTP %d", resp.Status)
	}
	for _, path := range r.Paths {
		detail := ""
		if path.HTTPS != nil {
			detail = " | HTTPS: " + outcome(path.HTTPS)
		}
		if path.FakeIP {
			detail += " | Fake-IP"
		}
		device := path.Interface
		if device == "" {
			device = "unknown"
		}
		p.line("%s %s via %s (%s)%s", path.Kind, path.Address, safe(device), path.Capture, detail)
	}
	if r.Proxy != nil {
		p.line("Proxy %s 127.0.0.1:%d | HTTPS: %s", safe(r.Core.Proxy), r.Core.Port, outcome(r.Proxy))
	}
	for _, note := range r.Findings {
		p.line("%s", note)
	}
}
