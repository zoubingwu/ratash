package cli

import (
	"strconv"
	"strings"
	"time"
)

func (c command) logOptions() []argument {
	opts := []argument{
		{"    --since <TIME>", "Start history at a duration ago (1h, 7d), local YYYY-MM-DD HH:MM[:SS] or RFC3339 (default 24h)"},
		{"    --until <TIME>", "End history before this time (default now)"},
		{"    --level <LEVEL>", "Match exactly debug, info, warn or error"},
		{"    --filter <TEXT>", "Match log messages ignoring case"},
	}
	if c.output == "logs" {
		opts = append(opts,
			argument{"    --limit <COUNT>", "Read 1 to 2000 history records in chronological order (default 256, byte bounded)"},
			argument{"    --offset <OFFSET>", "Skip matching history records from the start"},
			argument{"    --tail <COUNT>", "Return the latest 1 to 256 matching records from memory (default 50)"},
			argument{"    --timeout <DURATION>", "Stop following after this duration (up to 5m)"})
	}
	return opts
}

func logTime(value string, now time.Time) (int64, bool) {
	if days, ok := strings.CutSuffix(value, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n < 0 || n > 100000 {
			return 0, false
		}
		return now.Add(-time.Duration(n) * 24 * time.Hour).UnixMilli(), true
	}
	if d, err := time.ParseDuration(value); err == nil && d >= 0 {
		return now.Add(-d).UnixMilli(), true
	}
	for _, layout := range []string{time.RFC3339, time.DateTime, "2006-01-02 15:04", time.DateOnly} {
		if t, err := time.ParseInLocation(layout, value, time.Local); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

func (in *invocation) logFlag(flag, value string) string {
	key := strings.ReplaceAll(flag[2:], "-", "_")
	if in.payload[key] != nil {
		return in.repeated(flag)
	}
	switch flag {
	case "--level", "--minimum":
		if value == "warning" {
			value = "warn"
		}
		switch value {
		case "debug", "info", "warn", "error":
		default:
			return in.usageError("expected debug, info, warn or error")
		}
		in.payload[key] = value
	case "--enabled":
		if value != "true" && value != "false" {
			return in.usageError("expected true or false")
		}
		in.payload[key] = value == "true"
	case "--max-mb", "--days":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 10240 || flag == "--days" && n > 90 {
			return in.usageError("expected 1 to 90 days or 1 to 10240 MiB")
		}
		in.payload[key] = n
	default:
		in.payload[key] = value
	}
	return ""
}

func (in *invocation) logQuery() string {
	if in.output == "log_config" && len(in.payload) == 0 {
		return in.usageError("provide at least one log setting")
	}
	if in.output != "log_stats" && in.output != "logs" {
		return ""
	}
	if len(in.filter) > 1024 {
		return in.usageError("log filter exceeds 1024 bytes")
	}
	in.level = str(in.payload["level"])
	if in.output == "logs" && in.payload["since"] == nil && in.payload["until"] == nil && in.limit == 0 && in.offset == nil {
		return ""
	}
	if in.timeout != 0 {
		return in.usageError("--timeout requires --follow")
	}
	if in.follow || in.tail != 0 {
		return in.usageError("history options cannot be combined with --tail or --follow")
	}
	if in.limit == 0 {
		in.limit = 256
	}
	now := time.Now()
	until := now.UnixMilli() + 1
	var ok bool
	if raw := str(in.payload["until"]); raw != "" {
		if until, ok = logTime(raw, now); !ok {
			return in.usageError("invalid --until time")
		}
	}
	since := until - 86400000
	if raw := str(in.payload["since"]); raw != "" {
		if since, ok = logTime(raw, now); !ok {
			return in.usageError("invalid --since time")
		}
	}
	if since < 0 || since >= until {
		return in.usageError("expected a time range after 1970 with --since before --until")
	}
	in.payload["since"], in.payload["until"], in.payload["limit"], in.payload["filter"] = since, until, in.limit, in.filter
	if in.offset != nil {
		in.payload["offset"] = *in.offset
	}
	if in.output == "logs" {
		in.operation, in.output = "log_history", "log_history"
	}
	return ""
}

func historyView(kind string, m object) bool {
	if kind == "log_clear" {
		fields(m, "cleared")
		return m["cleared"] == true
	}
	_, ok := m["enabled"].(bool)
	if !ok || !isUint(m["days"]) || !isUint(m["max_mb"]) || str(m["minimum"]) == "" {
		return false
	}
	if kind == "log_config" {
		fields(m, "enabled", "days", "max_mb", "minimum")
		return true
	}
	fields(m, "enabled", "days", "max_mb", "minimum", "dropped_total", "write_errors", "first_loss_unix_ms", "last_loss_unix_ms", "policy_changed_unix_ms", "offset", "directory", "bytes", "since_unix_ms", "until_unix_ms", "earliest_unix_ms", "latest_unix_ms", "gap", "gap_reasons", "truncated", "next_offset", "records", "stats")
	if _, ok := m["gap"].(bool); !ok || array(m["gap_reasons"]) == nil {
		return false
	}
	if kind != "log_history" {
		delete(m, "records")
		delete(m, "offset")
	}
	if kind != "log_stats" {
		delete(m, "stats")
	}
	if kind == "log_status" {
		return str(m["directory"]) != ""
	}
	if kind == "log_history" {
		rows := array(m["records"])
		if rows == nil || len(rows) > 2000 {
			return false
		}
		for _, v := range rows {
			row := obj(v)
			fields(row, "timestamp_unix_ms", "level", "message", "source")
			if str(row["timestamp_unix_ms"]) == "" || str(row["level"]) == "" || str(row["source"]) == "" {
				return false
			}
		}
		return true
	}
	stats := obj(m["stats"])
	fields(stats, "levels", "timeouts", "connection_failures", "dns_failures", "anomalies", "ranking_limited", "top_errors", "top_domains", "top_nodes", "peak_minutes")
	levels := obj(stats["levels"])
	fields(levels, "info", "debug", "warn", "error")
	for _, key := range []string{"top_errors", "top_nodes", "top_domains", "peak_minutes"} {
		for _, v := range array(stats[key]) {
			fields(obj(v), "value", "count")
		}
	}
	return levels != nil
}

func localStamp(value any) string {
	n, err := strconv.ParseInt(str(value), 10, 64)
	if err != nil {
		return "none"
	}
	return time.UnixMilli(n).Format("2006-01-02 15:04:05.000 -07:00")
}

func (p printer) history(kind string, m object) {
	if kind == "log_clear" {
		p.line("Log history cleared")
		return
	}
	p.line("Persistence %s | minimum %s | %s days | %s MiB limit", yes(m["enabled"]), text(m["minimum"]), text(m["days"]), text(m["max_mb"]))
	if kind == "log_config" {
		return
	}
	if kind == "log_status" {
		p.line("%s (%s bytes)", text(m["directory"]), text(m["bytes"]))
	}
	p.line("Available %s to %s | dropped %s | write errors %s", localStamp(m["earliest_unix_ms"]), localStamp(m["latest_unix_ms"]), text(m["dropped_total"]), text(m["write_errors"]))
	if m["gap"] == true {
		p.line("Possible gaps: %s", joined(m["gap_reasons"]))
	}
	if m["truncated"] == true {
		p.line("Truncated. Continue with --offset %s", text(m["next_offset"]))
	}
	if stats := obj(m["stats"]); stats != nil {
		levels := obj(stats["levels"])
		p.line("Debug %s | Info %s | Warn %s | Error %s", text(levels["debug"]), text(levels["info"]), text(levels["warn"]), text(levels["error"]))
		p.line("Anomalies %s | Connection failures %s | DNS failures %s | Timeouts %s", text(stats["anomalies"]), text(stats["connection_failures"]), text(stats["dns_failures"]), text(stats["timeouts"]))
		if stats["ranking_limited"] == true {
			p.line("Rankings are approximate lower bounds")
		}
		for _, key := range []string{"peak_minutes", "top_errors", "top_domains", "top_nodes"} {
			for _, v := range array(stats[key]) {
				row := obj(v)
				p.line("%s %s  %s", key, text(row["count"]), text(row["value"]))
			}
		}
	}
	for _, v := range array(m["records"]) {
		row := obj(v)
		p.line("%s %-5s %-8s %s", localStamp(row["timestamp_unix_ms"]), strings.ToUpper(text(row["level"])), text(row["source"]), text(row["message"]))
	}
}
