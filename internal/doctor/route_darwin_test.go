package doctor

import "testing"

func TestSplitDNSCandidates(t *testing.T) {
	const out = `DNS configuration
resolver #1
  nameserver[0] : 192.0.2.1
resolver #2
  domain : example
  nameserver[0] : 10.0.0.1
resolver #3
  domain : team.example
  nameserver[0] : 2001:db8::1
DNS configuration (for scoped queries)
resolver #1
  domain : team.example
  nameserver[0] : 100.100.100.100`
	for host, want := range map[string]string{"": "192.0.2.1", "notteam.example": "10.0.0.1", "docs.team.example": "2001:db8::1"} {
		got, dns := candidates(out, host)
		if len(got) != 1 || got[0].String() != want || dns.TailscaleResolver != "none" {
			t.Fatal(host, got, dns)
		}
	}
}

func TestTailscaleScope(t *testing.T) {
	const split = `resolver #1
  nameserver[0] : 192.0.2.1
resolver #2
  nameserver[0] : fd7a:115c:a1e0::53
  domain : Team.TS.net.
`
	servers, dns := candidates(split, "www.example.com")
	if dns.TailscaleResolver != "split" || dns.ResolverScope != "default" || len(servers) != 1 || servers[0].String() != "192.0.2.1" {
		t.Fatal(servers, dns)
	}
	servers, dns = candidates(split+"resolver #3\n nameserver[0] : 100.100.100.100", "nas.team.ts.net")
	if dns.TailscaleResolver != "default" || dns.ResolverScope != "split" || len(servers) != 1 || servers[0].String() != "fd7a:115c:a1e0::53" {
		t.Fatal(servers, dns)
	}
	if _, dns := candidates("", ""); dns.TailscaleResolver != "unknown" {
		t.Fatal(dns)
	}
	const other = `* (Connected) A VPN (other.vpn) "Tailscale"`
	if tailscaleVPN(other) != "not_detected" ||
		tailscaleVPN(other+"\n* (Connected) B VPN (io.tailscale.ipn.macsys)") != "connected" {
		t.Fatal("VPN identity must come from the Network Extension")
	}
}
