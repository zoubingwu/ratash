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
  nameserver[0] : 10.0.1.1`
	for host, want := range map[string]string{"": "192.0.2.1", "notteam.example": "10.0.0.1", "docs.team.example": "2001:db8::1"} {
		if got := candidates(out, host); len(got) != 1 || got[0].String() != want {
			t.Fatal(host, got)
		}
	}
}
