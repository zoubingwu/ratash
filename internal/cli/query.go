package cli

import (
	"strconv"
	"strings"
)

type query struct {
	host, filter string
	limit        int
}

func (c command) queryOptions() []argument {
	switch c.output {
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
