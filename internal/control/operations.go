package control

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

type object = map[string]any
type failure struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	Details   object `json:"details,omitempty"`
}

func (f *failure) Error() string         { return f.Message }
func (f *failure) CodeName() string      { return f.Code }
func fail(code, message string) *failure { return &failure{Code: code, Message: message} }
func unavailable(message string) *failure {
	return &failure{Code: "core_unavailable", Message: message, Retryable: true}
}

func internalError() *failure { return fail("internal", "The Supervisor state is unavailable") }
func stale() *failure {
	return &failure{Code: "operation_unavailable", Message: "The configuration changed. Reload this view and try again.", Retryable: true}
}

func busy() *failure {
	return &failure{Code: "rule_busy", Message: "The configuration transaction is busy", Retryable: true}
}

func configError(e error) *failure {
	switch {
	case errors.Is(e, config.ErrTarget):
		return fail("policy_target_not_found", "The target was not found. Check the exact node or group name and its subscription.")
	case errors.Is(e, state.ErrCorrupt):
		return internalError()
	case errors.Is(e, config.ErrRule):
		return fail("external_operation_failed", "The Rule String is invalid")
	case errors.Is(e, config.ErrPath):
		return fail("external_operation_failed", "The provider path is invalid")
	default:
		return fail("external_operation_failed", "The Profile could not be validated")
	}
}

func optional[T comparable](v T) any {
	var empty T
	if v == empty {
		return nil
	}
	return v
}

func output(kind string, data any) object { return object{"output": kind, "data": data} }
func candidates(kind string, ids []string, name func(string) string) object {
	rows := make([]mihomo.Identity, len(ids))
	for i, id := range ids {
		rows[i] = mihomo.Identity{ID: id, Name: name(id)}
	}
	return object{"selector": kind, "candidates": rows}
}

var params = map[string]string{
	"tray_snapshot": "", "routing_mode": "mode expected_generation",
	"config_show": "", "config_import": "local_yaml expected_generation",
	"route_explain": "host", "doctor_snapshot": "",
	"get_connections": "", "subscribe_connections": "",
	"apply_change": "preflight_id",
	"get_status":   "", "subscribe_status": "?after_sequence", "subscribe_summary": "", "subscribe_proxies": "", "follow_logs": "?after_sequence", "log_tail": "?after_sequence",
	"profile_list": "", "profile_list_page": "offset", "profile_add": "subscription_url", "profile_use": "profile", "profile_remove": "profile", "profile_refresh": "profile",
	"rule_list": "", "rule_list_page": "offset", "rule_add": "rule placement ?expected_generation", "rule_replace": "old_rule new_rule ?expected_generation", "rule_remove": "rule ?expected_generation",
	"proxy_groups_page": "offset", "proxy_list": "group", "proxy_list_page": "group groups_offset nodes_offset", "proxy_select": "group node ?expected_generation",
	"run_delay_probe": "expected_generation ?node ?wait", "delay_probe": "expected_generation ?node", "latency_list": "", "latency_show": "node",
}

type input struct {
	host, local, mode             string
	wait                          bool
	checkHost                     string
	op, profile, url, group, node string
	offset, groups, nodes         int
	expected, after               *uint64
	change                        config.Mutation
	preview, dryRun               bool
	preflightID                   string
}

func parse(op string, p object) (in input, ok bool) {
	if name, preview := strings.CutPrefix(op, "preflight_"); preview {
		switch name {
		case "rule_add", "rule_replace", "rule_remove", "proxy_select", "profile_remove", "config_import", "profile_add", "profile_use", "profile_refresh":
			op, in.preview = name, true
		default:
			return
		}
	}
	schema, found := params[op]
	if in.preview {
		schema += " ?dry_run ?check_host"
		if strings.HasPrefix(op, "profile_") {
			schema += " ?expected_generation"
		}
	}
	if !found {
		return
	}
	in.op = op
	n := 0
	for _, field := range strings.Fields(schema) {
		k := strings.TrimPrefix(field, "?")
		v, exists := p[k]
		if exists {
			n++
		}
		if !exists || v == nil {
			if field != k {
				continue
			}
			return
		}
		switch k {
		case "offset", "groups_offset", "nodes_offset", "expected_generation", "after_sequence":
			number, isNumber := v.(json.Number)
			if !isNumber {
				return
			}
			value, e := strconv.ParseUint(string(number), 10, 64)
			if e != nil {
				return
			}
			switch k {
			case "expected_generation":
				in.expected = &value
			case "after_sequence":
				in.after = &value
			case "offset":
				if value > 20000 || op == "profile_list_page" && value > 1000 {
					return
				}
				in.offset = int(value)
			case "groups_offset":
				if value > 10000 {
					return
				}
				in.groups = int(value)
			case "nodes_offset":
				if value > 10000 {
					return
				}
				in.nodes = int(value)
			}
		case "wait":
			var valid bool
			in.wait, valid = v.(bool)
			if !valid {
				return
			}
		case "dry_run":
			var valid bool
			in.dryRun, valid = v.(bool)
			if !valid {
				return
			}
		case "placement":
			place, isMap := v.(object)
			if !isMap {
				return
			}
			in.change.Position, _ = place["position"].(string)
			switch in.change.Position {
			case "append", "prepend":
				if len(place) != 1 {
					return
				}
			case "before", "after":
				in.change.Anchor, _ = place["anchor"].(string)
				if len(place) != 2 || in.change.Anchor == "" {
					return
				}
			default:
				return
			}
		default:
			text, isString := v.(string)
			if !isString {
				return
			}
			switch k {
			case "mode":
				if text != "rule" && text != "global" && text != "direct" {
					return
				}
				in.mode = text
			case "local_yaml":
				if len(text) == 0 || len(text) > state.MaxLocal {
					return
				}
				in.local = text
			case "host":
				in.host = text
			case "check_host":
				if !mihomo.ValidCheckHost(text) {
					return
				}
				in.checkHost = text
			case "preflight_id":
				in.preflightID = text
			case "profile":
				in.profile = text
			case "subscription_url":
				in.url = text
			case "group":
				in.group = text
			case "node":
				in.node = text
			case "rule", "new_rule":
				in.change.Rule = text
			case "old_rule":
				in.change.Old = text
			}
		}
	}
	switch op {
	case "rule_add":
		in.change.Action = "added"
	case "rule_replace":
		in.change.Action = "replaced"
	case "rule_remove":
		in.change.Action = "removed"
	}
	return in, n == len(p)
}

// Handle accepts a validated local peer and never reflects raw inputs in errors.
func (s *Supervisor) Handle(ctx context.Context, op string, payload object, reply func(object) error) {
	switch op {
	case "log_history", "log_stats", "log_status", "log_clear", "log_config":
		result := history(ctx, s.logs.history, op, payload)
		if op == "log_config" && result["error"] == nil {
			s.event("info", "Log policy changed")
		}
		_ = reply(result)
		return
	}
	in, ok := parse(op, payload)
	if !ok {
		_ = reply(object{"error": fail("protocol_mismatch", "The IPC request is invalid")})
		return
	}
	switch op {
	case "subscribe_status", "subscribe_connections", "subscribe_summary", "subscribe_proxies":
		s.subscribe(ctx, in, reply)
		return
	case "follow_logs":
		s.follow(ctx, in.after, reply)
		return
	}
	data, e := s.execute(ctx, in)
	if e != nil {
		_ = reply(object{"error": e})
		return
	}
	_ = reply(object{"data": data})
}

func (s *Supervisor) execute(ctx context.Context, in input) (object, *failure) {
	switch in.op {
	case "tray_snapshot":
		return s.traySnapshot()
	case "config_show":
		return s.configuration()
	case "route_explain":
		return s.explain(in.host)
	case "doctor_snapshot":
		return output("status", s.doctorSnapshot(ctx)), nil
	case "get_status":
		return output("status", s.Status()), nil
	case "get_connections":
		m := s.snapshot(mihomo.MaxConnections)
		labelConnections(ctx, m, s.tailnet.Snapshot)
		return output("status", m), nil
	case "profile_list", "profile_list_page":
		return s.profilePage(in), nil
	case "rule_list", "rule_list_page":
		return s.rulePage(in)
	case "proxy_groups_page", "proxy_list", "proxy_list_page":
		return s.proxyPage(in)
	case "run_delay_probe":
		return s.manualProbe(ctx, in)
	case "latency_list", "latency_show", "delay_probe":
		return s.latency(in)
	case "log_tail":
		return s.logs.tail(in.after), nil
	case "profile_add":
		return s.add(ctx, in)
	case "profile_refresh":
		return s.refresh(ctx, in)
	}
	if in.op == "profile_use" && !in.preview {
		if !s.beginActivation() {
			return nil, &failure{"operation_unavailable", "Profile activation was superseded by a newer request", true, nil}
		}
		defer s.endActivation()
	}
	if in.change.Action != "" || in.op == "apply_change" {
		if !s.tx.TryLock() {
			return nil, busy()
		}
	} else {
		s.tx.Lock()
	}
	defer s.tx.Unlock()
	if s.transferred {
		return nil, busy()
	}
	st := s.current()
	if in.expected != nil && *in.expected != st.Generation {
		return nil, stale()
	}
	switch in.op {
	case "routing_mode":
		return s.routingMode(ctx, in, st)
	case "config_import":
		return s.importConfig(ctx, in, st)
	case "apply_change":
		return s.applyChange(ctx, in.preflightID)
	case "profile_use", "profile_remove":
		return s.editProfile(ctx, in, st)
	case "proxy_select":
		return s.selectNode(ctx, in, st)
	default:
		return s.mutate(ctx, in, st)
	}
}

func (s *Supervisor) mutate(ctx context.Context, in input, st *state.State) (object, *failure) {
	m := in.change
	if st.Active() == nil {
		return nil, fail("rules_uninitialized", "The Local Rule Set is uninitialized")
	}
	if s.applied != nil {
		m.Anchor = config.BaseRule(m.Anchor, st.ActiveID, s.applied.Targets)
		m.Old = config.BaseRule(m.Old, st.ActiveID, s.applied.Targets)
		m.Rule = config.BaseRule(m.Rule, st.ActiveID, s.applied.Targets)
	}
	next := st.Clone()
	rows, index, code := m.Apply(next.Rules)
	if code != "" {
		message := map[string]string{"rule_not_found": "The Rule String was not found", "rule_ambiguous": "The Rule String is ambiguous", "rule_already_exists": "The Rule String already exists"}[code]
		if message == "" {
			return nil, configError(config.ErrRule)
		}
		f := fail(code, message)
		if code != "rule_not_found" {
			var ids []string
			for i, text := range st.Rules {
				if text == m.Rule || code == "rule_ambiguous" && (text == m.Anchor || text == m.Old) {
					ids = append(ids, strconv.Itoa(i))
				}
			}
			f.Details = candidates("rule", ids, func(id string) string { return id })
		}
		return nil, f
	}
	result := object{"action": m.Action, "changed_rule": m.Rule, "previous_rule": optional(m.Old), "resulting_position": index}
	if in.preview && m.Action == "replaced" && m.Old == m.Rule {
		return s.preview(ctx, in, nil, result)
	}
	if in.preview && index != nil {
		if conflict, certain := config.Shadow(rows, *index); certain {
			return nil, &failure{Code: "rule_shadowed", Message: "Rule order would leave a rule unreachable. Check the conflicting Rule String and placement.", Details: object{"conflicting_rule": conflict.Text, "conflicting_position": conflict.Index}}
		} else if conflict != nil {
			result["possible_shadow"] = conflict.Text
		}
	}
	next.Rules = rows
	if m.Action != "replaced" || m.Old != m.Rule {
		if next.RulesRevision == ^uint64(0) {
			return nil, internalError()
		}
		if next.Overrides != nil {
			if len(next.Overrides.Edits) >= state.MaxRuleEdits {
				return nil, fail("operation_unavailable", "The local rule edit limit has been reached")
			}
			next.Overrides.Edits = append(next.Overrides.Edits, m.Edit())
		}
		next.RulesRevision++
	}
	c, e := s.compile(ctx, next)
	if e != nil {
		return nil, configError(e)
	}
	if in.preview {
		change := &pendingChange{next: next, config: c, result: result}
		details := maps.Clone(result)
		if m.Action != "added" {
			target := m.Old
			if m.Action == "removed" {
				target = m.Rule
			}
			details["previous_position"] = slices.Index(st.Rules, target)
		}
		return s.preview(ctx, in, change, details)
	}
	applied, f := s.transact(ctx, next, c)
	if f != nil {
		return nil, f
	}
	result["runtime_apply"] = applied
	return output("rule_mutation", result), nil
}

func (s *Supervisor) selectNode(ctx context.Context, in input, st *state.State) (object, *failure) {
	s.mu.Lock()
	view := s.view
	s.mu.Unlock()
	if view == nil {
		return nil, unavailable("The Proxy View is not ready")
	}
	g := view.Group(in.group)
	if g == nil {
		return nil, fail("proxy_group_not_found", "The Proxy Group was not found")
	}
	n, ambiguous := g.Resolve(in.node)
	if len(ambiguous) > 0 {
		return nil, &failure{"node_ambiguous", "The Node selector is ambiguous", false, candidates("node", ambiguous, func(string) string { return in.node })}
	}
	if n.ID == nil && in.preview {
		for _, member := range g.Members {
			if slices.Contains(member.Candidates, in.node) {
				return nil, fail("node_ambiguous", "This provider ID cannot be selected by name")
			}
		}
	}
	if n.ID == nil {
		return nil, fail("node_not_found", "The Node was not found")
	}
	if !g.Selectable || n.Availability != "available" {
		return nil, unavailable("The selected Node is unavailable")
	}
	if in.preview {
		if in.expected == nil {
			return nil, stale()
		}
		details := object{"group": g.Name, "group_id": g.ID, "previous_node": g.Selected, "selected_node": mihomo.Identity{ID: *n.ID, Name: n.Name}}
		saved := state.Selection{Group: g.Name, ID: *n.ID}
		if g.Selected != nil && g.Selected.ID == *n.ID && st.HasSelection(saved) {
			return s.preview(ctx, in, nil, details)
		}
		next := st.Clone()
		next.Choose(g.Name, *n.ID)
		c := &pendingChange{next: next, config: s.applied, selection: &input{op: "proxy_select", group: g.ID, node: *n.ID}, snapshot: view.Snapshot}
		return s.preview(ctx, in, c, details)
	}
	if s.core.Select(ctx, g.Name, n.Name) != nil {
		return nil, unavailable("Mihomo rejected the Node selection")
	}
	next := st.Clone()
	next.Choose(g.Name, *n.ID)
	if s.metadata(next) != nil {
		if g.Selected != nil && s.core.Select(s.ctx, g.Name, g.Selected.Name) == nil {
			return nil, fail("external_operation_failed", "The Node selection was restored after persistence failed")
		}
		s.mu.Lock()
		s.setHealth("selection_compensation", true)
		s.mu.Unlock()
		return nil, fail("external_operation_failed", "The Node selection could not be restored after persistence failed")
	}
	s.event("info", "Node selected using "+n.Name)
	selected := view.Selected(g.ID, n)
	s.mu.Lock()
	s.setHealth("selection_compensation", false)
	s.setHealth("selection_restoration", false)
	s.restore = selectionAttempts
	s.catalog(selected)
	s.mu.Unlock()
	return output("proxy_selection", object{"group_id": g.ID, "group": g.Name, "previous_node": g.Selected, "selected_node": selected.Group(g.ID).Selected, "persisted": true, "recovery": recovery("not_required", 0)}), nil
}

func page[T any](list []T, start int) []T {
	start = min(len(list), start)
	return list[start:min(start+128, len(list))]
}

func (s *Supervisor) proxyPage(in input) (object, *failure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.view
	if v == nil {
		return nil, unavailable("The Proxy View is not ready")
	}
	if in.op == "proxy_groups_page" {
		return output("group_page", object{"groups": page(v.Groups, in.offset), "total": len(v.Groups), "offset": in.offset, "snapshot_id": v.Snapshot, "runtime_generation": s.st.Generation}), nil
	}
	g := v.Group(in.group)
	if g == nil {
		return nil, fail("proxy_group_not_found", "The Proxy Group was not found")
	}
	members := slices.Clone(page(g.Members, in.nodes))
	for i, n := range members {
		if target, ok := v.URLTests[n.Name]; ok && n.Kind == "group" {
			members[i].Target = &mihomo.URLTestTarget{Identity: target, Reading: n.Reading}
			if p := s.probes.nodes[target.ID]; p != nil {
				members[i].Target.Reading = p.reading
			}
		} else if n.ID != nil {
			if p := s.probes.nodes[*n.ID]; p != nil {
				members[i].Reading = p.reading
			}
		}
	}
	result := object{"runtime_generation": s.st.Generation, "group": g, "groups": page(v.Groups, in.groups), "nodes": members}
	result["snapshot_id"] = v.Snapshot
	result["groups_total"] = len(v.Groups)
	result["groups_offset"] = in.groups
	result["nodes_total"] = len(g.Members)
	result["nodes_offset"] = in.nodes
	return output("proxy_page", result), nil
}

func (s *Supervisor) rulePage(in input) (object, *failure) {
	st := s.current()
	rules := page(st.Rules, in.offset)
	rows := make([]config.Rule, len(rules))
	for i, text := range rules {
		r, e := config.ParseRule(in.offset+i, text)
		if e != nil {
			return nil, internalError()
		}
		rows[i] = r
	}
	result := object{"mode": st.Mode, "runtime_generation": st.Generation, "initialized": st.RulesRevision != 0, "revision": optional(st.RulesRevision), "rules": rows}
	result["total"] = len(st.Rules)
	result["offset"] = in.offset
	return output("rule_page", result), nil
}
