package control

import (
	"strings"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
)

// Explain only observations from the current connection stream. The separate
// static candidates are useful anchors, even when a provider decides routing.
func (s *Supervisor) explain(host string) (object, *failure) {
	if host == "" || len(host) > 512 || strings.ContainsAny(host, " /\\?#@\r\n\t") {
		return nil, fail("usage", "Expected a destination host")
	}
	s.mu.Lock()
	st, flows, at, health := s.st, s.telemetry.flows, s.telemetry.flowsAt, s.telemetry.streams["connections"]
	s.mu.Unlock()
	if health == "" {
		health = "disconnected"
	}
	if health == "healthy" && time.Now().UnixMilli()-at > 10000 {
		health = "stale"
	}
	const limit = 8
	evidence := "unknown"
	observed := []object{}
	candidates := []config.Rule{}
	truncated := flows.Count > len(flows.Rows)
	if health == "healthy" {
		for _, flow := range flows.Rows {
			if flow.Host == nil || !strings.EqualFold(strings.TrimSuffix(*flow.Host, "."), strings.TrimSuffix(host, ".")) {
				continue
			}
			if len(observed) == limit {
				truncated = true
				break
			}
			payload := ""
			if flow.Payload != nil {
				payload = *flow.Payload
			}
			observed = append(observed, object{"id": flow.ID, "network": flow.Network, "destination_port": flow.Port, "rule": flow.Rule, "rule_payload": payload, "chains": flow.Chains})
			evidence = "observed"
		}
	}
	// Mihomo reports e.g. DomainSuffix for DOMAIN-SUFFIX. A repeated
	// type/payload pair cannot establish the exact Local Rule Set position.
	ruleKey := func(kind string) string { return strings.ReplaceAll(strings.ToUpper(kind), "-", "") }
	nested := false
	for i, text := range st.Rules {
		if st.Mode == "global" || st.Mode == "direct" {
			break
		}
		r, err := config.ParseRule(i, text)
		if err != nil {
			return nil, internalError()
		}
		if r.Kind == "SUB-RULE" {
			nested = true
		}
		if r.Kind == "MATCH" || r.CoversDomain(host, false) {
			if len(candidates) < limit {
				candidates = append(candidates, r)
			} else {
				truncated = true
			}
		}
		payload := ""
		if r.Payload != nil {
			payload = *r.Payload
		}
		for _, o := range observed {
			if ruleKey(o["rule"].(string)) != ruleKey(r.Kind) || payload != o["rule_payload"] {
				continue
			}
			if _, seen := o["local_rule"]; seen {
				o["local_rule"] = nil
			} else {
				o["local_rule"] = r
			}
		}
	}
	// A connection reports no parent for a match inside a sub-rule.
	// Preserve the observation without guessing a top-level rule index.
	if nested {
		for _, o := range observed {
			delete(o, "local_rule")
		}
	}
	return output("route", object{"host": host, "evidence": evidence, "runtime_generation": optional(st.Generation), "revision": optional(st.RulesRevision), "stream_health": health, "observed_at_unix_ms": optional(at), "observations": observed, "static_candidates": candidates, "truncated": truncated}), nil
}
