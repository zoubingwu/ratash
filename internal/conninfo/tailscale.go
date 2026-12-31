// Package conninfo supplies local display hints for active connections.
package conninfo

import (
	"context"
	"encoding/json"
	"net/netip"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

var (
	v4   = netip.MustParsePrefix("100.64.0.0/10")
	v6   = netip.MustParsePrefix("fd7a:115c:a1e0::/48")
	dns4 = netip.MustParseAddr("100.100.100.100")
	dns6 = netip.MustParseAddr("fd7a:115c:a1e0::53")
)

func IsTailscaleResolver(ip netip.Addr) bool { return ip == dns4 || ip == dns6 }

// A range match only warrants checking the local device list. Other VPNs
// and carriers can use these addresses too.
func TailscaleAddress(ip netip.Addr) bool { return v4.Contains(ip) || v6.Contains(ip) }

type Names map[netip.Addr]string

func (n Names) Label(ip netip.Addr, port string) string {
	if n != nil && IsTailscaleResolver(ip) && port == "53" {
		return "Tailscale DNS"
	}
	return n[ip]
}

type Directory struct {
	mu      sync.Mutex
	names   Names
	expires time.Time
}

// Snapshot is called only for visible candidate connections. Never pass a
// destination to the CLI or initiate reverse DNS queries.
func (d *Directory) Snapshot(ctx context.Context) Names {
	d.mu.Lock()
	defer d.mu.Unlock()
	if time.Now().Before(d.expires) {
		return d.names
	}
	names := readNames(ctx)
	if ctx.Err() != nil {
		return nil
	}
	d.names = names
	d.expires = time.Now().Add(30 * time.Second)
	if len(names) != 0 {
		// The last connections view may have closed before the next lookup.
		time.AfterFunc(time.Until(d.expires), func() {
			d.mu.Lock()
			defer d.mu.Unlock()
			if !time.Now().Before(d.expires) {
				d.names = nil
			}
		})
	}
	return d.names
}

func readNames(ctx context.Context) Names {
	path := "/usr/bin/tailscale"
	switch runtime.GOOS {
	case "darwin":
		path = "/Applications/Tailscale.app/Contents/MacOS/Tailscale"
	case "windows":
		path = filepath.Join(os.Getenv("ProgramFiles"), "Tailscale", "tailscale.exe")
	}
	if !filepath.IsAbs(path) || os.Geteuid() == 0 {
		return nil
	}
	return parseNames(readLocal(ctx, 750*time.Millisecond, path, "status", "--json"))
}

func parseNames(data []byte) Names {
	type device struct {
		DNSName      string
		TailscaleIPs []netip.Addr
	}
	var status struct {
		BackendState string
		Self         device
		Peer         map[string]device
	}
	if json.Unmarshal(data, &status) != nil || status.BackendState != "Running" {
		return nil
	}
	names := Names{}
	add := func(d device) {
		name := strings.TrimSuffix(d.DNSName, ".")
		if len(name) > 253 || !strings.Contains(name, ".") || strings.ContainsFunc(name, func(r rune) bool {
			return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.')
		}) {
			return
		}
		for _, ip := range d.TailscaleIPs {
			ip = ip.Unmap()
			if TailscaleAddress(ip) && !IsTailscaleResolver(ip) {
				if old, ok := names[ip]; ok && old != name {
					names[ip] = ""
				} else {
					names[ip] = name
				}
			}
		}
	}
	add(status.Self)
	for _, d := range status.Peer {
		add(d)
	}
	return names
}
