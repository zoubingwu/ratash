// The desktop contract uses the production transport with a read-only,
// isolated handler. No installed service or live Core participates.
package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"github.com/zoubingwu/ratash/internal/ipc"
	"github.com/zoubingwu/ratash/internal/mihomo"
)

type object = ipc.Object

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	listener, err := ipc.Listen(filepath.Join(os.Args[1], "supervisor.sock"))
	if err != nil {
		log.Fatal(err)
	}
	probe := make(chan struct{})
	go func() {
		defer cancel()
		in := bufio.NewScanner(os.Stdin)
		if in.Scan() && in.Text() == "probe" {
			close(probe)
			in.Scan()
		}
	}()
	fmt.Println("ready")
	err = ipc.Serve(ctx, listener, func(ctx context.Context, op string, params object, reply func(object) error) {
		now := time.Now().UnixMilli()
		switch op {
		case "subscribe_proxies", "subscribe_status", "subscribe_connections", "subscribe_summary":
			send := func(i int, kind string, body object) error {
				return reply(object{"stream": "status", "item": object{"sequence": i, "timestamp_unix_ms": now, "kind": kind, kind: body}})
			}
			snapshot := object{"supervisor": object{"lifecycle": "ready", "started_at_unix_ms": now},
				"core": object{"lifecycle": "unconfigured"}, "tun": object{"reason": "no_active_profile"}}
			if op == "subscribe_connections" {
				rows := make([]mihomo.Connection, 301)
				last := "last.example.test"
				rows[300].Host = &last
				snapshot["connections"], snapshot["connection_count"] = rows, len(rows)
			}
			if send(1, "snapshot", snapshot) != nil {
				return
			}
			select {
			case <-probe:
			case <-ctx.Done():
				return
			}
			event := object{}
			if op == "subscribe_proxies" {
				event["proxy_update"] = object{"snapshot_id": ^uint64(0), "probe_generation": 7,
					"nodes": []object{{"id": mihomo.NodeID("core", "Tokyo"), "delay_ms": 999, "sampled_at_unix_ms": now, "freshness": "fresh", "probe_status": "succeeded"}}}
			}
			if send(2, "event", event) == nil {
				_ = send(3, "event", object{})
			}
		case "config_show":
			_ = reply(object{"data": object{"output": "configuration", "data": object{"runtime_generation": 7, "base": object{"name": "Work", "id": "work"}, "sections": []object{{"title": "General", "rows": []object{{"label": "Mode", "value": "rule"}}}}}}})
		case "log_tail":
			_ = reply(object{"data": object{"records": []object{{"sequence": 1, "timestamp_unix_ms": now, "level": "info", "source": "stdout", "message": "fixture"}}, "latest_sequence": 1, "sequence_horizon": 1}})
		case "proxy_list_page":
			// Pre-0.3.8 Supervisors only expose the selected Node on the inner page.
			group, _ := params["group"].(string)
			if group == "" {
				_ = reply(object{"error": object{"code": "operation_unavailable", "message": "The lifecycle service is not connected", "retryable": false}})
				return
			}
			_ = reply(object{"data": object{"output": "proxy_page", "data": legacyPage(group, params["nodes_offset"].(json.Number))}})
		case "profile_list_page", "rule_list_page", "profile_add", "profile_refresh", "profile_use", "profile_remove", "proxy_select", "delay_probe", "rule_add", "rule_replace", "rule_remove":
			_ = reply(object{"error": object{"code": "operation_unavailable", "message": "The lifecycle service is not connected", "retryable": false}})
		default:
			log.Fatalf("unexpected desktop operation %q", op)
		}
	})
	if err != nil {
		log.Fatal(err)
	}
}

func legacyPage(group string, offset json.Number) object {
	page := object{"snapshot_id": 42, "group": object{"id": group, "name": group, "proxy_type": "URLTest"}, "nodes_offset": offset}
	if group == "Primary" {
		page["group"] = object{"id": group, "name": group, "proxy_type": "Selector"}
		page["nodes_total"] = 2
		page["nodes"] = []object{
			{"id": "auto", "name": "Japan", "member_kind": "group", "proxy_type": "URLTest", "selected": true},
			{"id": "other", "name": "Other", "member_kind": "group", "proxy_type": "URLTest"},
		}
		return page
	}
	if group == "Other" {
		page["snapshot_id"] = 43
	}
	page["nodes_total"] = 129
	if offset == "0" {
		nodes := make([]object, 128)
		for i := range nodes {
			nodes[i] = object{"id": fmt.Sprint(i), "member_kind": "node"}
		}
		page["nodes"] = nodes
	} else {
		page["nodes"] = []object{{"id": "tokyo", "name": "Tokyo", "member_kind": "node", "selected": true, "delay_ms": 95, "probe_status": "succeeded", "freshness": "fresh"}}
	}
	return page
}
