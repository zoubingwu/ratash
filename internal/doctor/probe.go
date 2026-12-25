package doctor

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"syscall"
	"time"
)

func resolve(ctx context.Context, host string) ([]netip.Addr, string) {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if err != nil {
		var dns *net.DNSError
		switch {
		case errors.Is(err, context.DeadlineExceeded):
			return nil, "timeout"
		case errors.As(err, &dns) && dns.IsNotFound:
			return nil, "not_found"
		default:
			return nil, "lookup_failed"
		}
	}
	return sample(ips)
}

// Bound work independently of answer count. Preserve system order within
// each family and never let a large A response crowd out all AAAA records.
func sample(ips []netip.Addr) ([]netip.Addr, string) {
	var out []netip.Addr
	counts := map[bool]int{}
	for _, ip := range ips {
		ip = ip.Unmap()
		if !ip.IsGlobalUnicast() || counts[ip.Is4()] >= 2 || slices.Contains(out, ip) {
			continue
		}
		counts[ip.Is4()]++
		out = append(out, ip)
	}
	if len(out) == 0 {
		return nil, "no_usable_address"
	}
	return out, ""
}

var errConnect = errors.New("proxy rejected CONNECT")

func probe(ctx context.Context, host string, ip netip.Addr, proxy *Settings) *Response {
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	dialer := net.Dialer{Timeout: 6 * time.Second}
	tr := &http.Transport{DialContext: dialer.DialContext, TLSHandshakeTimeout: 6 * time.Second, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	if proxy != nil {
		u := &url.URL{Scheme: proxy.Proxy, Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(int(proxy.Port)))}
		tr.Proxy = http.ProxyURL(u)
		tr.OnProxyConnectResponse = func(_ context.Context, _ *url.URL, _ *http.Request, resp *http.Response) error {
			if resp.StatusCode != http.StatusOK {
				return errConnect
			}
			return nil
		}
	} else {
		// Pin the exact answer inspected by route(8), retaining the domain
		// for Host, TLS SNI and certificate verification.
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "tcp", net.JoinHostPort(ip.String(), "443"))
		}
	}
	return head(ctx, host, tr)
}

func head(ctx context.Context, host string, tr *http.Transport) *Response {
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, "https://"+host+"/", nil)
	if err != nil {
		return &Response{Error: "invalid_host"}
	}
	req.Header.Set("User-Agent", "")
	// One round trip. Do not follow redirects or expose server error text.
	resp, err := tr.RoundTrip(req)
	if err == nil {
		resp.Body.Close()
		return &Response{Status: resp.StatusCode}
	}
	reason := "request_failed"
	var cert *tls.CertificateVerificationError
	var timeout net.Error
	var op *net.OpError
	switch {
	case errors.As(err, &timeout) && timeout.Timeout():
		reason = "timeout"
	case errors.As(err, &cert):
		reason = "certificate_invalid"
	case errors.Is(err, syscall.ECONNREFUSED):
		reason = "connection_refused"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		reason = "unreachable"
	case errors.Is(err, errConnect), errors.As(err, &op) && op.Op == "proxyconnect":
		reason = "proxy_connect_failed"
	}
	return &Response{Error: reason}
}
