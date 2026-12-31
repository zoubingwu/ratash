package doctor

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"slices"
	"testing"
)

func TestSplitVPN(t *testing.T) {
	v4 := netip.MustParseAddr("192.0.2.10")
	v6 := netip.MustParseAddr("2001:db8::10")
	core := Settings{TUN: true, Device: "utun4", IPv6: true, TUNIPv6: true, DNSIPv6: true, Fake4: netip.MustParsePrefix("198.19.0.1/16"), Proxy: "http", Port: 7890}
	const host = "service.example"
	sys := system{
		routes:  true,
		resolve: func(context.Context, string) ([]netip.Addr, string) { return []netip.Addr{v4, v6}, "" },
		resolvers: func(context.Context, string) ([]netip.Addr, DNS) {
			return []netip.Addr{netip.MustParseAddr("10.1.2.3")}, DNS{}
		},
		route: func(_ context.Context, ip netip.Addr) string {
			switch {
			case ip == v4 || ip.IsPrivate():
				return "utun7"
			case ip.Is6():
				return "en0"
			default:
				return "utun4"
			}
		},
		probe: func(_ context.Context, h string, ip netip.Addr, proxy *Settings) *Response {
			if h != host {
				t.Error("unexpected probe", h)
			}
			if proxy != nil {
				return &Response{Status: 403}
			}
			return &Response{Error: "timeout"}
		},
	}
	check := func(h, routing string, issues ...string) Report {
		t.Helper()
		r := inspect(t.Context(), &core, h, sys)
		if r.Routing != routing || !slices.Equal(r.Issues, issues) {
			t.Fatalf("%+v", r)
		}
		return r
	}
	if r := check("", "split"); r.Proxy != nil || !slices.Contains(r.Warnings, "dns_outside_tun") {
		t.Fatal(r)
	}
	check(host, "outside", "tun_bypass")
	core.Port = 0
	check(host, "outside", "system_https_failed")
	core.Port = 7890
	sys.probe = func(_ context.Context, _ string, ip netip.Addr, _ *Settings) *Response {
		if ip.Is6() {
			return &Response{Error: "unreachable"}
		}
		return &Response{Status: 401}
	}
	if r := check(host, "outside"); !slices.Contains(r.Warnings, "partial_https") {
		t.Fatal(r)
	}
	core.IPv6 = false
	if r := check(host, "outside"); r.Paths[1].HTTPS != nil || r.Paths[1].Capture != "ipv6_inactive" {
		t.Fatal(r)
	}
	sys.resolve = func(context.Context, string) ([]netip.Addr, string) { return nil, "not_found" }
	check(host, "unknown", "dns_failed")
	sys.route = func(context.Context, netip.Addr) string { return "" }
	check("", "unknown")
	sys.route = func(context.Context, netip.Addr) string { return "utun7" }
	check("", "outside", "fake_ip_bypass")
}

func TestResolverOutsideTUNDoesNotDetermineAnswers(t *testing.T) {
	core := Settings{TUN: true, Device: "utun5", Fake4: netip.MustParsePrefix("198.18.0.1/16")}
	quad := netip.MustParseAddr("fd7a:115c:a1e0::53")
	sys := system{
		routes: true,
		resolvers: func(context.Context, string) ([]netip.Addr, DNS) {
			return []netip.Addr{quad}, DNS{TailscaleVPN: "connected", TailscaleResolver: "default"}
		},
		route: func(_ context.Context, ip netip.Addr) string {
			if ip == quad {
				return "utun4"
			}
			return core.Device
		},
	}
	// Passive doctor has no lookup or HTTPS callback.
	if r := inspect(t.Context(), &core, "", sys); r.DNS.FakeIP != "not_tested" || len(r.Issues) != 0 {
		t.Fatal(r)
	}
	fake, real := netip.MustParseAddr("198.18.0.4"), netip.MustParseAddr("192.0.2.1")
	sys.probe = func(context.Context, string, netip.Addr, *Settings) *Response { return &Response{Status: 200} }
	for _, tc := range []struct {
		want string
		ips  []netip.Addr
	}{
		{"observed", []netip.Addr{fake}},
		{"not_observed", []netip.Addr{real}},
		{"mixed", []netip.Addr{real, fake}},
	} {
		t.Run(tc.want, func(t *testing.T) {
			sys.resolve = func(context.Context, string) ([]netip.Addr, string) { return tc.ips, "" }
			r := inspect(t.Context(), &core, "service.example", sys)
			if r.Routing != "tun" || r.DNS.FakeIP != tc.want || len(r.Issues) != 0 ||
				!slices.Contains(r.Warnings, "dns_outside_tun") {
				t.Fatal(r)
			}
		})
	}
	sys.resolve = func(context.Context, string) ([]netip.Addr, string) { return []netip.Addr{fake}, "" }
	sys.route = func(context.Context, netip.Addr) string { return core.Device }
	r := inspect(t.Context(), &core, "nas.team.ts.net", sys)
	if len(r.Issues) != 0 || !slices.Contains(r.Warnings, "tailscale_dns_inside_tun") ||
		!slices.Contains(r.Warnings, "tailscale_fake_ip") {
		t.Fatal(r)
	}
}

func TestProbeBoundary(t *testing.T) {
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "CONNECT" || req.Host != "service.example:443" || req.Header.Get("Proxy-Authorization") != "" {
			t.Errorf("unexpected proxy request: %v", req)
		}
		w.WriteHeader(407)
	}))
	defer proxy.Close()
	port := proxy.Listener.Addr().(*net.TCPAddr).Port
	if r := probe(t.Context(), "service.example", netip.Addr{}, &Settings{Proxy: "http", Port: uint16(port)}); r.Error != "proxy_connect_failed" {
		t.Fatal(r)
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != "HEAD" || req.Host != "service.example" || req.URL.RequestURI() != "/" || req.Header.Get("User-Agent") != "" {
			t.Errorf("unexpected origin request: %v", req)
		}
		w.Header().Set("Location", "https://other.example/")
		w.WriteHeader(302)
	}))
	defer server.Close()
	tr := server.Client().Transport.(*http.Transport)
	tr.TLSClientConfig.ServerName = server.Certificate().DNSNames[0]
	tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
		return new(net.Dialer).DialContext(ctx, "tcp", server.Listener.Addr().String())
	}
	if r := head(t.Context(), "service.example", tr); r.Status != 302 {
		t.Fatal(r)
	}
}
