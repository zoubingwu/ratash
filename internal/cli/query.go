package cli

import (
	"strconv"
	"strings"
	"time"
)

type query struct {
	host, filter string
	limit, tail  int
	timeout      time.Duration
}

func (c command) queryOptions() []argument {
	switch c.output {
	case "logs":
		return []argument{{"    --tail <COUNT>", "Return the latest 1 to 256 matching records (default 50)"}, {"    --filter <TEXT>", "Match log messages ignoring case"}, {"    --timeout <DURATION>", "Stop following after this duration (up to 5m)"}}
	case "connections":
		return []argument{{"    --host <HOST>", "Match a destination host exactly"}, {"    --limit <COUNT>", "Limit the number of records"}}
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
			in.host = value
		case "--limit":
			if in.limit != 0 {
				return true, in.repeated(flag)
			}
			n, err := strconv.Atoi(value)
			if err != nil || n < 1 || n > 20000 {
				return true, in.usageError("limit must be between 1 and 20000")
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
	if records == nil || len(records) > 256 || total < len(records) {
		return nil, protocol("The Supervisor did not provide a connection snapshot")
	}
	rows := make([]any, 0, len(records))
	for _, v := range records {
		row := obj(v)
		if row == nil {
			return nil, protocol("Invalid connection record")
		}
		if q.host != "" && !strings.EqualFold(strings.TrimSuffix(str(row["host"]), "."), strings.TrimSuffix(q.host, ".")) {
			continue
		}
		fields(row, "id", "host", "network", "destination_ip", "destination_port", "rule", "rule_payload", "chains", "upload_bytes", "download_bytes")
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
