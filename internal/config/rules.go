package config

import (
	"errors"
	"slices"
	"strings"
	"unicode/utf8"
)

type Rule struct {
	Index      int      `json:"index"`
	Text       string   `json:"rule_string"`
	Kind       string   `json:"rule_type"`
	Payload    *string  `json:"payload"`
	Target     string   `json:"policy_target"`
	Params     []string `json:"params"`
	Validation string   `json:"policy_target_validation"`
}

var ErrRule = errors.New("invalid routing rule")
var ErrTarget = errors.New("policy target is unavailable")

func ParseRule(index int, text string) (Rule, error) {
	kind, tail, ok := strings.Cut(text, ",")
	r := Rule{Index: index, Text: text, Kind: strings.TrimSpace(kind), Params: []string{}, Validation: "valid"}
	if !ok || len(text) > 16<<10 || !utf8.ValidString(text) || strings.ContainsRune(text, 0) {
		return Rule{}, ErrRule
	}
	var payload string
	switch r.Kind {
	case "MATCH":
	case "AND", "OR", "NOT", "SUB-RULE":
		tail = strings.TrimSpace(tail)
		end := expressionEnd(tail)
		if end < 0 {
			return Rule{}, ErrRule
		}
		payload = tail[:end]
		tail, ok = strings.CutPrefix(strings.TrimSpace(tail[end:]), ",")
	case "DOMAIN-REGEX", "PROCESS-NAME-REGEX", "PROCESS-PATH-REGEX":
		end := strings.LastIndexByte(tail, ',')
		for limit := len(tail); end > 0; {
			part := strings.TrimSpace(tail[end+1 : limit])
			before := strings.LastIndexByte(tail[:end], ',')
			if before < 0 || part != "src" && part != "no-resolve" {
				break
			}
			limit, end = end, before
		}
		if end < 0 {
			return Rule{}, ErrRule
		}
		payload, tail = tail[:end], tail[end+1:]
	case "DOMAIN", "DOMAIN-KEYWORD", "DOMAIN-SUFFIX", "DOMAIN-WILDCARD", "DSCP", "DST-PORT", "GEOIP", "GEOSITE", "IN-NAME", "IN-PORT", "IN-TYPE", "IN-USER", "IP-ASN", "IP-CIDR", "IP-CIDR6", "IP-SUFFIX", "NETWORK", "PROCESS-NAME", "PROCESS-NAME-WILDCARD", "PROCESS-PATH", "PROCESS-PATH-WILDCARD", "REMATCH-NAME", "RULE-SET", "SRC-GEOIP", "SRC-IP-ASN", "SRC-IP-CIDR", "SRC-IP-SUFFIX", "SRC-PORT", "UID":
		payload, tail, ok = strings.Cut(tail, ",")
	default:
		return Rule{}, ErrRule
	}
	if r.Kind != "MATCH" {
		payload = strings.TrimSpace(payload)
		if !ok || payload == "" {
			return Rule{}, ErrRule
		}
		r.Payload = &payload
	}
	fields := strings.Split(tail, ",")
	for i := range fields {
		fields[i] = strings.TrimSpace(fields[i])
	}
	if fields[0] == "" {
		return Rule{}, ErrRule
	}
	r.Target = fields[0]
	r.Params = fields[1:]
	return r, nil
}
func expressionEnd(s string) int {
	if !strings.HasPrefix(s, "(") {
		return -1
	}
	depth := 0
	escaped, bracket := false, false
	for i, c := range s {
		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '[':
			bracket = true
		case c == ']':
			bracket = false
		case bracket:
		case c == '(':
			depth++
		case c == ')':
			depth--
			if depth == 0 {
				return i + 1
			}
		}
	}
	return -1
}

type Mutation struct {
	Action, Rule, Old, Position, Anchor string
}

func (m Mutation) Apply(rules []string) ([]string, *int, string) {
	find := func(text string) (int, string) {
		if len(text) > 16<<10 {
			return -1, "usage"
		}
		i := slices.Index(rules, text)
		if i < 0 {
			return -1, "rule_not_found"
		}
		if slices.Contains(rules[i+1:], text) {
			return -1, "rule_ambiguous"
		}
		return i, ""
	}
	if m.Action != "removed" {
		if _, err := ParseRule(0, m.Rule); err != nil {
			return nil, nil, "usage"
		}
	}
	var i int
	var code string
	switch m.Action {
	case "added":
		switch m.Position {
		case "prepend":
		case "append":
			i = len(rules)
		case "before", "after":
			i, code = find(m.Anchor)
			if code != "" {
				return nil, nil, code
			}
			if m.Position == "after" {
				i++
			}
		default:
			return nil, nil, "usage"
		}
		if slices.Contains(rules, m.Rule) {
			return nil, nil, "rule_already_exists"
		}
		if len(rules) >= 20000 {
			return nil, nil, "usage"
		}
		rules = slices.Insert(rules, i, m.Rule)
	case "replaced":
		i, code = find(m.Old)
		if code != "" {
			return nil, nil, code
		}
		if m.Old == m.Rule {
			return rules, &i, ""
		}
		if slices.Contains(rules, m.Rule) {
			return nil, nil, "rule_already_exists"
		}
		rules[i] = m.Rule
	case "removed":
		i, code = find(m.Rule)
		if code != "" {
			return nil, nil, code
		}
		return slices.Delete(rules, i, i+1), nil, ""
	default:
		return nil, nil, "usage"
	}
	return rules, &i, ""
}
