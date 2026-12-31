// Package doctor compares local routing evidence with opt-in HTTPS probes.
package doctor

import (
	"context"
	"net/netip"
	"slices"
	"strings"
	"sync"
	"time"
)

// Settings contains only the running Core's diagnostic inputs. An absent
// snapshot means capture and listener ownership are unknown.
type Settings struct {
	TUN     bool         `json:"tun"`
	Device  string       `json:"device,omitempty"`
	IPv6    bool         `json:"ipv6"`
	TUNIPv6 bool         `json:"tun_ipv6"`
	DNSIPv6 bool         `json:"dns_ipv6"`
	Fake4   netip.Prefix `json:"fake_ip_range,omitzero"`
	Fake6   netip.Prefix `json:"fake_ip_range6,omitzero"`
	Proxy   string       `json:"proxy,omitempty"`
	Port    uint16       `json:"port,omitempty"`
}

type Path struct {
	Kind      string     `json:"kind"`
	Address   netip.Addr `json:"address"`
	Interface string     `json:"interface,omitempty"`
	Capture   string     `json:"capture"`
	FakeIP    bool       `json:"fake_ip,omitempty"`
	HTTPS     *Response  `json:"https,omitempty"`
}

type Response struct {
	Status int    `json:"http_status,omitempty"`
	Error  string `json:"error,omitempty"`
}

// Resolver settings describe candidates. Only a host lookup supplies answers.
type DNS struct {
	ResolverScope     string `json:"resolver_scope,omitempty"`
	TailscaleVPN      string `json:"tailscale_vpn,omitempty"`
	TailscaleResolver string `json:"tailscale_resolver,omitempty"`
	FakeIP            string `json:"fake_ip"`
}

func isTailscaleDNS(ip netip.Addr) bool {
	return ip == netip.MustParseAddr("100.100.100.100") || ip == netip.MustParseAddr("fd7a:115c:a1e0::53")
}

type Report struct {
	Core     *Settings `json:"core,omitempty"`
	Host     string    `json:"host,omitempty"`
	Routing  string    `json:"routing"`
	DNS      DNS       `json:"dns"`
	DNSError string    `json:"dns_error,omitempty"`
	Paths    []Path    `json:"paths,omitempty"`
	Proxy    *Response `json:"proxy,omitempty"`
	Findings []string  `json:"findings"`
	Warnings []string  `json:"warnings,omitempty"`
	Issues   []string  `json:"-"`
}

func (r *Report) fakeIPResult() string {
	s := r.Core
	switch {
	case r.Host == "":
		return "not_tested"
	case s == nil || r.DNSError != "":
		return "unknown"
	case !s.Fake4.IsValid() && !s.Fake6.IsValid():
		return "not_configured"
	}
	var answers, fake int
	for _, p := range r.Paths {
		if p.Kind != "answer" {
			continue
		}
		answers++
		if p.FakeIP {
			fake++
		}
	}
	switch {
	case answers == 0:
		return "unknown"
	case fake == 0:
		return "not_observed"
	case fake == answers:
		return "observed"
	default:
		return "mixed"
	}
}

func (r *Report) issue(code, detail string) {
	if !slices.Contains(r.Issues, code) {
		r.Issues = append(r.Issues, code)
		r.Findings = append(r.Findings, detail)
	}
}

func (r *Report) warn(code, detail string) {
	if !slices.Contains(r.Warnings, code) {
		r.Warnings = append(r.Warnings, code)
		r.Findings = append(r.Findings, detail)
	}
}

func (r *Report) assess() {
	s := r.Core
	r.DNS.FakeIP = r.fakeIPResult()
	if s == nil {
		r.warn("core_settings_unknown", "Core network settings unavailable. TUN ownership and proxy comparison are unknown.")
	} else if !s.TUN {
		r.issue("tun_disabled", "The Core is running but reports its TUN listener disabled.")
	}
	var passed, failed, outside, skipped int
	var viaTUN, bypass, unknown, accepted bool
	for _, p := range r.Paths {
		if p.Capture == "outside" && (p.Kind == "fake_ip" || p.FakeIP) {
			r.issue("fake_ip_bypass", "A synthetic DNS address routes outside Ratash. Check competing VPN routes for the Fake-IP range.")
		}
		if p.Kind == "resolver" && p.Capture == "outside" {
			r.warn("dns_outside_tun", "A candidate DNS resolver routes outside Ratash. Split DNS or a cached answer can be intentional.")
		}
		if p.Kind == "resolver" && p.Capture == "tun" && isTailscaleDNS(p.Address) {
			r.warn("tailscale_dns_inside_tun", "The Tailscale resolver routes through Ratash. Check for DNS interception before forwarding tailnet queries to it.")
		}
		// A host verdict must never depend on an unrelated sample route.
		if p.Kind == "answer" || r.Host == "" && p.Kind == "sample" {
			switch p.Capture {
			case "tun":
				viaTUN = true
			case "outside":
				bypass = true
			case "unknown":
				unknown = true
			}
		}
		if p.Kind != "answer" {
			continue
		}
		if p.HTTPS == nil {
			skipped++
		} else if p.HTTPS.Status != 0 {
			passed++
			accepted = accepted || p.HTTPS.Status < 400
		} else {
			failed++
			if p.Capture == "outside" {
				outside++
			}
		}
	}
	switch {
	case viaTUN && bypass:
		r.Routing = "split"
		r.warn("split_routes", "Only some routes use Ratash. Split routing alone does not indicate a failure.")
	case unknown || !viaTUN && !bypass:
		r.Routing = "unknown"
	case bypass:
		r.Routing = "outside"
		r.warn("routes_outside_tun", "All sampled routes for the enabled address families bypass Ratash. Check whether this split is intentional.")
	default:
		r.Routing = "tun"
	}
	if r.Host == "" {
		r.Findings = append(r.Findings, "No external connectivity tested. Use doctor --host <domain> to compare HTTPS paths.")
		return
	}
	if r.DNS.FakeIP == "not_observed" || r.DNS.FakeIP == "mixed" {
		r.Findings = append(r.Findings, "Real IP answers can come from a DNS filter, cache or another resolver. Check host_source in ratash connections list --json to see whether sniffing recovered a name.")
	}
	hasFake := r.DNS.FakeIP == "observed" || r.DNS.FakeIP == "mixed"
	if hasFake && r.DNS.TailscaleVPN == "connected" && strings.HasSuffix(r.Host, ".ts.net") {
		r.warn("tailscale_fake_ip", "This ts.net name returned a Fake-IP. If it belongs to your tailnet, check both the Tailscale DNS policy and the Fake-IP exclusion for its exact tailnet suffix.")
	}
	if skipped > 0 {
		r.warn("unexpected_ipv6", "System DNS returned IPv6 despite the Core IPv6 policy. IPv6 routes are shown without sending IPv6 probes.")
	}
	proxied := r.Proxy != nil && r.Proxy.Status != 0
	switch {
	case r.DNSError != "":
		r.issue("dns_failed", "System DNS did not return a usable address. Check the resolver selected for this domain.")
	case passed > 0:
		r.Findings = append(r.Findings, "System HTTPS reached the host. A response does not guarantee application access.")
		if !accepted && proxied && r.Proxy.Status < 400 {
			r.warn("http_status_differs", "Only the proxy returned a status below 400. Compare access restrictions on the two paths.")
		}
		if failed > 0 {
			r.warn("partial_https", "Only some sampled addresses worked. Check the failing address family and interface.")
		}
	case failed == 0:
		r.issue("no_eligible_address", "No resolved address was eligible for an HTTPS probe under the IPv6 policy.")
	case proxied && outside == failed:
		r.issue("tun_bypass", "System HTTPS failed outside Ratash while its loopback proxy reached the host. Check VPN routes and DNS for this domain.")
	case proxied:
		r.issue("system_https_failed", "Only the loopback proxy reached the host. Compare system DNS and TUN routing for this domain.")
	default:
		r.issue("system_https_failed", "System HTTPS failed. The available evidence cannot isolate a TUN bypass.")
	}
	switch {
	case r.Proxy == nil:
		r.Findings = append(r.Findings, "No verified loopback listener available for comparison.")
	case !proxied:
		r.warn("proxy_failed", "The explicit proxy check failed. Check the listener, matching rule and selected Node.")
	case r.DNSError != "":
		r.Findings = append(r.Findings, "The explicit proxy reached the host without relying on the system DNS answer.")
	}
}

func Inspect(ctx context.Context, s *Settings, host string) Report {
	return inspect(ctx, s, host, system{resolve, route, resolvers, probe, routesAvailable})
}

type system struct {
	resolve   func(context.Context, string) ([]netip.Addr, string)
	route     func(context.Context, netip.Addr) string
	resolvers func(context.Context, string) ([]netip.Addr, DNS)
	probe     func(context.Context, string, netip.Addr, *Settings) *Response
	routes    bool
}

func inspect(ctx context.Context, s *Settings, host string, sys system) Report {
	ctx, cancel := context.WithTimeout(ctx, 11*time.Second)
	defer cancel()
	r := Report{Core: s, Host: host}
	add := func(kind string, ip netip.Addr) {
		path := Path{Kind: kind, Address: ip, Capture: "unknown"}
		if kind == "answer" && s != nil {
			path.FakeIP = s.Fake4.Contains(ip) || s.IPv6 && s.DNSIPv6 && s.Fake6.Contains(ip)
		}
		r.Paths = append(r.Paths, path)
	}
	var wg sync.WaitGroup
	if host != "" {
		if s != nil && s.Port >= 1024 && (s.Proxy == "http" || s.Proxy == "socks5") {
			wg.Go(func() { r.Proxy = sys.probe(ctx, host, netip.Addr{}, s) })
		}
		ips, reason := sys.resolve(ctx, host)
		r.DNSError = reason
		for _, ip := range ips {
			add("answer", ip)
		}
	}
	if sys.routes {
		servers, dns := sys.resolvers(ctx, host)
		r.DNS = dns
		for _, ip := range servers {
			add("resolver", ip)
		}
		if s != nil && s.TUN && host == "" {
			add("sample", netip.MustParseAddr("1.1.1.1"))
			if s.IPv6 && s.TUNIPv6 {
				add("sample", netip.MustParseAddr("2606:4700:4700::1111"))
			}
			for _, prefix := range []netip.Prefix{s.Fake4, s.Fake6} {
				if !prefix.IsValid() || prefix.Addr().Is6() && (!s.IPv6 || !s.TUNIPv6 || !s.DNSIPv6) {
					continue
				}
				// Stay outside the TUN's own /30 or /126 and its DNS peer.
				ip := prefix.Masked().Addr()
				for range 4 {
					ip = ip.Next()
				}
				if prefix.Contains(ip) {
					add("fake_ip", ip)
				}
			}
		}
	}
	for i := range r.Paths {
		p := &r.Paths[i]
		wg.Go(func() {
			p.Interface = sys.route(ctx, p.Address)
			if p.Interface != "" && s != nil && s.TUN && s.Device != "" {
				switch {
				case p.Interface == s.Device:
					p.Capture = "tun"
				case p.Kind != "resolver" && p.Address.Is6() && (!s.IPv6 || !s.TUNIPv6):
					p.Capture = "ipv6_inactive"
				default:
					p.Capture = "outside"
				}
			}
			if p.Kind == "answer" && (p.Address.Is4() || s == nil || s.IPv6 && s.DNSIPv6) {
				p.HTTPS = sys.probe(ctx, host, p.Address, nil)
			}
		})
	}
	wg.Wait()
	r.assess()
	return r
}
