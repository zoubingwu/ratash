package doctor

import (
	"context"
	"net/netip"
	"os/exec"
	"strings"
	"time"

	"github.com/zoubingwu/ratash/internal/conninfo"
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

func resolvers(ctx context.Context, host string) ([]netip.Addr, DNS) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	servers, dns := candidates(local(ctx, "/usr/sbin/scutil", "--dns"), host)
	dns.TailscaleVPN = tailscaleVPN(local(ctx, "/usr/sbin/scutil", "--nc", "list"))
	return servers, dns
}

// Use the Network Extension's identifier. A utun device or a CGNAT address
// alone can belong to another VPN.
func tailscaleVPN(out string) string {
	state := "not_detected"
	if out == "" {
		return "unknown"
	}
	for line := range strings.SplitSeq(out, "\n") {
		line, _, _ = strings.Cut(line, `"`)
		if !strings.Contains(line, "VPN (io.tailscale.ipn.macsys)") &&
			!strings.Contains(line, "VPN (io.tailscale.ipn.macos)") {
			continue
		}
		switch {
		case strings.Contains(line, "(Connected)"):
			return "connected"
		case strings.Contains(line, "(Disconnected)"):
			state = "disconnected"
		default:
			state = "unknown"
		}
	}
	return state
}

type resolver struct {
	domain  string
	ips     []netip.Addr
	quad100 bool
}

func parseResolver(block string) resolver {
	var r resolver
	for line := range strings.Lines(block) {
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.TrimSpace(key), strings.TrimSpace(value)
		switch {
		case key == "domain":
			r.domain = strings.TrimSuffix(strings.ToLower(value), ".")
		case strings.HasPrefix(key, "nameserver["):
			ip, err := netip.ParseAddr(value)
			if err != nil {
				continue
			}
			if len(r.ips) < 3 {
				r.ips = append(r.ips, ip)
			}
			if conninfo.IsTailscaleResolver(ip) {
				r.quad100 = true
			}
		}
	}
	return r
}

// Only sample unscoped candidates for the longest matching suffix. Track
// Quad100's system scope independently of the host being investigated.
func candidates(out, host string) ([]netip.Addr, DNS) {
	out, _, _ = strings.Cut(out, "DNS configuration (for ")
	dns := DNS{TailscaleResolver: "unknown"}
	var servers []netip.Addr
	best := 0
	for block := range strings.SplitSeq(out, "resolver #") {
		r := parseResolver(block)
		if len(r.ips) == 0 {
			continue
		}
		switch {
		case r.quad100 && r.domain == "":
			dns.TailscaleResolver = "default"
		case r.quad100 && dns.TailscaleResolver != "default":
			dns.TailscaleResolver = "split"
		case dns.TailscaleResolver == "unknown":
			dns.TailscaleResolver = "none"
		}
		matches := r.domain == "" || host == r.domain || strings.HasSuffix(host, "."+r.domain)
		if !matches || len(r.domain) < best {
			continue
		}
		if len(r.domain) > best {
			best = len(r.domain)
			servers = nil
		}
		servers = append(servers, r.ips[:min(3-len(servers), len(r.ips))]...)
	}
	if best > 0 {
		dns.ResolverScope = "split"
	} else if len(servers) > 0 {
		dns.ResolverScope = "default"
	}
	return servers, dns
}
