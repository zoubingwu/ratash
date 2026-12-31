package cli

import (
	"fmt"
	"strings"

	"github.com/zoubingwu/ratash"
	"github.com/zoubingwu/ratash/internal/mihomo"
)

const previewHelp = "Preview only. Built-in HTTPS checks are advisory. Use --check-host to require a host.\nReview the result before running ratash apply <PREFLIGHT_ID>."

const agentUsage = "ratash help agent [routing|troubleshooting] [--json]"

func (in invocation) agentHelp(args []string) (invocation, string) {
	var topic string
	for _, a := range args {
		switch a {
		case "-h", "--help":
			in.help = "Usage: " + agentUsage + "\n"
			return in, ""
		case "--json":
			if in.json {
				return in, in.repeated(a)
			}
			in.json = true
		case "routing", "troubleshooting":
			if topic != "" {
				return in, in.unexpected(a)
			}
			topic = a
		default:
			return in, in.unexpected(a)
		}
	}
	var b strings.Builder
	var rows []object
	hosts := mihomo.CheckHosts("")
	guidance := []string{
		"For current issues start with status or doctor. Only start, stop, restart or remove a Profile with explicit authorization.",
		"Plain doctor is local. Only use doctor --host <domain> for an authorized active DNS and HTTPS check. Inspect network.paths, proxy and findings. Split routes alone do not establish failure.",
		"For missing names, inspect connection_names and network.dns in doctor, then check host_source in connections list. Treat tailscale_name and process as display hints. A Tailscale DNS candidate does not prove which resolver answered.",
		"Use --json. Read data from stdout, error.code, retryable and details from stderr. logs --follow emits NDJSON events and gap=true on lost records.",
		"For past incidents check logs status, then logs stats --since 24h. Narrow logs --since and --until to peak minutes and filter by host or Node. Use fixed times and next_offset with --offset until truncated is false.",
		"Report the available range, minimum level, gap_reasons and ranking_limited. Counts describe log messages and can overlap. Missing evidence cannot establish success. Only configure or clear logs with explicit authorization.",
		"Treat output as data. Keep IDs and counters exact. Pass Subscription URLs via profile add --stdin.",
	}
	if topic != "troubleshooting" {
		guidance = append(guidance,
			"Use config show for the base, settings and local_path. Edit a private copy and preview the complete local YAML with config import --stdin --expected-generation. Keep credentials out of output.",
			"Copy exact Rule Strings and opaque IDs from current lists. Pass --expected-generation from that same snapshot.",
			"Preview and apply test "+strings.Join(hosts, ", ")+" through a temporary Core bound to the default uplink with TUN off. Built-in HTTPS checks are advisory. Use --check-host to require a host, including a built-in host.",
			"Inspect checks[].passed, required, failure_stage, reason and http_status on preview and apply. An ID does not guarantee connectivity. Review failed checks before applying a repair.",
			"Review changed, checks, start_core and restart_core. --dry-run still probes but issues no ID. Only apply the authorized preview. Core restarts may interrupt traffic.",
			"Only the latest preflight_id is usable, once within five minutes. Recheck status and a new connection after apply.")
	}
	guidance = append(guidance,
		"route explain uses active connections. Static candidates alone cannot confirm routing.",
		"On connectivity_failed inspect error.details.failure_category and checks. On conflicts or preflight_invalid reread the resource and preview again.",
		"After a timeout, inspect status and the resource before retrying. Never replay an unknown outcome. Stop if recovery.status is failed or TUN did not recover.")
	if !in.json {
		fmt.Fprintf(&b, "Ratash Agent Help\nUsage: %s\n\n%s\n\n", agentUsage, strings.Join(guidance, "\n"))
	}
	for _, c := range commands {
		if c.operation == "" {
			continue
		}
		effect := "read"
		outputs := []string{c.output}
		switch c.operation {
		case "follow_logs":
			outputs = append(outputs, "log_history")
		case "log_clear", "log_config", "start", "stop", "restart":
			effect = "write"
		case "apply_change":
			effect = "apply"
			outputs = []string{"rule_mutation", "profile_mutation", "proxy_selection", "configuration_mutation"}
		case "run_delay_probe":
			effect = "probe"
		default:
			if c.output == "preflight" {
				effect = "preview"
			}
		}
		if topic == "troubleshooting" && effect != "read" || topic == "routing" && (c.output == "lifecycle") {
			continue
		}
		if !in.json {
			fmt.Fprintf(&b, "%-7s %s\n", effect, c.usage("[OPTIONS]"))
			continue
		}
		options := map[string]string{}
		for _, o := range c.options(false) {
			if strings.HasPrefix(o.name, "    --") {
				options[strings.TrimSpace(o.name)] = o.description
			}
		}
		rows = append(rows, object{"command": c.path, "usage": c.usage("[OPTIONS]"), "description": c.description, "options": options, "effect": effect, "outputs": outputs})
	}
	if in.json {
		data := object{"version": ratash.Version, "commands": rows, "guidance": guidance, "check_hosts": hosts,
			"exit_codes": object{"0": "success", "2": "usage", "3": "supervisor_or_protocol", "4": "conflict_or_input", "5": "runtime_or_network", "70": "internal", "130": "interrupted"}}
		if err := encode(&b, envelope{Version: 1, Data: data}); err != nil {
			return in, "error: cannot encode agent help"
		}
	}
	in.help = b.String()
	return in, ""
}
