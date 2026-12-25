package config

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"testing"

	"github.com/zoubingwu/ratash/internal/state"
)

func TestComposeLayeredSubscriptions(t *testing.T) {
	ep := Endpoint{filepath.Join(t.TempDir(), "controller.sock"), "fixture-secret"}
	const first = "67e55044-10b1-426f-9247-bb680e5fe0c8"
	const second = "7c9e6679-7425-40de-944b-e07fc1f90ae7"
	raw := []byte(`mode: rule
mixed-port: 7890
dns:
  nameserver: [1.1.1.1]
  ipv6: false
  nameserver-policy:
    "+.example.com": "https://1.1.1.1/dns-query#Manual"
    "+.example.org": ["1.1.1.1#Tokyo&h3=true", "9.9.9.9#DIRECT"]
proxies:
  - {name: Tokyo, type: socks5, server: 127.0.0.1, port: 1080, username: Manual, password: Tokyo}
proxy-providers:
  Pool:
    type: inline
    payload:
      - {name: London, type: socks5, server: 127.0.0.1, port: 1081}
proxy-groups:
  - {name: Auto, type: url-test, proxies: [Tokyo], url: 'http://127.0.0.1/', interval: 600}
  - {name: Manual, type: select, proxies: [Tokyo, Auto, DIRECT], use: [Pool]}
sub-rules:
  extra: ["DOMAIN,Manual,Manual"]
rules:
  - SUB-RULE,(NETWORK,TCP),extra
  - DOMAIN-REGEX,^Tokyo[0-9]{1,3}$,Manual
  - IP-CIDR,192.0.2.0/24,Tokyo,no-resolve
  - MATCH,Manual
`)
	original := bytes.Clone(raw)
	st := &state.State{ActiveID: first, Profiles: []state.Profile{{ID: first}, {ID: second}}, Overrides: &state.RuleOverrides{}, Local: []byte(`mode: global
dns: {nameserver: [9.9.9.9]}
proxies:
  - {name: Office, type: socks5, server: 127.0.0.1, port: 1090, dialer-proxy: "` + second + `::Manual"}
proxy-groups:
  - {name: Work, type: select, proxies: [Office, "` + first + `::Tokyo", "` + second + `::Tokyo"]}
rules:
  - DOMAIN,example.test,Work
  - DOMAIN,other.test,` + second + `::Manual
`)}
	snapshot := func(p *state.Profile) ([]byte, error) { return raw, nil }
	c, err := Compose(st, snapshot, ep)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = Verify(c.YAML, ep); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(raw, original) || !slices.Equal(c.Order, []string{first + "::Auto", first + "::Manual", second + "::Auto", second + "::Manual", "local::Work"}) {
		t.Fatal(c.Order)
	}
	if !slices.Equal(c.Rules, []string{"DOMAIN,example.test,local::Work", "DOMAIN,other.test," + second + "::Manual", "SUB-RULE,(NETWORK,TCP),extra", "DOMAIN-REGEX,^Tokyo[0-9]{1,3}$," + first + "::Manual", "IP-CIDR,192.0.2.0/24," + first + "::Tokyo,no-resolve", "MATCH," + first + "::Manual"}) {
		t.Fatal(c.Rules)
	}
	m, _ := parse(c.YAML)
	dns := m["dns"].(doc)
	policy := dns["nameserver-policy"].(doc)
	list := policy["+.example.org"].([]any)
	if policy["+.example.com"] != "https://1.1.1.1/dns-query#"+first+"::Manual" ||
		list[0] != "1.1.1.1#"+first+"::Tokyo&h3=true" || list[1] != "9.9.9.9#DIRECT" {
		t.Fatal(policy)
	}
	nodes, _ := records(m["proxies"])
	if m["mode"] != "global" || m["mixed-port"] != 7890 || m["bind-address"] != "127.0.0.1" || dns["ipv6"] != false || dns["nameserver"].([]any)[0] != "9.9.9.9" || nodes[0]["password"] != "Tokyo" || nodes[2]["dialer-proxy"] != second+"::Manual" {
		t.Fatal("layer or reference mismatch")
	}
	st.Profiles = st.Profiles[:1]
	if _, err = Compose(st, snapshot, ep); !errors.Is(err, ErrTarget) {
		t.Fatalf("accepted missing subscription: %v", err)
	}
}

func TestIPv6DefaultsAndCommittedUpgrade(t *testing.T) {
	ep := Endpoint{filepath.Join(t.TempDir(), "controller.sock"), "fixture-secret"}
	st := &state.State{ActiveID: "base", Profiles: []state.Profile{{ID: "base"}}, Overrides: &state.RuleOverrides{}, LocalID: "local"}
	for _, tc := range []struct {
		base, local string
		ipv6, dns   bool
	}{
		{"", "", true, true},
		{"ipv6: false", "", false, false},
		{"ipv6: false", "ipv6: true", true, true},
		{"dns: {ipv6: false}", "", true, false},
		{"ipv6: false", "dns: {ipv6: true}", false, true},
		{"dns: {ipv6: true}", "ipv6: false\ndns: {ipv6: false}", false, false},
	} {
		st.Local = []byte(tc.local)
		raw := []byte("rules: [\"MATCH,DIRECT\"]\n" + tc.base)
		snapshot := func(*state.Profile) ([]byte, error) { return raw, nil }
		c, err := Compose(st, snapshot, ep)
		if err != nil {
			t.Fatal(err)
		}
		m, _ := parse(c.YAML)
		if m["ipv6"] != tc.ipv6 || m["dns"].(doc)["ipv6"] != tc.dns {
			t.Fatalf("wrong IPv6 settings for %+v", tc)
		}
		if _, err := Verify(c.YAML, ep); err != nil {
			t.Fatal(err)
		}
		if tc.base == "ipv6: false" && tc.local == "" {
			st.Rules, st.Mode = c.Rules, c.Mode
			st.Config = bytes.Replace(c.YAML, []byte("    ipv6: false"), []byte("    ipv6: true"), 1)
			if bytes.Equal(st.Config, c.YAML) || !MatchesState(st, snapshot, raw) {
				t.Fatal("previous implicit DNS default rejected")
			}
			st.Config = bytes.Replace(st.Config, []byte("auto-route: true"), []byte("auto-route: false"), 1)
			if MatchesState(st, snapshot, raw) {
				t.Fatal("accepted a modified TUN policy")
			}
		}
	}
}
