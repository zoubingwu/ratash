package conninfo

import (
	"net/netip"
	"testing"
)

func TestIPv6SocketOwners(t *testing.T) {
	const rows = `tcp6 0 0 fdfe:dcba:9876::1.4444 2001:db8::9.443 ESTABLISHED 1 2 3 4 123 0
tcp6 0 0 fdfe:dcba:9876::1.4444 2001:db8::8.443 TIME_WAIT 1 2 3 4 999 0
udp6 0 0 fdfe:dcba:9876::1.4444 2001:db8::9.443 1 2 3 4 456 0 0
udp6 0 0 fdfe:dcba:9876::1.3333 *.* 1 2 3 4 456 0 0
`
	tcp := endpoints{"tcp", netip.MustParseAddrPort("[fdfe:dcba:9876::1]:4444"), netip.MustParseAddrPort("[2001:db8::9]:443")}
	udp := tcp
	udp.network = "udp"
	got := socketOwners(rows)
	if len(got) != 2 || got[tcp] != 123 || got[udp] != 456 {
		t.Fatal(got)
	}
	ambiguous := socketOwners(rows + "udp6 0 0 fdfe:dcba:9876::1.4444 2001:db8::9.443 1 2 3 4 789 0 0")
	if ambiguous[udp] != 0 {
		t.Fatal("ambiguous socket attributed to a process")
	}
}
