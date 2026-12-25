package config

import (
	"maps"
	"slices"
	"strings"

	"github.com/zoubingwu/ratash/internal/state"
	"go.yaml.in/yaml/v3"
)

// Each subscription owns a namespace. Only the base supplies global options,
// rule providers and rules. Local references may name any qualified target.
type namespace struct {
	prefix             string
	targets, providers map[string]string
}

func (ns namespace) resolve(name string) string {
	if mapped, ok := ns.targets[name]; ok {
		return mapped
	}
	return name
}

func (ns namespace) rule(text string) string {
	r, err := ParseRule(0, text)
	if err != nil || r.Kind == "SUB-RULE" {
		return text
	}
	name := ns.resolve(r.Target)
	if name == r.Target {
		return text
	}
	// Walk from the right so commas in regexes and logical expressions survive.
	end := len(text)
	for range r.Params {
		end = strings.LastIndexByte(text[:end], ',')
	}
	start := strings.LastIndexByte(text[:end], ',') + 1
	field := text[start:end]
	return text[:start] + strings.Replace(field, r.Target, name, 1) + text[end:]
}

func (ns namespace) dialer(item doc) {
	if name := value(item, "dialer-proxy"); name != "" {
		item["dialer-proxy"] = ns.resolve(name)
	}
}

func merge(dst, src doc) {
	for k, v := range src {
		before, _ := dst[k].(doc)
		after, _ := v.(doc)
		if before != nil && after != nil {
			merge(before, after)
		} else {
			dst[k] = v
		}
	}
}

type catalog struct {
	proxies, groups []any
	providers       doc
	remaining       int
}

func providerPath(p doc, id string) error {
	if value(p, "type") != "file" {
		return nil
	}
	path := strings.TrimPrefix(value(p, "path"), "./")
	if !ValidPath(path) {
		return ErrPath
	}
	p["path"] = "profile-" + id + "/" + path
	return nil
}

func (c *catalog) add(m doc, id string) (namespace, error) {
	ns := namespace{id + "::", map[string]string{}, map[string]string{}}
	proxies, err := records(m["proxies"])
	if err != nil {
		return ns, err
	}
	groups, err := records(m["proxy-groups"])
	if err != nil {
		return ns, err
	}
	if len(groups)+len(c.groups) >= 10000 || len(proxies)+len(c.proxies) > 10000 {
		return ns, ErrInvalid
	}
	for _, row := range slices.Concat(proxies, groups) {
		name := value(row, "name")
		switch name {
		case "DIRECT", "GLOBAL", "REJECT", "REJECT-DROP", "PASS", "PASS-RULE", "COMPATIBLE":
			return ns, ErrInvalid
		}
		ns.targets[name] = ns.prefix + name
		row["name"] = ns.targets[name]
	}
	for _, p := range proxies {
		ns.dialer(p)
		c.proxies = append(c.proxies, p)
	}
	providers, _ := m["proxy-providers"].(doc)
	for name, raw := range providers {
		p, ok := raw.(doc)
		if !ok || name == "" {
			return ns, ErrInvalid
		}
		if err := providerPath(p, id); err != nil {
			return ns, err
		}
		ns.providers[name] = ns.prefix + name
		c.providers[ns.providers[name]] = p
		if proxy := value(p, "proxy"); proxy != "" {
			p["proxy"] = ns.resolve(proxy)
		}
		override, _ := p["override"].(doc)
		if override == nil {
			override = doc{}
			p["override"] = override
		}
		ns.dialer(override)
		override["additional-prefix"] = ns.prefix + value(override, "additional-prefix")
		payload, err := records(p["payload"])
		if err != nil {
			return ns, err
		}
		for _, node := range payload {
			ns.dialer(node)
		}
	}
	for _, g := range groups {
		members, err := list(g["proxies"])
		if err != nil {
			return ns, err
		}
		uses, err := list(g["use"])
		if err != nil {
			return ns, err
		}
		for i, name := range members {
			members[i] = ns.resolve(name)
		}
		for i, name := range uses {
			if target, ok := ns.providers[name]; ok {
				uses[i] = target
			}
		}
		// Mihomo's include-all would otherwise import unrelated subscriptions.
		if g["include-all"] == true || g["include-all-proxies"] == true {
			for _, p := range proxies {
				name := value(p, "name")
				c.remaining -= len(name) + 8
				if c.remaining < 0 {
					return ns, ErrInvalid
				}
				members = append(members, name)
			}
		}
		if g["include-all"] == true || g["include-all-providers"] == true {
			for _, name := range slices.Sorted(maps.Values(ns.providers)) {
				c.remaining -= len(name) + 8
				if c.remaining < 0 {
					return ns, ErrInvalid
				}
				uses = append(uses, name)
			}
		}
		for _, key := range []string{"include-all", "include-all-proxies", "include-all-providers"} {
			delete(g, key)
		}
		if len(members) > 0 {
			g["proxies"] = members
		}
		if len(uses) > 0 {
			g["use"] = uses
		}
		c.groups = append(c.groups, g)
	}
	if id == "local" && len(proxies) > 0 && len(groups) == 0 {
		if len(c.groups)+1 >= 10000 {
			return ns, ErrInvalid
		}
		names := make([]string, len(proxies))
		for i, p := range proxies {
			names[i] = value(p, "name")
		}
		c.groups = append(c.groups, doc{"name": "local::Local nodes", "type": "select", "proxies": names})
	}
	for _, key := range []string{"proxy-providers", "proxies", "proxy-groups"} {
		delete(m, key)
	}
	return ns, nil
}

func (ns namespace) resolver(raw any) any {
	switch v := raw.(type) {
	case []any:
		for i, address := range v {
			v[i] = ns.resolver(address)
		}
	case string:
		url, fragment, found := strings.Cut(v, "#")
		if found {
			target, _, _ := strings.Cut(fragment, "&")
			if mapped, ok := ns.targets[target]; ok {
				return url + "#" + mapped + strings.TrimPrefix(fragment, target)
			}
		}
	}
	return raw
}

func (ns namespace) routing(m doc, id string) ([]string, error) {
	rules, err := profileRules(m)
	if err != nil {
		return nil, err
	}
	for i, text := range rules {
		rules[i] = ns.rule(text)
	}
	sub, _ := m["sub-rules"].(doc)
	for name, raw := range sub {
		rows, err := list(raw)
		if err != nil {
			return nil, err
		}
		for i, text := range rows {
			rows[i] = ns.rule(text)
		}
		sub[name] = rows
	}
	providers, _ := m["rule-providers"].(doc)
	for _, raw := range providers {
		p, _ := raw.(doc)
		if err := providerPath(p, id); err != nil {
			return nil, err
		}
		if name := value(p, "proxy"); name != "" {
			p["proxy"] = ns.resolve(name)
		}
	}
	dns, _ := m["dns"].(doc)
	for _, key := range []string{"nameserver", "fallback", "proxy-server-nameserver", "direct-nameserver"} {
		if raw, ok := dns[key]; ok {
			dns[key] = ns.resolver(raw)
		}
	}
	for _, key := range []string{"nameserver-policy", "proxy-server-nameserver-policy"} {
		policy, _ := dns[key].(doc)
		for domain, raw := range policy {
			policy[domain] = ns.resolver(raw)
		}
	}
	return rules, nil
}

func Compose(st *state.State, snapshot func(*state.Profile) ([]byte, error), ep Endpoint) (*Config, error) {
	return compose(st, snapshot, ep, false)
}

func compose(st *state.State, snapshot func(*state.Profile) ([]byte, error), ep Endpoint, legacyDNS bool) (*Config, error) {
	var base doc
	var source namespace
	cat := catalog{providers: doc{}, remaining: 64 << 20}
	budget := 64 << 20
	// Preserve each source's group order and start the picker at the base.
	profiles := slices.Clone(st.Profiles)
	if i := slices.IndexFunc(profiles, func(p state.Profile) bool { return p.ID == st.ActiveID }); i > 0 {
		active := profiles[i]
		copy(profiles[1:i+1], profiles[:i])
		profiles[0] = active
	}
	for i := range profiles {
		p := &profiles[i]
		raw, err := snapshot(p)
		if err != nil {
			return nil, err
		}
		budget -= len(raw)
		if budget < 0 {
			return nil, ErrInvalid
		}
		m, err := parse(raw)
		if err != nil {
			return nil, err
		}
		// Validate source shapes before rewriting or dropping fields.
		if err = validateCatalog(m); err != nil {
			return nil, err
		}
		ns, err := cat.add(m, p.ID)
		if err != nil {
			return nil, err
		}
		if p.ID == st.ActiveID {
			base, source = m, ns
		}
	}
	if base == nil {
		return nil, ErrInvalid
	}
	local := doc{}
	if len(st.Local) > 0 {
		var err error
		local, err = parse(st.Local)
		if err != nil {
			return nil, err
		}
		if err = validateCatalog(local); err != nil {
			return nil, err
		}
	}
	own, err := cat.add(local, "local")
	if err != nil {
		return nil, err
	}
	rules, err := source.routing(base, st.ActiveID)
	if err != nil {
		return nil, err
	}
	extra, err := own.routing(local, "local")
	if err != nil {
		return nil, err
	}
	delete(local, "rules")
	merge(base, local)
	// An explicit DNS policy is independent. Otherwise inherit the merged
	// outbound policy before applying the dual-stack defaults.
	if !legacyDNS && base["ipv6"] == false {
		dns, _ := base["dns"].(doc)
		if _, present := base["dns"]; !present {
			dns = doc{}
			base["dns"] = dns
		}
		if _, explicit := dns["ipv6"]; dns != nil && !explicit {
			dns["ipv6"] = false
		}
	}
	if len(cat.proxies) > 0 {
		base["proxies"] = cat.proxies
	}
	if len(cat.groups) > 0 {
		base["proxy-groups"] = cat.groups
	}
	if len(cat.providers) > 0 {
		base["proxy-providers"] = cat.providers
	}
	if st.Overrides == nil {
		if len(extra) > 0 {
			return nil, ErrInvalid
		}
		rules = slices.Clone(st.Rules)
		for i, text := range rules {
			rules[i] = source.rule(text)
		}
	} else {
		edits := slices.Clone(st.Overrides.Edits)
		for i, e := range edits {
			edits[i].Target = source.rule(e.Target)
			edits[i].Rule = source.rule(e.Rule)
		}
		rules, err = overlay(slices.Concat(extra, rules), edits)
		if err != nil {
			return nil, err
		}
	}
	base["rules"] = rules
	raw, err := yaml.Marshal(base)
	if err != nil {
		return nil, ErrInvalid
	}
	return compile(raw, nil, nil, ep, true)
}

func validateCatalog(m doc) error {
	for _, key := range []string{"proxies", "proxy-groups", "proxy-providers"} {
		if raw, ok := m[key]; ok {
			if err := policy()[key].validate(raw); err != nil {
				return err
			}
		}
	}
	return nil
}

// Accept older CLI callers' unqualified base targets as well as exact names.
func BaseRule(text, id string, targets map[string]bool) string {
	r, err := ParseRule(0, text)
	if err != nil || !targets[id+"::"+r.Target] {
		return text
	}
	return (namespace{targets: map[string]string{r.Target: id + "::" + r.Target}}).rule(text)
}

// WithMode changes only the top-level override, retaining comments and aliases.
func WithMode(local []byte, mode string) ([]byte, error) {
	if mode != "global" && mode != "direct" && mode != "rule" {
		return nil, ErrInvalid
	}
	if len(local) == 0 {
		return []byte("mode: " + mode + "\n"), nil
	}
	var tree yaml.Node
	if yaml.Unmarshal(local, &tree) != nil || len(tree.Content) != 1 || tree.Content[0].Kind != yaml.MappingNode {
		return nil, ErrInvalid
	}
	root := tree.Content[0]
	for i := 0; i < len(root.Content); i += 2 {
		if root.Content[i].Value == "mode" {
			v := root.Content[i+1]
			if v.Anchor != "" {
				return nil, ErrInvalid
			}
			v.Kind, v.Tag, v.Value, v.Alias = yaml.ScalarNode, "!!str", mode, nil
			return yaml.Marshal(&tree)
		}
	}
	root.Content = append(root.Content, &yaml.Node{Kind: yaml.ScalarNode, Value: "mode"}, &yaml.Node{Kind: yaml.ScalarNode, Value: mode})
	return yaml.Marshal(&tree)
}
