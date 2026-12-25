package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

func TestTrialSkipsWintunDefault(t *testing.T) {
	var best trialRoute
	add := func(name string, kind, metric, route uint32) {
		link := windows.MibIfRow2{Type: kind, OperStatus: windows.IfOperStatusUp}
		alias, _ := windows.UTF16FromString(name)
		copy(link.Alias[:], alias)
		ip := windows.MibIpInterfaceRow{Family: windows.AF_INET, Connected: 1, Metric: metric}
		best.considerAdapter(&link, &ip, route)
	}
	add("Tunnel", 53, 0, 0)
	if best.name != "" {
		t.Fatal("selected the only route through Wintun")
	}
	add("Wi-Fi", windows.IF_TYPE_IEEE80211, 35, 0)
	add("Ethernet", windows.IF_TYPE_ETHERNET_CSMACD, 25, 5)
	add("Backup", windows.IF_TYPE_ETHERNET_CSMACD, 10, 25)
	if best.name != "Ethernet" {
		t.Fatal(best)
	}
}

func TestTrialControllerAcceptsSupervisor(t *testing.T) {
	env, err := trialEnvironment()
	if err != nil {
		t.Fatal(err)
	}
	var acl string
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, "LISTEN_NAMEDPIPE_SDDL="); ok {
			acl = value
		}
	}
	if acl == "" {
		t.Fatal("missing trial pipe ACL")
	}
	path := controller(t.TempDir())
	l, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: acl})
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	// ListenPipe can succeed even when creating the first instance fails.
	accepted := make(chan error, 1)
	go func() {
		conn, err := l.Accept()
		if err == nil {
			conn.Close()
		}
		accepted <- err
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := winio.DialPipeAccess(ctx, path, 0x12019b)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	select {
	case err := <-accepted:
		if err != nil {
			t.Fatal(err)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}
