package mihomo

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
)

var (
	ErrTrialEgress        = errors.New("temporary Core has no usable default interface outside TUN")
	ErrTrialSettings      = errors.New("temporary Core reported different routing or listener settings")
	ErrTrialStart         = errors.New("temporary Core failed to start or exited during startup")
	ErrTrialSelection     = errors.New("temporary Core could not restore the candidate Node selection")
	ErrControllerNotReady = errors.New("temporary Core controller is not ready")
	ErrProxyNotReady      = errors.New("temporary Core HTTP proxy is not ready")
	ErrTrialProxy         = errors.New("temporary Core did not establish the requested HTTPS tunnels")
)

type Check struct {
	Host         string `json:"host"`
	Status       int    `json:"http_status,omitempty"`
	Elapsed      int64  `json:"elapsed_ms"`
	Passed       bool   `json:"passed"`
	Required     bool   `json:"required"`
	FailureStage string `json:"failure_stage,omitempty"`
	Reason       string `json:"reason,omitempty"`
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

// Confirm the running trial's settings before sending any probe traffic.
func (c *Client) VerifyTrial(ctx context.Context, uplink, mode string, port int) error {
	var current struct {
		Inbounds
		Interface string `json:"interface-name"`
		Mode      string `json:"mode"`
		AllowLAN  *bool  `json:"allow-lan"`
	}
	if c.request(ctx, "/configs", nil, &current) != nil {
		return ErrControllerNotReady
	}
	if current.Interface != uplink || current.Mode != mode || current.TUN.Enable == nil || *current.TUN.Enable ||
		current.AllowLAN == nil || *current.AllowLAN || int(current.HTTP) != port || current.Mixed != 0 || current.SOCKS != 0 {
		return ErrTrialSettings
	}
	return nil
}

// CheckRoutes always uses the candidate's authenticated loopback proxy. Do not
// inherit proxy settings, follow redirects or forward user credentials.
func CheckRoutes(ctx context.Context, proxy *url.URL, extra string) ([]Check, error) {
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
	for _, row := range rows {
		if row.FailureStage == "proxy_connect" {
			return rows, ErrTrialProxy
		}
	}
	return rows, nil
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
	// Mihomo acknowledges CONNECT before routing the request. Only failures
	// after that point are evidence about the candidate's outbound path.
	// Transport callbacks can outlive a canceled request.
	var stage atomic.Value
	stage.Store("proxy_connect")
	req = req.WithContext(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		TLSHandshakeStart: func() { stage.Store("tls_handshake") },
		GotConn:           func(httptrace.GotConnInfo) { stage.Store("https_response") },
	}))
	start := time.Now()
	resp, err := client.Do(req)
	row.Elapsed = time.Since(start).Milliseconds()
	if err != nil {
		row.FailureStage = stage.Load().(string)
		row.Reason = checkReason(err, row.FailureStage)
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
		row.FailureStage = "https_response"
	}
	return row
}

// Only report what the HTTPS client observed. In particular, an EOF after
// CONNECT cannot identify a DNS, policy or upstream Node failure.
func checkReason(err error, stage string) string {
	var timeout net.Error
	var cert *tls.CertificateVerificationError
	switch {
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.As(err, &timeout) && timeout.Timeout():
		return "timeout"
	case errors.As(err, &cert):
		return "certificate_invalid"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF):
		return "connection_closed"
	case errors.Is(err, syscall.ECONNRESET):
		return "connection_reset"
	case stage == "proxy_connect":
		return "proxy_connect_failed"
	case stage == "tls_handshake":
		return "tls_handshake_failed"
	default:
		return "request_failed"
	}
}
