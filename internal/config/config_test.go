package config

import (
	"bytes"
	"path/filepath"
	"slices"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestAuthorityAndLocalRuleReplacement(t *testing.T) {
	ep := Endpoint{filepath.Join(t.TempDir(), "controller.sock"), "test-secret"}
	raw := []byte(`mode: global
external-controller: 0.0.0.0:9090
secret: injected
port: 8080
tun: {enable: false}
dns: {enable: false, nameserver: [1.1.1.1]}
proxy-groups:
  - {name: Manual, type: select, proxies: [DIRECT]}
rules: [MATCH]
`)
	c, e := Compile(raw, []string{"GEOIP,CN,Manual", "MATCH,DIRECT"}, ep)
	if e != nil {
		t.Fatal(e)
	}
	if !c.Needs.Country || len(c.Order) != 1 || bytes.Contains(c.YAML, []byte("injected")) || bytes.Contains(c.YAML, []byte("0.0.0.0:9090")) {
		t.Fatal("incorrect projection")
	}
	if _, e = Verify(c.YAML, ep); e != nil {
		t.Fatal(e)
	}
	for _, changed := range [][]byte{bytes.Replace(c.YAML, []byte("mode: rule"), []byte("mode: invalid"), 1), bytes.Replace(c.YAML, []byte("test-secret"), []byte("changed"), 1), append(bytes.Clone(c.YAML), []byte("port: 8080\n")...)} {
		if _, e = Verify(changed, ep); e == nil {
			t.Fatal("accepted unauthorized configuration")
		}
	}
	for _, path := range []string{"../out", "/tmp/out", "config.yaml", "./../out", "Country.mmdb", "a/../config.yaml"} {
		if _, e = Compile([]byte("rule-providers:\n  x: {type: file, path: "+path+"}\n"), nil, ep); e == nil {
			t.Fatal(path)
		}
	}
}

func TestSavedPolicyUpgradeRequiresMatchingProfileAndRules(t *testing.T) {
	ep := Endpoint{filepath.Join(t.TempDir(), "controller.sock"), "fixture-session"}
	raw := []byte(`geox-url: {mmdb: https://example.test/country}
geo-auto-update: true
ipv6: false
sniffer: {enable: false}
dns: {enhanced-mode: redir-host, nameserver: [1.1.1.1]}
proxy-groups: [{name: Manual, type: select, proxies: [DIRECT]}]
rules: ["MATCH,DIRECT"]
`)
	c, err := Compile(raw, []string{"MATCH,Manual"}, ep)
	if err != nil {
		t.Fatal(err)
	}
	saved, err := parse(c.YAML)
	if err != nil {
		t.Fatal(err)
	}
	for version := 7; version >= 3; version-- {
		switch version {
		case 6:
			saved["geox-url"] = doc{"mmdb": "https://example.test/country"}
		case 5:
			saved["sniffer"].(doc)["override-destination"] = false
		case 4:
			saved["ipv6"] = false
			saved["sniffer"] = doc{"enable": false}
			saved["dns"] = doc{"enable": true, "enhanced-mode": "redir-host", "nameserver": []string{"1.1.1.1"}, "fallback": []string{}}
		case 3:
			saved["geo-auto-update"] = true
		}
		data, err := yaml.Marshal(saved)
		if err != nil || !MatchesSaved(raw, c.Rules, data) {
			t.Fatalf("failed to import policy v%d: %v", version, err)
		}
		if MatchesSaved(raw, []string{"MATCH,DIRECT"}, data) ||
			MatchesSaved(bytes.Replace(raw, []byte("1.1.1.1"), []byte("8.8.8.8"), 1), c.Rules, data) ||
			MatchesSaved(raw, c.Rules, append(bytes.Clone(data), []byte("port: 8080\n")...)) {
			t.Fatalf("policy v%d accepted a mismatched commit", version)
		}
		if _, err := Verify(data, ep); version < 7 && err == nil {
			t.Fatalf("policy v%d allowed in a new Runtime Generation", version)
		}
	}
}

func TestProviderPolicyAndGeoDependencies(t *testing.T) {
	ep := Endpoint{filepath.Join(t.TempDir(), "controller.sock"), "fixture-session"}
	raw := []byte(`proxy-providers:
  remote: {type: http, url: https://example.test/p.yaml, path: ../../untrusted}
  local: {type: file, path: ./local.yaml}
proxy-groups:
  - {name: Manual, type: select, use: [remote, local]}
geodata-mode: true
dns: {nameserver-policy: {"geosite:cn": 1.1.1.1}}
sub-rules:
  nested: ["AND,((SRC-IP-ASN,123),(GEOIP,CN)),Manual"]
rules: ["SUB-RULE,(NETWORK,TCP),nested"]
`)
	c, err := Compile(raw, nil, ep)
	if err != nil {
		t.Fatal(err)
	}
	const remote = "providers/proxy/09b90d3c9781145bec0dc439873c4b3081f6ca7d4456e96d497329f51e374abd.yaml"
	if c.Needs != (Needs{Site: true, ASN: true, GeoIP: true}) || !slices.Equal(c.Files, []string{"local.yaml"}) ||
		!bytes.Contains(c.YAML, []byte(remote)) || bytes.Contains(c.YAML, []byte("untrusted")) {
		t.Fatalf("wrong provider projection: %s", c.YAML)
	}
	if _, err := Verify(c.YAML, ep); err != nil {
		t.Fatal(err)
	}
	for _, candidate := range []string{
		"proxy-providers: {a: {type: file, path: a, url: https://example.test}}",
		"rule-providers: {a: {type: inline, path: a, payload: []}}",
		"proxy-providers: {a: {type: inline, payload: [{name: Foo}]}}",
		"rule-providers: {a: {type: http, url: https://example.test, path: 7}}",
		"sub-rules: {'': []}",
		"proxy-groups: [{name: Manual, type: select, use: [missing]}]",
		`rules: ["SUB-RULE,(NETWORK,TCP),missing"]`,
		`rules: ["RULE-SET,missing,DIRECT"]`,
		`rules: ["MATCH,DIRECT,"]`,
		"rules: null",
	} {
		if _, err := Compile([]byte(candidate), nil, ep); err == nil {
			t.Errorf("accepted %s", candidate)
		}
	}
}

func TestRuleMutationPreservesCompleteStrings(t *testing.T) {
	const regex = "DOMAIN-REGEX,^example[0-9]{1,3}$,DIRECT,no-resolve,src"
	r, err := ParseRule(2, regex)
	if err != nil || r.Payload == nil || *r.Payload != "^example[0-9]{1,3}$" || r.Target != "DIRECT" || !slices.Equal(r.Params, []string{"no-resolve", "src"}) {
		t.Fatalf("misparsed regular expression: %#v", r)
	}
	rules := []string{"MATCH,DIRECT", regex}
	if _, _, code := (Mutation{Action: "added", Rule: regex, Position: "after", Anchor: "MATCH,direct"}).Apply(rules); code != "rule_not_found" {
		t.Fatalf("missing anchor must take precedence, got %q", code)
	}
	got, pos, code := (Mutation{Action: "replaced", Rule: regex, Old: regex}).Apply(rules)
	if code != "" || pos == nil || *pos != 1 || !slices.Equal(got, rules) {
		t.Fatalf("idempotent replacement failed: %v %v %s", got, pos, code)
	}
}

func TestRuleShadow(t *testing.T) {
	for _, tc := range []struct {
		first            string
		index            int
		overlap, certain bool
	}{
		{"MATCH,DIRECT", 1, true, true},
		{"MATCH,Selector", 0, true, false},
		{"MATCH,PASS", 1, false, false},
		{"DOMAIN-SUFFIX,example.com,TCPOnly", 1, true, false},
		{"DOMAIN-SUFFIX,example.com.,DIRECT", 1, false, false},
		{"DOMAIN-SUFFIX,example.com,REJECT", 1, true, true},
	} {
		conflict, certain := Shadow([]string{tc.first, "DOMAIN,api.example.com,DIRECT"}, tc.index)
		if (conflict != nil) != tc.overlap || certain != tc.certain {
			t.Fatal(tc.first, conflict, certain)
		}
	}
}
