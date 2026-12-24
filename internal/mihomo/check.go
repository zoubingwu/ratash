package mihomo

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"
)

var (
	ErrControllerNotReady = errors.New("temporary Core controller did not become ready")
	ErrProxyNotReady      = errors.New("temporary Core HTTP proxy did not become ready")
)

type Check struct {
	Host    string `json:"host"`
	Status  int    `json:"http_status,omitempty"`
	Elapsed int64  `json:"elapsed_ms"`
	Passed  bool   `json:"passed"`
	Reason  string `json:"reason,omitempty"`
}

func ValidCheckHost(host string) bool {
	if len(host) > 253 || !strings.Contains(host, ".") || net.ParseIP(host) != nil {
		return false
	}
	for part := range strings.SplitSeq(host, ".") {
		if len(part) < 1 || len(part) > 63 || part[0] == '-' || part[len(part)-1] == '-' {
			return false
		}
		for _, r := range part {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
				return false
			}
		}
	}
	return true
}

func CheckHosts(extra string) []string {
	hosts := []string{
		"api.openai.com", "github.com", "www.gstatic.com",
		"generativelanguage.googleapis.com", "api.anthropic.com", "www.youtube.com",
	}
	if extra != "" && !slices.Contains(hosts, extra) {
		hosts = append(hosts, extra)
	}
	return hosts
}

// The controller can answer before the HTTP listener is ready. Require a
// proxy challenge without credentials before sending any external requests.
func ProxyReady(ctx context.Context, addr string) bool {
	proxy := &url.URL{Scheme: "http", Host: addr}
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://127.0.0.1:1/", nil)
	if err != nil {
		return false
	}
	resp, err := tr.RoundTrip(req)
	if err != nil {
		return false
	}
	resp.Body.Close()
	return resp.StatusCode == http.StatusProxyAuthRequired
}

// CheckRoutes always uses the candidate's authenticated loopback proxy. Do not
// inherit proxy settings, follow redirects or forward user credentials.
func CheckRoutes(ctx context.Context, proxy *url.URL, extra string) []Check {
	tr := &http.Transport{Proxy: http.ProxyURL(proxy), DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10}
	defer tr.CloseIdleConnections()
	client := &http.Client{Transport: tr, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	hosts := CheckHosts(extra)
	rows := make([]Check, len(hosts))
	var wg sync.WaitGroup
	for i, host := range hosts {
		wg.Go(func() { rows[i] = checkHost(ctx, client, host) })
	}
	wg.Wait()
	return rows
}

func checkHost(ctx context.Context, client *http.Client, host string) Check {
	path := "/"
	switch host {
	case "api.openai.com", "api.anthropic.com":
		path = "/v1/models"
	case "generativelanguage.googleapis.com":
		// The models endpoint returns 403 without a key. Discovery is public.
		path = "/$discovery/rest?version=v1beta"
	case "www.gstatic.com", "www.youtube.com":
		path = "/generate_204"
	}
	row := Check{Host: host}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+host+path, nil)
	if err != nil {
		row.Reason = "invalid_host"
		return row
	}
	// Suppress the default Go User-Agent on every origin request.
	req.Header.Set("User-Agent", "")
	start := time.Now()
	resp, err := client.Do(req)
	row.Elapsed = time.Since(start).Milliseconds()
	if err != nil {
		row.Reason = "request_failed"
		if errors.Is(err, context.DeadlineExceeded) {
			row.Reason = "timeout"
		}
		return row
	}
	resp.Body.Close()
	row.Status = resp.StatusCode
	row.Passed = row.Status >= 200 && row.Status < 300
	switch host {
	case "api.openai.com", "api.anthropic.com":
		row.Passed = row.Status == 200 || row.Status == http.StatusUnauthorized
	case "www.gstatic.com", "www.youtube.com":
		row.Passed = row.Status == http.StatusNoContent
	case "generativelanguage.googleapis.com":
		row.Passed = row.Status == http.StatusOK
	}
	if !row.Passed {
		row.Reason = "unexpected_status"
	}
	return row
}
