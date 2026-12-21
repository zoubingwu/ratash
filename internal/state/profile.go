package state

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

func ValidURL(raw string) bool {
	if len(raw) > 8192 {
		return false
	}
	u, err := url.Parse(raw)
	return err == nil && u.Hostname() != "" && (u.Scheme == "https" || u.Scheme == "http")
}

func sensitive(v string) bool {
	s, err := url.PathUnescape(v)
	if err != nil {
		return true
	}
	for _, word := range []string{"token", "secret", "credential", "auth", "api-key", "apikey"} {
		if strings.Contains(strings.ToLower(s), word) {
			return true
		}
	}
	for _, ext := range []string{".yml", ".yaml", ".txt"} {
		s = strings.TrimSuffix(s, ext)
	}
	if len(s) < 24 {
		return false
	}
	if a := strings.Split(s, "."); len(a) == 3 && len(a[0]) >= 8 && len(a[1]) >= 8 && len(a[2]) >= 8 {
		return true
	}
	return strings.Contains(s, "=") || strings.IndexFunc(s, unicode.IsLetter) >= 0 && strings.IndexFunc(s, unicode.IsDigit) >= 0 || strings.IndexFunc(s, unicode.IsUpper) >= 0 && strings.IndexFunc(s, unicode.IsLower) >= 0
}
func Redact(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return "[redacted]"
	}
	path := u.EscapedPath()
	if path == "" {
		path = "/"
	}
	parts := strings.Split(path, "/")
	for i, p := range parts {
		if sensitive(p) {
			parts[i] = "[redacted]"
		}
	}
	result := u.Scheme + "://" + u.Host + strings.Join(parts, "/")
	if u.RawQuery != "" || u.ForceQuery {
		keys := strings.Split(u.RawQuery, "&")
		for i, p := range keys {
			k, _, ok := strings.Cut(p, "=")
			if !ok || sensitive(k) {
				k = "[redacted]"
			}
			keys[i] = k + "=[redacted]"
		}
		result += "?" + strings.Join(keys, "&")
	}
	return result
}
func Name(raw, id, title string) string {
	u, _ := url.Parse(raw)
	name := strings.TrimSpace(title)
	if name != "" && len(name) <= 80 && strings.IndexFunc(name, unicode.IsControl) < 0 {
		return name
	}
	_, name = pathLast(u.EscapedPath())
	if !sensitive(name) {
		name = strings.TrimSuffix(strings.TrimSuffix(name, ".yaml"), ".yml")
		if name != "" {
			r := []rune(name)
			return string(r[:min(len(r), 80)])
		}
	}
	return u.Hostname() + "-" + id[:8]
}
func pathLast(s string) (string, string) { i := strings.LastIndexByte(s, '/') + 1; return s[:i], s[i:] }

var download = &http.Client{Timeout: 2 * time.Minute, Transport: &http.Transport{
	DialContext: (&net.Dialer{Timeout: 15 * time.Second}).DialContext, ResponseHeaderTimeout: 30 * time.Second, TLSHandshakeTimeout: 15 * time.Second,
	MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10,
}, CheckRedirect: func(req *http.Request, prev []*http.Request) error {
	if len(prev) > 5 || !ValidURL(req.URL.String()) {
		return http.ErrUseLastResponse
	}
	return nil
}}

func Download(ctx context.Context, raw, version string) ([]byte, string, error) {
	failed := errors.New("Profile download failed")
	if !ValidURL(raw) {
		return nil, "", failed
	}
	req, err := http.NewRequestWithContext(ctx, "GET", raw, nil)
	if err != nil {
		return nil, "", failed
	}
	req.Header.Set("User-Agent", "clash-verge/v"+version)
	resp, err := download.Do(req)
	if err != nil {
		return nil, "", failed
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.ContentLength > 16<<20 {
		return nil, "", failed
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, (16<<20)+1))
	if err != nil || len(b) > 16<<20 || len(b) == 0 {
		return nil, "", failed
	}
	title := strings.TrimSpace(resp.Header.Get("profile-title"))
	if title == "" || len(title) > 80 || strings.IndexFunc(title, unicode.IsControl) >= 0 {
		_, params, _ := mime.ParseMediaType(resp.Header.Get("content-disposition"))
		title = params["filename"]
	}
	return b, title, nil
}
