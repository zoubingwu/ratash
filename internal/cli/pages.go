package cli

import (
	"context"
	"reflect"
)

const pageSize = 128

type collection struct {
	name, prefix string
	max          int
}

type listSpec struct {
	label, page string
	columns     []collection
}

var lists = map[string]listSpec{
	"groups":   {"Group", "group_page", []collection{{"groups", "", 10000}}},
	"profiles": {"Profile", "profile_page", []collection{{"profiles", "", 1000}}},
	"proxies":  {"Proxy", "proxy_page", []collection{{"groups", "groups_", 10000}, {"nodes", "nodes_", 10000}}},
	"rules":    {"Rule", "rule_page", []collection{{"rules", "", 20000}}},
}

func (in *invocation) execute(ctx context.Context, call callFunc) (object, *failure) {
	if in.output == "probe" && in.payload["expected_generation"] == nil {
		snapshot, f := request(ctx, call, "get_status", object{})
		if f != nil {
			return nil, f
		}
		gen := obj(snapshot["data"])["runtime_generation"]
		if !isUint(gen) {
			return nil, &failure{Code: "core_unavailable", Message: "No active Runtime Generation to probe"}
		}
		in.payload["expected_generation"] = gen
	}
	if in.output == "logs" {
		return in.logTail(ctx, call)
	}
	spec, isList := lists[in.output]
	if !isList {
		op := in.operation
		if in.output == "preflight" {
			op = "preflight_" + op
		}
		result, f := request(ctx, call, op, in.payload)
		if (op == "doctor_snapshot" || op == "get_connections") && f != nil && f.Code == "protocol_mismatch" {
			// Older Supervisors provide runtime health and a 256-row connection sample.
			result, f = request(ctx, call, "get_status", object{})
		}
		if f != nil {
			return nil, f
		}
		if result["output"] == "status" && in.output == "doctor" {
			return diagnose(ctx, call, obj(result["data"]), in.host)
		}
		if result["output"] == "status" && in.output == "connections" {
			return in.connections(obj(result["data"]))
		}
		if op == "apply_change" && (result["output"] == "profile_mutation" || result["output"] == "proxy_selection" || result["output"] == "configuration_mutation") {
			in.output = str(result["output"])
		}
		if result["output"] != in.output || obj(result["data"]) == nil {
			return nil, protocol("The IPC response has an unexpected output type")
		}
		return obj(result["data"]), nil
	}
	return spec.read(ctx, call, *in)
}

// A Proxy List advances its group and Node offsets independently. Freeze
// metadata on the first page and never print a mix of two different snapshots.
func (spec listSpec) read(ctx context.Context, call callFunc, in invocation) (object, *failure) {
	invalid := protocol("The IPC " + spec.label + " List page response is invalid")
	changed := protocol("The IPC " + spec.label + " List changed while pages were being read")
	var result object
	for {
		for _, c := range spec.columns {
			in.payload[c.prefix+"offset"] = len(array(result[c.name]))
		}
		response, f := request(ctx, call, in.operation, in.payload)
		if f != nil {
			return nil, f
		}
		page := obj(response["data"])
		if page == nil {
			return nil, invalid
		}
		if result == nil && response["output"] == in.output {
			// Early V1 Supervisors can answer a page request with a full list.
			for _, c := range spec.columns {
				if len(array(page[c.name])) > c.max {
					return nil, invalid
				}
			}
			if in.output == "proxies" && page["groups"] == nil {
				page["groups"] = []any{}
			}
			return page, nil
		}
		if response["output"] != spec.page {
			return nil, invalid
		}
		if spec.page != "rule_page" && !isUint(page["snapshot_id"]) {
			return nil, invalid
		}
		if result == nil {
			result = object{}
			for _, key := range []string{"snapshot_id", "runtime_generation", "group", "revision", "initialized"} {
				if v := page[key]; v != nil {
					result[key] = v
				}
			}
			for _, c := range spec.columns {
				total := count(page[c.prefix+"total"])
				if total < 0 || total > c.max {
					return nil, invalid
				}
				result[c.prefix+"total"] = total
				result[c.name] = make([]any, 0, total)
			}
		} else {
			for _, key := range []string{"snapshot_id", "runtime_generation", "group", "revision", "initialized"} {
				if !reflect.DeepEqual(result[key], page[key]) {
					return nil, changed
				}
			}
		}
		done := true
		for _, c := range spec.columns {
			items := array(result[c.name])
			rows := array(page[c.name])
			total := count(page[c.prefix+"total"])
			if total != result[c.prefix+"total"] {
				return nil, changed
			}
			if rows == nil || count(page[c.prefix+"offset"]) != len(items) || len(rows) != min(pageSize, total-len(items)) {
				return nil, invalid
			}
			items = append(items, rows...)
			result[c.name] = items
			done = done && len(items) == total
		}
		if done {
			delete(result, "snapshot_id")
			for _, c := range spec.columns {
				delete(result, c.prefix+"total")
			}
			return result, nil
		}
	}
}
