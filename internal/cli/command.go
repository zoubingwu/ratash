// Package cli implements the public command line and its JSON V1 contract.
// The executable supplies lifecycle operations and IPC, including cancellation.
package cli

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/zoubingwu/ratash"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

type argument struct {
	name, description string
}

var (
	profileArg = argument{"profile", "Opaque Profile ID or unique case-sensitive display name"}
	groupArg   = argument{"group", "Opaque Proxy Group ID or unique case-sensitive display name"}
	nodeArg    = argument{"node", "Source-aware Node ID or unique case-sensitive display name"}
)

type command struct {
	path, description string
	operation, output string
	args              []argument
}

// Keep the order used by the installed help and the Agent operation contract.
var commands = []command{
	{"", "Manage Ratash, a TUN client powered by Mihomo", "", "", nil},
	{"start", "Start the background Supervisor and wait until it is ready", "start", "lifecycle", nil},
	{"stop", "Stop the Supervisor and its Managed Core", "stop", "lifecycle", nil},
	{"restart", "Restart the Supervisor and restore its committed runtime", "restart", "lifecycle", nil},
	{"route", "Inspect routing evidence", "", "", nil},
	{"route explain", "Show observed routes and possible static rules for one host", "route_explain", "route", []argument{{"host", "Destination or sniffed host without scheme, path or port"}}},
	{"connections", "Inspect active connections", "", "", nil},
	{"connections list", "List a bounded snapshot of active connections", "get_connections", "connections", nil},
	{"doctor", "Check local health and routing, optionally probe one host", "doctor_snapshot", "doctor", nil},
	{"status", "Print one status snapshot", "get_status", "status", nil},
	{"config", "Inspect or preview layered configuration", "", "", nil},
	{"config show", "Show current settings and the local YAML path", "config_show", "configuration", nil},
	{"config import", "Preview a local YAML replacement from standard input", "config_import", "preflight", nil},
	{"profile", "Manage subscriptions and choose a base", "", "", nil},
	{"profile add", "Preview an HTTP(S) subscription from --stdin or a URL", "profile_add", "preflight", []argument{{"subscription_url", "HTTP(S) subscription URL"}}},
	{"profile list", "List saved Profiles and their refresh state", "profile_list_page", "profiles", nil},
	{"profile use", "Preview a new base for settings and rules", "profile_use", "preflight", []argument{profileArg}},
	{"profile refresh", "Preview a freshly downloaded Profile Snapshot", "profile_refresh", "preflight", []argument{profileArg}},
	{"profile remove", "Preview removal of a non-base Profile", "profile_remove", "preflight", []argument{profileArg}},
	{"proxy", "List Proxy Groups and select Nodes", "", "", nil},
	{"proxy groups", "List Proxy Groups and their selected Nodes", "proxy_groups_page", "groups", nil},
	{"proxy list", "List the Nodes exposed by one Proxy Group", "proxy_list_page", "proxies", []argument{groupArg}},
	{"proxy select", "Preview a Node selection in a Proxy Group", "proxy_select", "preflight", []argument{groupArg, nodeArg}},
	{"latency", "Inspect latency across all Profiles", "", "", nil},
	{"latency list", "List latency samples for all Nodes", "latency_list", "latencies", nil},
	{"latency probe", "Schedule a Delay Probe for one Node or all eligible Nodes", "run_delay_probe", "probe", []argument{{"node", "Optional Node ID or unique name"}}},
	{"latency show", "Show the latency sample for one Node", "latency_show", "latency", []argument{nodeArg}},
	{"apply", "Commit one reviewed change using its single-use preflight ID", "apply_change", "rule_mutation", []argument{{"preflight_id", "ID returned by the latest preflight"}}},
	{"rule", "List and atomically mutate the Local Rule Set", "", "", nil},
	{"rule list", "List Local Rule Set entries in effective order", "rule_list_page", "rules", nil},
	{"rule add", "Preview inserting a Rule String at an explicit position", "rule_add", "preflight", []argument{{"rule", "Complete, case-sensitive Mihomo Rule String to insert"}}},
	{"rule replace", "Preview replacing one exact, complete Rule String", "rule_replace", "preflight", []argument{{"old_rule", "Exact, complete Rule String to replace"}, {"new_rule", "Complete Rule String to insert in its place"}}},
	{"rule remove", "Preview removing one exact, complete Rule String", "rule_remove", "preflight", []argument{{"rule", "Exact, complete Rule String to remove"}}},
	{"logs", "Read recent, live or archived logs", "follow_logs", "logs", nil},
	{"logs stats", "Summarize archived logs and likely failures", "log_stats", "log_stats", nil},
	{"logs status", "Inspect local log storage and coverage", "log_status", "log_status", nil},
	{"logs config", "Change local log retention and persistence", "log_config", "log_config", nil},
	{"logs clear", "Delete archived logs and loss counters", "log_clear", "log_clear", nil},
	{"help", "Show command help or the AI Agent operation contract", "", "", []argument{{"topic", "Optional audience-specific help topic"}}},
}

type invocation struct {
	query
	command
	payload             object
	json, follow, stdin bool
	help                string
}

const helpHint = "\n\nFor more information, try '--help'."

func (c command) usageError(message string) string {
	return "error: " + message + "\n\nUsage: " + c.usage("[OPTIONS]") + helpHint
}

func (in invocation) unexpected(value string) string {
	flag := strings.HasPrefix(value, "-")
	if flag {
		value, _, _ = strings.Cut(value, "=")
	}
	if in.operation == "config_import" || in.operation == "profile_add" && (in.payload["subscription_url"] == nil || !flag || strings.ContainsAny(value, ":?")) {
		value = "[REDACTED]"
	}
	msg := fmt.Sprintf("unexpected argument '%s' found", safe(value))
	if len(in.args) > 0 && flag {
		msg += fmt.Sprintf("\n\n  tip: to pass '%[1]s' as a value, use '-- %[1]s'", safe(value))
	}
	if flag && (len(in.payload) != 0 || in.json || in.follow) {
		return "error: " + msg + "\n\nUsage: " + in.requiredUsage(in.json) + helpHint
	}
	return in.usageError(msg)
}

func parse(args []string) (invocation, string) {
	in := invocation{command: commands[0]}
	for in.operation == "" && in.path != "help" {
		if len(args) == 0 {
			if in.path == "" {
				in.help = in.render(true) + "\n"
				return in, ""
			}
			return in, strings.TrimSpace(in.render(false))
		}
		word := args[0]
		args = args[1:]
		switch word {
		case "-h", "--help":
			in.help = in.render(false)
			return in, ""
		case "-V", "--version":
			if in.path == "" {
				in.help = "ratash " + ratash.Version + "\n"
				return in, ""
			}
		}
		if strings.HasPrefix(word, "-") {
			if word == "--json" && len(args) > 0 {
				path := strings.TrimPrefix(in.path+" "+args[0], " ")
				if slices.ContainsFunc(commands, func(c command) bool { return c.path == path && c.operation != "" }) {
					return in, in.usageError(fmt.Sprintf("unexpected argument '--json' found\n\n  tip: '%s --json' exists", args[0]))
				}
			}
			return in, in.unexpected(word)
		}
		path := strings.TrimPrefix(in.path+" "+word, " ")
		i := slices.IndexFunc(commands, func(c command) bool { return c.path == path })
		if i < 0 || word == "" || strings.Contains(word, " ") {
			return in, in.usageError(fmt.Sprintf("unrecognized subcommand '%s'", safe(word)))
		}
		in.command = commands[i]
		if path == "logs" && len(args) > 0 && !strings.HasPrefix(args[0], "-") {
			in.operation = ""
		}
	}
	if in.path == "help" {
		switch {
		case len(args) == 0:
			in.help = commands[0].render(true) + "\n"
		case args[0] == "-h" || args[0] == "--help":
			in.help = in.render(args[0] == "--help")
		case strings.HasPrefix(args[0], "-"):
			return in, in.unexpected(args[0])
		case args[0] != "agent":
			return in, fmt.Sprintf("error: invalid value '%s' for '[TOPIC]'\n  [possible values: agent]", safe(args[0])) + helpHint
		default:
			return in.agentHelp(args[1:])
		}
		return in, ""
	}
	msg := in.parseOptions(args)
	return in, msg
}

func (in *invocation) parseOptions(args []string) string {
	in.payload = make(object, len(in.args)+1)
	var position string
	var end bool
	n := 0
	for i := 0; i < len(args); i++ {
		a := args[i]
		if end || a == "-" || !strings.HasPrefix(a, "-") {
			if n >= len(in.args) {
				return in.unexpected(a)
			}
			if in.operation == "profile_add" && !state.ValidURL(a) {
				return "error: invalid value '[REDACTED]' for '<SUBSCRIPTION_URL>': subscription URL must use HTTP or HTTPS and include a host" + helpHint
			}
			in.payload[in.args[n].name] = a
			n++
			continue
		}
		switch a {
		case "--":
			end = true
			continue
		case "-h", "--help":
			in.help = in.render(false)
			return ""
		case "--json":
			if in.json {
				return in.repeated(a)
			}
			in.json = true
			continue
		case "--wait":
			if in.output != "probe" {
				return in.unexpected(a)
			}
			if in.payload["wait"] != nil {
				return in.repeated(a)
			}
			in.payload["wait"] = true
			continue
		case "--stdin":
			if in.operation != "profile_add" && in.operation != "config_import" {
				return in.unexpected(a)
			}
			if in.stdin {
				return in.repeated(a)
			}
			in.stdin = true
			continue
		case "--follow":
			if in.operation != "follow_logs" {
				return in.unexpected(a)
			}
			if in.follow {
				return in.repeated(a)
			}
			in.follow = true
			continue
		}
		flag, value, hasValue := strings.Cut(a, "=")
		if matched, msg := in.queryFlag(flag, value, hasValue, args, &i); matched {
			if msg != "" {
				return msg
			}
			continue
		}
		if in.output == "preflight" && flag == "--dry-run" && !hasValue {
			if in.payload["dry_run"] != nil {
				return in.repeated(flag)
			}
			in.payload["dry_run"] = true
			continue
		}
		if in.output == "preflight" && flag == "--check-host" {
			if in.payload["check_host"] != nil {
				return in.repeated(flag)
			}
			if !hasValue && i+1 < len(args) {
				i++
				value = args[i]
			}
			if !mihomo.ValidCheckHost(value) {
				return in.usageError("provide a fully qualified DNS host without a URL, credentials or port")
			}
			in.payload["check_host"] = strings.ToLower(value)
			continue
		}
		if (in.output == "preflight" || in.output == "probe") && flag == "--expected-generation" {
			if in.payload["expected_generation"] != nil {
				return in.repeated(flag)
			}
			if !hasValue && i+1 < len(args) {
				i++
				value = args[i]
			}
			n, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return in.usageError("expected a decimal Runtime Generation")
			}
			in.payload["expected_generation"] = n
			continue
		}
		if in.operation != "rule_add" {
			return in.unexpected(a)
		}
		flag, anchor, inline := strings.Cut(a, "=")
		placement := object{"position": strings.TrimPrefix(flag, "--")}
		switch flag {
		case "--before", "--after":
			flag += " <" + strings.ToUpper(flag[2:]) + ">"
			if !inline {
				i++
				if i == len(args) || strings.HasPrefix(args[i], "-") && args[i] != "-" {
					return fmt.Sprintf("error: a value is required for '%s' but none was supplied", flag) + helpHint
				}
				anchor = args[i]
			}
			placement["anchor"] = anchor
		case "--prepend", "--append":
			if inline {
				return in.unexpected(a)
			}
		default:
			return in.unexpected(a)
		}
		if position == flag {
			return in.repeated(flag)
		}
		if position != "" {
			return fmt.Sprintf("error: the argument '%s' cannot be used with '%s'\n\nUsage: %s", position, flag, in.requiredUsage(slices.Contains(args, "--json"))) + helpHint
		}
		position = flag
		in.payload["placement"] = placement
	}
	if in.operation == "config_import" {
		if !in.stdin || in.payload["expected_generation"] == nil {
			return in.usageError("supply --stdin and --expected-generation <GENERATION>")
		}
	} else if in.stdin {
		if n != 0 {
			return in.usageError("supply a Subscription URL or --stdin, not both")
		}
		n++
	}
	if in.output == "probe" {
		if n == 0 {
			n++
		} else if in.payload["node"] == "" {
			return in.usageError("empty Node")
		}
	}
	var missing []string
	if in.operation == "proxy_select" && in.payload["expected_generation"] == nil {
		missing = append(missing, "--expected-generation <GENERATION>")
	}
	if in.operation == "rule_add" && position == "" {
		missing = append(missing, placementUsage)
	}
	if msg := in.logQuery(); msg != "" {
		return msg
	}
	if in.operation == "follow_logs" {
		if in.follow && in.tail != 0 {
			return in.usageError("--tail and --follow are mutually exclusive")
		}
		if !in.follow && in.timeout != 0 {
			return in.usageError("--timeout requires --follow")
		}
		if !in.follow && in.tail == 0 {
			in.tail = 50
		}
	}
	for _, a := range in.args[n:] {
		missing = append(missing, a.label())
	}
	if len(missing) == 0 {
		return ""
	}
	msg := "error: the following required arguments were not provided:\n  " + strings.Join(missing, "\n  ") + "\n\nUsage: " + in.requiredUsage(in.json) + helpHint
	if in.operation == "rule_add" {
		msg = "A rule placement is required. Choose one of --prepend, --append, --before, or --after.\n\n" + msg
	}
	return msg
}

func (c command) repeated(flag string) string {
	return c.usageError(fmt.Sprintf("the argument '%s' cannot be used multiple times", flag))
}

func (c command) requiredUsage(json bool) string {
	if !json {
		return c.usage("")
	}
	if c.operation == "follow_logs" {
		return c.usage("") + " --json"
	}
	return c.usage("--json")
}
