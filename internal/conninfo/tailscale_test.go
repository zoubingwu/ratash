package conninfo

import (
	"net/netip"
	"testing"
)

func TestLocalPeerNames(t *testing.T) {
	data := []byte(`{
		"BackendState":"Running",
		"Self":{"DNSName":"mac.team.ts.net.","TailscaleIPs":["100.64.0.7","100.64.0.8"]},
		"Peer":{"node":{"DNSName":"nas.team.ts.net.","TailscaleIPs":["100.64.0.9","fd7a:115c:a1e0::9","100.64.0.8"],
			"AllowedIPs":["100.64.0.0/10","2001:db8::/32"]}}
	}`)
	names := parseNames(data)
	for addr, want := range map[string]string{
		"100.64.0.7": "mac.team.ts.net", "100.64.0.9": "nas.team.ts.net",
		"fd7a:115c:a1e0::9": "nas.team.ts.net", "100.64.0.8": "", "100.64.0.10": "", "2001:db8::9": "",
	} {
		if got := names.Label(netip.MustParseAddr(addr), "443"); got != want {
			t.Errorf("%s: got %q, want %q", addr, got, want)
		}
	}
	offline := parseNames([]byte(`{"BackendState":"Stopped"}`))
	for _, resolver := range []netip.Addr{dns4, dns6} {
		if names.Label(resolver, "53") != "Tailscale DNS" || names.Label(resolver, "80") != "" ||
			offline.Label(resolver, "53") != "" {
			t.Fatal("unexpected resolver label", resolver)
		}
	}
}
