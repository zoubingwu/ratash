package main

import (
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/ui"
)

// Mirror the Rule String preview in internal/config/rules.go. The Supervisor still
// parses, validates and applies the complete, unmodified Rule String.
func target(value string) string {
	if len(value) > 16<<10 {
		return ""
	}
	kind, rest, ok := strings.Cut(value, ",")
	if !ok {
		return ""
	}
	first := func(s string) string { v, _, _ := strings.Cut(s, ","); return strings.TrimSpace(v) }
	switch strings.TrimSpace(kind) {
	case "MATCH":
		return first(rest)
	case "AND", "NOT", "OR", "SUB-RULE":
		depth := 0
		escaped, class := false, false
		for i, ch := range rest {
			switch {
			case escaped:
				escaped = false
			case ch == '\\':
				escaped = true
			case ch == '[':
				class = true
			case ch == ']':
				class = false
			case class:
				continue
			case ch == '(':
				depth++
			case ch == ')':
				depth--
				if depth < 0 {
					return ""
				}
				if depth == 0 {
					tail, ok := strings.CutPrefix(strings.TrimSpace(rest[i+1:]), ",")
					if !ok {
						return ""
					}
					return first(tail)
				}
			case depth == 0 && !unicode.IsSpace(ch):
				return ""
			}
		}
	case "DOMAIN-REGEX", "PROCESS-PATH-REGEX", "PROCESS-NAME-REGEX":
		for {
			i := strings.LastIndexByte(rest, ',')
			if i < 0 || strings.TrimSpace(rest[:i]) == "" {
				return ""
			}
			v := strings.TrimSpace(rest[i+1:])
			if (v != "no-resolve" && v != "src") || !strings.Contains(rest[:i], ",") {
				return v
			}
			rest = rest[:i]
		}
	case "DOMAIN", "DOMAIN-KEYWORD", "DOMAIN-SUFFIX", "DOMAIN-WILDCARD", "DSCP", "DST-PORT",
		"GEOIP", "GEOSITE", "IN-NAME", "IN-PORT", "IN-TYPE", "IN-USER", "IP-ASN", "IP-CIDR", "IP-CIDR6",
		"IP-SUFFIX", "NETWORK", "PROCESS-NAME", "PROCESS-NAME-WILDCARD", "PROCESS-PATH", "PROCESS-PATH-WILDCARD",
		"REMATCH-NAME", "RULE-SET", "SRC-GEOIP", "SRC-IP-ASN", "SRC-IP-CIDR", "SRC-IP-SUFFIX", "SRC-PORT", "UID":
		payload, tail, ok := strings.Cut(rest, ",")
		if ok && strings.TrimSpace(payload) != "" {
			return first(tail)
		}
	}
	return ""
}

func (d *desktop) openRule(op string, r rule) {
	if d.rules == nil || d.loadError != "" || d.busy() {
		return
	}
	title, draft := "Insert rule", ""
	switch op {
	case "rule_replace":
		title, draft = "Edit rule", r.Text
	case "rule_remove":
		title, draft = "Delete rule?", r.Text
	}
	d.sheet = &sheet{op: op, title: title, draft: draft, old: r.Text, position: strconv.Itoa(r.Index + 1), count: len(d.rules), key: d.status.key(), width: 504}
}

func (d *desktop) rulePage(c *ui.Context) {
	p := d.palette
	badge := ""
	if d.rules != nil {
		badge = strconv.Itoa(len(d.matches))
	}
	d.header(c, "Rules", badge, func() {
		d.search(c, "Search rules", 202)
		d.button(c, "Insert rule", "plus", "", primary|off(d.rules == nil || d.busy())).OnClick(func() { d.openRule("rule_add", rule{Index: len(d.rules)}) })
	})
	d.loadIssue(c)
	if d.rules == nil {
		return
	}
	if len(d.matches) == 0 {
		title := "No local rules"
		if d.query != "" {
			title = "No matching rules"
		}
		d.empty(c, "rules", title, "", nil)
	} else {
		d.panel(c, 54, func(i int) {
			r := d.rules[i]
			d.listRow(c, 54).Children(func() {
				line(c, strconv.Itoa(i+1), 12, 400, p.muted).Width(45).PaddingLeft(1)
				ui.Column(c).Grow(2).MinWidth(0).Gap(3).PaddingRight(12).Tooltip(r.Text).Children(func() {
					label := r.Value
					if r.Kind == "MATCH" {
						label = "All traffic"
					} else if label == "" {
						label = r.Kind
					}
					line(c, label, 14, 570, p.ink)
					line(c, r.Kind, 11, 400, p.muted)
				})
				color := p.secondary
				if r.Validation != "valid" {
					color = p.orange
				}
				line(c, r.Target, 13, 400, color).Grow(1)
				row(c, 3).Width(89).Justify(ui.End).Children(func() {
					d.button(c, "", "plus", "Insert before", small|quiet).OnClick(func() { d.openRule("rule_add", r) })
					d.button(c, "", "edit", "Edit rule", small|quiet).OnClick(func() { d.openRule("rule_replace", r) })
					d.button(c, "", "trash", "Delete rule", small|quiet).OnClick(func() { d.openRule("rule_remove", r) })
				})
			})
		})
	}
	line(c, "Local rules replace subscription rules. The first match wins.", 12, 400, p.muted).PaddingX(26).PaddingBottom(16)
}

func (d *desktop) ruleEditor(c *ui.Context, s *sheet) {
	p := d.palette
	adding, removing := s.op == "rule_add", s.op == "rule_remove"
	if removing {
		ui.Text(c, s.draft).Font("Menlo").FontSize(13).TextColor(p.ink).FixedLineHeight(19).MaxLines(5)
	} else {
		d.input(c, "Rule string", &s.draft).Placeholder("DOMAIN,example.com,DIRECT").AutoFocus().MaxLength(16384).Font("Menlo")
	}
	pos, _ := strconv.Atoi(s.position)
	valid := pos > 0 && pos <= s.count+1 && strings.Trim(s.position, "0123456789") == ""
	if adding {
		row(c, 10).Children(func() {
			line(c, "Position", 13, 400, p.muted).Width(104)
			d.input(c, "Position", &s.position).MaxLength(5).Width(70)
			color := p.muted
			if !valid {
				color = p.red
			}
			line(c, "of "+strconv.Itoa(s.count+1), 13, 400, color)
		})
	} else {
		d.field(c, "Position", s.position, p.ink)
	}
	policy := target(s.draft)
	if policy != "" {
		d.field(c, "Target", policy, p.blue)
	} else if s.draft != "" {
		d.field(c, "Target", "Invalid rule string", p.muted)
	} else {
		d.field(c, "Target", "—", p.muted)
	}
	stale := d.status.key() != s.key
	if stale {
		s.err = "The configuration changed. Close this editor and reopen the rule."
	}
	label := "Save and apply"
	if removing {
		label = "Delete"
	}
	if d.busy() {
		label = "Applying…"
	}
	blocked := stale || !valid || !removing && (policy == "" || !adding && s.draft == s.old)
	d.actions(c, s, label, blocked, removing, func() {
		a := action{op: s.op, generation: s.key.generation, rule: s.draft, old: s.old}
		if adding && pos <= s.count {
			if len(d.rules) != s.count {
				s.err = "That position has changed. Reopen the list and try again."
				return
			}
			a.before = d.rules[pos-1].Text
		}
		d.run(a, func() { d.sheet = nil })
	})
}
