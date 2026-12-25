package mihomo

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync/atomic"
	"testing"
	"time"
)

func TestChecksOnlyUseCandidate(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect || r.Header.Get("Proxy-Authorization") == "" {
			t.Error("missing authenticated CONNECT")
		}
		requests.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer server.Close()
	proxy, _ := url.Parse(server.URL)
	proxy.User = url.UserPassword("ratash", "test")
	rows, err := CheckRoutes(t.Context(), proxy, "example.com")
	if err != ErrTrialProxy || len(rows) != 7 || requests.Load() != 7 {
		t.Fatal(rows)
	}
	for _, r := range rows {
		if r.Passed || r.FailureStage != "proxy_connect" || r.Reason != "proxy_connect_failed" {
			t.Fatal(r)
		}
	}
}

func TestClosedTunnelIsAnOutboundFailure(t *testing.T) {
	// A REJECT rule can close the tunnel after Mihomo accepts CONNECT.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusOK)
	}))
	defer server.Close()
	proxy, _ := url.Parse(server.URL)
	proxy.User = url.UserPassword("ratash", "test")
	rows, err := CheckRoutes(t.Context(), proxy, "")
	if err != nil || len(rows) != 6 {
		t.Fatal(rows, err)
	}
	for _, row := range rows {
		if row.Passed || row.FailureStage != "tls_handshake" || row.Reason == "" || row.Status != 0 {
			t.Fatal(row)
		}
	}
}

// Exercise the production host and path policy against a single local TLS
// fixture. Keep certificate verification enabled and never dial public DNS.
func TestServiceResponses(t *testing.T) {
	for _, tc := range []struct {
		host, path string
		status     int
		pass       bool
	}{
		{"api.openai.com", "/v1/models", 401, true},
		{"api.openai.com", "/v1/models", 403, false},
		{"github.com", "/", 200, true},
		{"github.com", "/", 302, false},
		{"www.gstatic.com", "/generate_204", 204, true},
		{"www.gstatic.com", "/generate_204", 200, false},
		{"generativelanguage.googleapis.com", "/$discovery/rest?version=v1beta", 200, true},
		{"generativelanguage.googleapis.com", "/$discovery/rest?version=v1beta", 403, false},
		{"api.anthropic.com", "/v1/models", 401, true},
		{"api.anthropic.com", "/v1/models", 403, false},
		{"www.youtube.com", "/generate_204", 204, true},
		{"www.youtube.com", "/generate_204", 200, false},
		{"example.org", "/", 503, false},
	} {
		server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.Host != tc.host || r.URL.RequestURI() != tc.path {
				t.Errorf("unexpected service request to %s%s", r.Host, r.URL.Path)
			}
			for name := range r.Header {
				if name != "Accept-Encoding" && name != "Connection" {
					t.Errorf("unexpected origin header %s", name)
				}
			}
			w.WriteHeader(tc.status)
		}))
		client := server.Client()
		tr := client.Transport.(*http.Transport)
		tr.TLSClientConfig.ServerName = server.Certificate().DNSNames[0]
		tr.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "tcp", server.Listener.Addr().String())
		}
		row := checkHost(t.Context(), client, tc.host)
		server.Close()
		if row.Passed != tc.pass || row.Status != tc.status || !tc.pass && (row.Reason != "unexpected_status" || row.FailureStage != "https_response") {
			t.Fatal(row)
		}
	}
	ctx, cancel := context.WithDeadline(t.Context(), time.Now().Add(-time.Second))
	defer cancel()
	if row := checkHost(ctx, &http.Client{}, "example.org"); row.Passed || row.Reason != "timeout" {
		t.Fatal(row)
	}
}
