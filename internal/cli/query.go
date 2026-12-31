package cli

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/zoubingwu/ratash/internal/mihomo"
)

type query struct {
	host, filter, target, sort, level string
	offset                            *int
	limit, tail                       int
	timeout                           time.Duration
}

func (c command) queryOptions() []argument {
	switch c.output {
	case "profiles", "proxies", "rules", "latencies", "groups":
		opts := []argument{{"    --filter <TEXT>", "Match the name or Rule String ignoring case"}, {"    --limit <COUNT>", "Limit the number of matching records"}, {"    --offset <OFFSET>", "Skip matching records from the start"}}
		switch c.output {
		case "rules":
			opts = append(opts, argument{"    --target <TARGET>", "Match a case-sensitive Policy Target"})
		case "proxies", "latencies":
			opts = append(opts, argument{"    --sort <ORDER>", "Sort by delay with fresh samples first"})
		}
		return opts
	case "logs", "log_stats":
		return c.logOptions()
	case "log_config":
		return []argument{{"    --enabled <BOOL>", "Enable or disable persistence (true or false)"}, {"    --days <DAYS>", "Retain 1 to 90 local calendar days including today"}, {"    --max-mb <MIB>", "Limit history to 1 to 10240 MiB"}, {"    --minimum <LEVEL>", "Persist debug, info, warn or error and higher"}}
	case "doctor":
		return []argument{{"    --host <HOST>", "Send DNS and HTTPS probes for a domain, including a loopback proxy check when available"}}
	case "connections":
		return []argument{{"    --host <HOST>", "Match a destination IP, host, sniffed name or Tailscale name exactly"}, {"    --limit <COUNT>", "Limit the number of records"}}
	}
	return nil
}

func (in *invocation) queryFlag(flag, value string, inline bool, args []string, i *int) (bool, string) {
	for _, option := range in.queryOptions() {
		name, _, _ := strings.Cut(strings.TrimSpace(option.name), " ")
		if flag != name {
			continue
		}
		if !inline && *i+1 < len(args) && !strings.HasPrefix(args[*i+1], "-") {
			*i++
			value = args[*i]
		}
		if value == "" {
			return true, in.usageError("a value is required for " + flag)
		}
		switch flag {
		case "--since", "--until", "--level", "--enabled", "--days", "--max-mb", "--minimum":
			return true, in.logFlag(flag, value)
		case "--offset":
			if in.offset != nil {
				return true, in.repeated(flag)
			}
			n, err := strconv.Atoi(value)
			if in.output == "logs" {
				if err != nil || n < 0 {
					return true, in.usageError("log offset must be nonnegative")
				}
			} else if err != nil || n < 0 || n > 20000 {
				return true, in.usageError("offset must be between 0 and 20000")
			}
			in.offset = &n
		case "--target":
			if in.target != "" {
				return true, in.repeated(flag)
			}
			in.target = value
		case "--sort":
			if in.sort != "" {
				return true, in.repeated(flag)
			}
			if value != "delay" {
				return true, in.usageError("expected --sort delay")
			}
			in.sort = value
		case "--filter":
			if in.filter != "" {
				return true, in.repeated(flag)
			}
			in.filter = strings.ToLower(value)
		case "--tail":
			if in.tail != 0 {
				return true, in.repeated(flag)
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 256 {
				return true, in.usageError("tail must be between 1 and 256")
			}
			in.tail = n
		case "--timeout":
			if in.timeout != 0 {
				return true, in.repeated(flag)
			}
			d, err := time.ParseDuration(value)
			if err != nil || d <= 0 || d > 5*time.Minute {
				return true, in.usageError("timeout must be positive and at most 5m")
			}
			in.timeout = d
		case "--host":
			if in.host != "" {
				return true, in.repeated(flag)
			}
			if in.output == "doctor" {
				if !mihomo.ValidCheckHost(value) {
					return true, in.usageError("provide a fully qualified DNS host without a URL, credentials or port")
				}
				value = strings.ToLower(value)
			}
			in.host = value
		case "--limit":
			if in.limit != 0 {
				return true, in.repeated(flag)
			}
			n, err := strconv.Atoi(value)
			maxLimit := 20000
			if in.output == "logs" {
				maxLimit = 2000
			}
			if err != nil || n < 1 || n > maxLimit {
				return true, in.usageError("limit must be between 1 and " + strconv.Itoa(maxLimit))
			}
			in.limit = n
		}
		return true, ""
	}
	return false, ""
}

func (q query) connections(m object) (object, *failure) {
	records := array(m["connections"])
	total := count(m["connection_count"])
	if records == nil || len(records) > mihomo.MaxConnections || total < len(records) {
		return nil, protocol("The Supervisor did not provide a connection snapshot")
	}
	rows := make([]any, 0, len(records))
	for _, v := range records {
		row := obj(v)
		if row == nil {
			return nil, protocol("Invalid connection record")
		}
		if q.host != "" && !mihomo.MatchesHost(q.host, str(row["host"]), str(row["sniffed_host"]),
			str(row["tailscale_name"]), str(row["destination_ip"])) {
			continue
		}
		fields(row, "id", "host", "host_source", "sniffed_host", "process", "tailscale_name", "network", "destination_ip", "destination_port",
			"rule", "rule_payload", "chains", "upload_bytes", "download_bytes")
		rows = append(rows, row)
	}
	truncated := total > len(records)
	if q.limit > 0 && q.limit < len(rows) {
		rows = rows[:q.limit]
		truncated = true
	}
	body := object{"connections": rows, "connection_count": total, "truncated": truncated, "stream_health": obj(m["stream_health"])["connections"]}
	if gen := m["runtime_generation"]; gen != nil {
		body["runtime_generation"] = gen
	}
	return body, nil
}

// Scope the validated snapshot after pagination to preserve original indexes
// and a consistent generation, including with older Supervisors.
func (in invocation) scope(body object) {
	if in.filter == "" && in.limit == 0 && in.target == "" && in.sort == "" && in.offset == nil {
		return
	}
	key, name := in.output, "name"
	switch in.output {
	case "proxies":
		key = "nodes"
		delete(body, "groups")
	case "rules":
		name = "rule_string"
	case "latencies":
		key, name = "samples", "node_name"
	case "profiles", "groups":
	default:
		return
	}
	rows := array(body[key])
	body["total"] = len(rows)
	rows = slices.DeleteFunc(rows, func(v any) bool {
		m := obj(v)
		target := str(m["policy_target"])
		if in.target != "" && target != in.target && !strings.HasSuffix(target, "::"+in.target) {
			return true
		}
		return in.filter != "" && !strings.Contains(strings.ToLower(str(m[name])), in.filter)
	})
	if in.sort == "delay" {
		rank := func(v any) uint64 {
			m := obj(v)
			if ms, ok := unsigned(m["delay_ms"]); ok && m["freshness"] == "fresh" && m["probe_status"] == "succeeded" {
				return ms
			}
			return ^uint64(0)
		}
		slices.SortStableFunc(rows, func(a, b any) int { return cmp.Compare(rank(a), rank(b)) })
	}
	body["matched"] = len(rows)
	start := 0
	if in.offset != nil {
		start = min(*in.offset, len(rows))
	}
	end := len(rows)
	if in.limit != 0 {
		end = min(end, start+in.limit)
	}
	body[key] = rows[start:end]
	body["offset"] = start
	body["truncated"] = start != 0 || end < len(rows)
}
