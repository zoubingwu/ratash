// Package config owns Effective Configuration composition and independent
// validation of the bytes accepted by the privileged Core service.
package config

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/netip"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"unicode/utf8"

	pinned "github.com/zoubingwu/ratash/fixtures/mihomo/v1.19.35"
	"github.com/zoubingwu/ratash/internal/state"
	"go.yaml.in/yaml/v3"
)

type doc = map[string]any
type Endpoint struct{ Path, Secret string }
type Config struct {
	Mode         string
	DNSIPv6      bool
	Fake4, Fake6 netip.Prefix
	YAML         []byte
	Rules        []string
	Order        []string
	Files        []string
	Targets      map[string]bool
	Needs        Needs
}
type Needs struct{ Country, Site, ASN, GeoIP bool }

var Offline = Needs{Country: true, Site: true}
var ErrInvalid = errors.New("unsupported or invalid Profile configuration")
var ErrPath = errors.New("invalid provider path")

type field struct {
	Kind, Discriminator string
	Fields, Common      map[string]field
	Item, Value         *field
	Required            []string
	Variants            map[string]map[string]field
	VariantRequired     map[string][]string `yaml:"variant-required"`
}

var policy = sync.OnceValue(func() map[string]field {
	var p struct {
		Top map[string]field `yaml:"top-level"`
	}
	if yaml.Unmarshal(pinned.Policy, &p) != nil || len(p.Top) == 0 {
		panic("invalid bundled configuration policy")
	}
	return p.Top
})

func parse(data []byte) (doc, error) {
	if len(data) == 0 || len(data) > 64<<20 || !utf8.Valid(data) {
		return nil, ErrInvalid
	}
	var tree yaml.Node
	d := yaml.NewDecoder(bytes.NewReader(data))
	if d.Decode(&tree) != nil || d.Decode(&yaml.Node{}) != io.EOF {
		return nil, ErrInvalid
	}
	budget := 64 << 20
	if !checkTree(&tree, 0, &budget) {
		return nil, ErrInvalid
	}
	var m doc
	if tree.Decode(&m) != nil || m == nil {
		return nil, ErrInvalid
	}
	return m, nil
}
func checkTree(n *yaml.Node, depth int, budget *int) bool {
	// Measure expanded aliases before decoding or marshaling their contents.
	if n.Kind == yaml.AliasNode {
		n = n.Alias
	}
	*budget -= 1 + len(n.Value)
	if depth > 64 || *budget < 0 {
		return false
	}
	for i, x := range n.Content {
		if n.Kind == yaml.MappingNode && i%2 == 0 && x.ShortTag() != "!!str" && x.ShortTag() != "!!merge" {
			return false
		}
		if !checkTree(x, depth+1, budget) {
			return false
		}
	}
	return true
}
func strip(m doc, fields map[string]field) error {
	for k, v := range m {
		f, ok := fields[strings.ToLower(k)]
		if !ok {
			continue
		}
		if strings.HasPrefix(f.Kind, "managed-") {
			delete(m, k)
			continue
		}
		if k != strings.ToLower(k) {
			return ErrInvalid
		}
		if err := f.validate(v); err != nil {
			return err
		}
	}
	return nil
}

// Apply the pinned schema only at fields consumed by the Wrapper. Unknown
// Mihomo options pass through unchanged to the bundled Core validator.
func (f field) validate(v any) error {
	switch f.Kind {
	case "string":
		if _, ok := v.(string); !ok {
			return ErrInvalid
		}
	case "sequence":
		items, ok := v.([]any)
		if !ok {
			return ErrInvalid
		}
		for _, item := range items {
			if err := f.Item.validate(item); err != nil {
				return err
			}
		}
	case "named-map":
		m, ok := v.(doc)
		if !ok {
			return ErrInvalid
		}
		for name, item := range m {
			if name == "" {
				return ErrInvalid
			}
			if err := f.Value.validate(item); err != nil {
				return err
			}
		}
	case "mapping", "discriminated":
		m, ok := v.(doc)
		if !ok {
			return ErrInvalid
		}
		for _, key := range f.Required {
			if _, ok := m[key]; !ok {
				return ErrInvalid
			}
		}
		if f.Kind == "mapping" {
			return strip(m, f.Fields)
		}
		kind := value(m, f.Discriminator)
		variant, ok := f.Variants[kind]
		if !ok {
			return ErrInvalid
		}
		for _, key := range f.VariantRequired[kind] {
			if _, ok := m[key]; !ok {
				return ErrInvalid
			}
		}
		for k := range m {
			for _, other := range f.Variants {
				if _, reserved := other[strings.ToLower(k)]; reserved {
					if _, allowed := variant[k]; !allowed {
						return ErrInvalid
					}
				}
			}
		}
		if err := strip(m, f.Common); err != nil {
			return err
		}
		return strip(m, variant)
	default:
		return ErrInvalid
	}
	return nil
}
func value(m doc, k string) string { s, _ := m[k].(string); return s }
func list(v any) ([]string, error) {
	if v == nil {
		return []string{}, nil
	}
	a, ok := v.([]any)
	if !ok {
		return nil, ErrInvalid
	}
	out := make([]string, len(a))
	for i, x := range a {
		var ok bool
		if out[i], ok = x.(string); !ok {
			return nil, ErrInvalid
		}
	}
	return out, nil
}
func records(v any) ([]doc, error) {
	if v == nil {
		return nil, nil
	}
	a, ok := v.([]any)
	if !ok {
		return nil, ErrInvalid
	}
	out := make([]doc, len(a))
	for i, x := range a {
		m, ok := x.(doc)
		if !ok || value(m, "name") == "" || value(m, "type") == "" {
			return nil, ErrInvalid
		}
		out[i] = m
	}
	return out, nil
}
func ValidPath(path string) bool {
	if !filepath.IsLocal(path) || strings.ContainsAny(path, "\\:\x00") || filepath.ToSlash(filepath.Clean(path)) != path || path == "." {
		return false
	}
	first, _, _ := strings.Cut(strings.ToLower(path), "/")
	switch first {
	case "config.yaml", "ratash-mihomo", "ratash-mihomo.exe", "country.mmdb", "asn.mmdb", "geoip.dat", "geosite.dat", "cache.db", "manifest.json":
		return false
	}
	return true
}
func providers(m doc, kind string, c *Config) (doc, error) {
	raw := m[kind+"-providers"]
	if raw == nil {
		return nil, nil
	}
	providers, ok := raw.(doc)
	if !ok {
		return nil, ErrInvalid
	}
	for name, r := range providers {
		item, ok := r.(doc)
		if !ok || name == "" {
			return nil, ErrInvalid
		}
		switch value(item, "type") {
		case "file":
			path := strings.TrimPrefix(value(item, "path"), "./")
			if !ValidPath(path) {
				return nil, ErrPath
			}
			item["path"] = path
			c.Files = append(c.Files, path)
		case "http":
			address := value(item, "url")
			if !state.ValidURL(address) {
				return nil, ErrInvalid
			}
			item["path"] = fmt.Sprintf("providers/%s/%x.yaml", kind, sha256.Sum256([]byte(kind+"\x00"+name+"\x00"+address)))
		case "inline":
			// The pinned schema has already validated the payload.
		default:
			return nil, ErrInvalid
		}
	}
	return providers, nil
}
func (c *Config) validate(m doc) error {
	known := map[string]bool{}
	for _, name := range strings.Fields("COMPATIBLE DIRECT PASS PASS-RULE REJECT REJECT-DROP") {
		known[name] = true
	}
	proxies, e := records(m["proxies"])
	if e != nil {
		return e
	}
	groups, e := records(m["proxy-groups"])
	if e != nil {
		return e
	}
	for _, p := range proxies {
		name := value(p, "name")
		if known[name] || name == "GLOBAL" {
			return ErrInvalid
		}
		known[name] = true
	}
	for _, g := range groups {
		name := value(g, "name")
		if known[name] {
			return ErrInvalid
		}
		known[name] = true
		c.Order = append(c.Order, name)
	}
	known["GLOBAL"] = true
	c.Targets = known
	dialers := make(map[string]string)
	for _, p := range proxies {
		if name := value(p, "dialer-proxy"); name != "" {
			if !known[name] {
				return ErrTarget
			}
			dialers[value(p, "name")] = name
		}
	}
	// A dialer must eventually terminate, even when several local hops refer to each other.
	for start := range dialers {
		var path []string
		for name := start; name != ""; {
			next, exists := dialers[name]
			if !exists {
				break
			}
			if next == "" {
				return ErrTarget
			}
			path = append(path, name)
			dialers[name] = ""
			name = next
		}
		for _, name := range path {
			delete(dialers, name)
		}
	}
	sources, e := providers(m, "proxy", c)
	if e != nil {
		return e
	}
	rules, e := providers(m, "rule", c)
	if e != nil {
		return e
	}
	slices.Sort(c.Files)
	c.Files = slices.Compact(c.Files)
	for _, g := range groups {
		ns, e := list(g["proxies"])
		if e != nil {
			return e
		}
		for _, n := range ns {
			if !known[n] {
				return ErrTarget
			}
		}
		uses, e := list(g["use"])
		if e != nil {
			return e
		}
		for _, n := range uses {
			if sources[n] == nil {
				return ErrTarget
			}
		}
	}
	sub, ok := m["sub-rules"].(doc)
	if !ok && m["sub-rules"] != nil {
		return ErrInvalid
	}
	check := func(items []string) error {
		for i, text := range items {
			rule, e := ParseRule(i, text)
			if e != nil {
				return e
			}
			if slices.Contains(rule.Params, "") {
				return ErrRule
			}
			if rule.Kind == "SUB-RULE" {
				if sub[rule.Target] == nil {
					return ErrTarget
				}
			} else if !known[rule.Target] {
				return ErrTarget
			}
			if rule.Kind == "RULE-SET" && rules[*rule.Payload] == nil {
				return ErrTarget
			}
		}
		return nil
	}
	for _, raw := range sub {
		rows, e := list(raw)
		if e != nil {
			return e
		}
		if e = check(rows); e != nil {
			return e
		}
	}
	return check(c.Rules)
}

func controllerField() string {
	if runtime.GOOS == "windows" {
		return "external-controller-pipe"
	}
	return "external-controller-unix"
}

func profileRules(m doc) ([]string, error) {
	if rawRules, present := m["rules"]; present && rawRules == nil {
		return nil, ErrInvalid
	}
	return list(m["rules"])
}

func Compile(raw []byte, rules []string, ep Endpoint) (*Config, error) {
	return CompileWithEdits(raw, rules, nil, ep)
}

func CompileWithEdits(raw []byte, rules []string, edits []state.RuleEdit, ep Endpoint) (*Config, error) {
	if len(raw) > 16<<20 {
		return nil, ErrInvalid
	}
	return compile(raw, rules, edits, ep, false)
}

func compile(raw []byte, rules []string, edits []state.RuleEdit, ep Endpoint, layered bool) (*Config, error) {
	pipe := runtime.GOOS == "windows" && strings.HasPrefix(ep.Path, `\\.\pipe\ratash-core-`)
	if (!pipe && !filepath.IsAbs(ep.Path)) || ep.Secret == "" || strings.ContainsRune(ep.Path, 0) {
		return nil, ErrInvalid
	}
	m, e := parse(raw)
	if e != nil {
		return nil, e
	}
	base, e := profileRules(m)
	if e != nil {
		return nil, e
	}
	if rules == nil {
		rules, e = overlay(base, edits)
		if e != nil {
			return nil, e
		}
	}
	if len(rules) > 20000 {
		return nil, ErrInvalid
	}
	options := doc{}
	if layered {
		for _, key := range []string{"mode", "ipv6", "port", "socks-port", "mixed-port", "sniffer"} {
			if v, ok := m[key]; ok {
				options[key] = v
			}
		}
		if dns, ok := m["dns"].(doc); ok {
			options["dns"] = maps.Clone(dns)
		}
	}
	if e = strip(m, policy()); e != nil {
		return nil, e
	}
	c := &Config{Rules: rules}
	if e = c.validate(m); e != nil {
		return nil, e
	}
	m[controllerField()] = ep.Path
	m["secret"] = ep.Secret
	m["mode"] = "rule"
	m["rules"] = rules
	m["allow-lan"] = false
	m["ipv6"] = true
	m["geo-auto-update"] = false
	urls := doc{}
	for _, key := range []string{"geoip", "mmdb", "asn", "geosite"} {
		urls[key] = "disabled://ratash"
	}
	m["geox-url"] = urls
	m["tun"] = doc{"enable": true, "stack": "gvisor", "auto-route": true, "strict-route": false, "auto-detect-interface": true, "dns-hijack": []string{"any:53"}}
	dns, _ := m["dns"].(doc)
	if dns == nil {
		dns = doc{}
		m["dns"] = dns
	}
	maps.Copy(dns, doc{"enable": true, "ipv6": true, "fallback": []string{}, "enhanced-mode": "fake-ip", "fake-ip-range": "198.18.0.1/16", "fake-ip-range6": "fdfe:dcba:9876::1/64", "fake-ip-filter-mode": "blacklist", "fake-ip-filter": []string{"*.lan", "*.local", "*.arpa", "time.*.com", "ntp.*.com", "+.market.xiaomi.com", "localhost.ptlogin2.qq.com", "*.msftncsi.com", "www.msftconnecttest.com"}})
	m["sniffer"] = doc{"enable": true, "force-dns-mapping": true, "parse-pure-ip": true, "override-destination": true, "sniff": doc{"HTTP": doc{"ports": []any{80, "8080-8880"}, "override-destination": true}, "TLS": doc{"ports": []int{443, 8443}}, "QUIC": doc{"ports": []int{443, 8443}}}}
	if sniffer, ok := options["sniffer"].(doc); ok {
		merge(m["sniffer"].(doc), sniffer)
	}
	if _, ok := options["mode"]; ok {
		mode := strings.ToLower(value(options, "mode"))
		if mode != "rule" && mode != "global" && mode != "direct" {
			return nil, ErrInvalid
		}
		m["mode"] = mode
	}
	if v, ok := options["ipv6"].(bool); ok {
		m["ipv6"] = v
	}
	for _, key := range []string{"port", "socks-port", "mixed-port"} {
		if v, ok := options[key]; ok {
			port, ok := v.(int)
			if !ok || port < 0 || port > 65535 || port > 0 && port < 1024 {
				return nil, ErrInvalid
			}
			if port > 0 {
				m[key] = port
				m["bind-address"] = "127.0.0.1"
			}
		}
	}
	if custom, ok := options["dns"].(doc); ok {
		for _, key := range []string{"fallback", "ipv6", "enhanced-mode", "fake-ip-filter", "fake-ip-filter-mode", "fake-ip-range", "fake-ip-range6"} {
			if v, ok := custom[key]; ok {
				dns[key] = v
			}
		}
	}
	c.Mode = value(m, "mode")
	c.DNSIPv6 = dns["ipv6"] == true
	if value(dns, "enhanced-mode") == "fake-ip" {
		c.Fake4, _ = netip.ParsePrefix(value(dns, "fake-ip-range"))
		c.Fake6, _ = netip.ParsePrefix(value(dns, "fake-ip-range6"))
	}
	c.Needs = geoNeeds(m)
	c.YAML, e = yaml.Marshal(m)
	if e != nil || len(c.YAML) > 64<<20 {
		return nil, ErrInvalid
	}
	return c, nil
}

// Verify independently recompiles the received bytes using the service-owned
// controller and secret. Only this canonical representation may reach the Core.
func Verify(raw []byte, ep Endpoint) (*Config, error) {
	c, e := compile(raw, nil, nil, ep, true)
	if e != nil || !bytes.Equal(c.YAML, raw) {
		return nil, ErrInvalid
	}
	return c, nil
}
func geoNeeds(m doc) Needs {
	var n Needs
	dat, _ := m["geodata-mode"].(bool)
	ip := func() {
		if dat {
			n.GeoIP = true
		} else {
			n.Country = true
		}
	}
	var scan func(any)
	scan = func(v any) {
		switch v := v.(type) {
		case string:
			for part := range strings.SplitSeq(v, "(") {
				i := strings.IndexAny(part, ",:")
				if i < 0 {
					continue
				}
				switch strings.ToUpper(strings.TrimSpace(part[:i])) {
				case "IP-ASN", "SRC-IP-ASN":
					n.ASN = true
				case "GEOIP", "SRC-GEOIP":
					ip()
				case "GEOSITE":
					n.Site = true
				}
			}
		case []string:
			for _, s := range v {
				scan(s)
			}
		case []any:
			for _, s := range v {
				scan(s)
			}
		case doc:
			for k, s := range v {
				scan(k)
				scan(s)
			}
		}
	}
	for _, k := range []string{"rules", "sub-rules", "rule-providers", "dns", "sniffer", "tun", "hosts"} {
		scan(m[k])
	}
	dns, _ := m["dns"].(doc)
	if fallback, _ := dns["fallback"].([]any); len(fallback) > 0 {
		filter, _ := dns["fallback-filter"].(doc)
		if enabled, set := filter["geoip"].(bool); !set || enabled {
			ip()
		}
		if sites, _ := filter["geosite"].([]any); len(sites) > 0 {
			n.Site = true
		}
	}
	providers, _ := m["rule-providers"].(doc)
	for _, v := range providers {
		p, _ := v.(doc)
		if p["behavior"] == "classical" && p["type"] != "inline" {
			n.ASN = true
			n.Site = true
			ip()
		}
	}
	return n
}
