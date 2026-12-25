package doctor

import (
	"context"
	"net/netip"
	"os/exec"
	"strings"
	"time"
)

const routesAvailable = true

func local(ctx context.Context, path string, args ...string) string {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"LC_ALL=C"}
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func route(ctx context.Context, ip netip.Addr) string {
	family := "-inet"
	if ip.Is6() {
		family = "-inet6"
	}
	out := local(ctx, "/sbin/route", "-n", "get", family, ip.String())
	for line := range strings.Lines(out) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "interface:"); ok {
			return strings.TrimSpace(name)
		}
	}
	return ""
}

func resolvers(ctx context.Context, host string) []netip.Addr {
	return candidates(local(ctx, "/usr/sbin/scutil", "--dns"), host)
}

// scutil also lists scoped and service-specific configurations. Only show
// unscoped candidates for the longest matching suffix. This cannot identify
// which resolver answered a cached lookup or a particular app's request.
func candidates(out, host string) []netip.Addr {
	out, _, _ = strings.Cut(out, "DNS configuration (for ")
	var servers []netip.Addr
	best := 0
	for block := range strings.SplitSeq(out, "resolver #") {
		var domain string
		var ips []netip.Addr
		for line := range strings.Lines(block) {
			key, value, ok := strings.Cut(line, ":")
			if !ok {
				continue
			}
			value = strings.TrimSpace(value)
			key = strings.TrimSpace(key)
			switch {
			case key == "domain":
				domain = strings.TrimSuffix(strings.ToLower(value), ".")
			case strings.HasPrefix(key, "nameserver["):
				if ip, err := netip.ParseAddr(value); err == nil && len(ips) < 3 {
					ips = append(ips, ip)
				}
			}
		}
		if len(ips) == 0 || len(domain) < best || domain != "" && host != domain && !strings.HasSuffix(host, "."+domain) {
			continue
		}
		if len(domain) > best {
			best = len(domain)
			servers = nil
		}
		servers = append(servers, ips[:min(3-len(servers), len(ips))]...)
	}
	return servers
}
