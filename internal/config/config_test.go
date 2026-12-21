package config

import (
	"bytes"
	"testing"
)

func TestAuthorityAndLocalRuleReplacement(t *testing.T) {
	ep := Endpoint{"controller.sock", "test-secret"}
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
	for _, changed := range [][]byte{bytes.Replace(c.YAML, []byte("mode: rule"), []byte("mode: global"), 1), bytes.Replace(c.YAML, []byte("test-secret"), []byte("changed"), 1), append(bytes.Clone(c.YAML), []byte("port: 8080\n")...)} {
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
