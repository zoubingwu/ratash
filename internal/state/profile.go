package state

import (
	"context"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

func parseURL(raw string) *url.URL {
	if len(raw) > 8192 || !utf8.ValidString(raw) {
		return nil
	}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || u.Scheme != "https" && u.Scheme != "http" {
		return nil
	}
	if port := u.Port(); port != "" {
		if _, err := strconv.ParseUint(port, 10, 16); err != nil {
			return nil
		}
	}
	return u
}

func ValidURL(raw string) bool { return parseURL(raw) != nil }

func trimYAML(s string) string {
	if base, ok := strings.CutSuffix(s, ".yaml"); ok {
		return base
	}
	return strings.TrimSuffix(s, ".yml")
}

func sensitive(v string) bool {
	s, err := url.PathUnescape(v)
	if err != nil {
		return true
	}
	lower := strings.ToLower(s)
	for _, marker := range []string{"token", "secret", "credential", "auth", "api-key", "apikey"} {
		if strings.Contains(lower, marker) {
			return true
		}
	}
	if stem, ok := strings.CutSuffix(s, ".txt"); ok {
		s = stem
	} else {
		s = trimYAML(s)
	}
	if len(s) < 24 {
		return false
	}
	upper, lowercase, digit, padding := false, false, false, false
	jwt, parts, start := true, 1, 0
	for i, c := range s {
		switch {
		case c >= 'A' && c <= 'Z':
			upper = true
		case c >= 'a' && c <= 'z':
			lowercase = true
		case c >= '0' && c <= '9':
			digit = true
		case c == '=':
			padding = true
		case c == '+':
			jwt = false
		case c == '.':
			jwt = jwt && i-start >= 8
			parts++
			start = i + 1
		case c != '_' && c != '-':
			return false
		}
	}
	return padding || upper && lowercase || (upper || lowercase) && digit || jwt && parts == 3 && len(s)-start >= 8
}

// Redact removes credentials, fragments, token-like path components and all
// query values before a Subscription URL leaves the Supervisor.
func Redact(raw string) string {
	u := parseURL(raw)
	if u == nil {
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
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port != "" && !(u.Scheme == "https" && port == "443" || u.Scheme == "http" && port == "80") {
		host = net.JoinHostPort(host, port)
	} else if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	result := u.Scheme + "://" + host + strings.Join(parts, "/")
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

func normalizeName(s string) string {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || strings.IndexFunc(s, unicode.IsControl) >= 0 {
		return ""
	}
	if len(s) <= 80 {
		return s
	}
	r := []rune(s)
	return string(r[:min(len(r), 80)])
}

func Name(raw, id, title string) string {
	if name := normalizeName(title); name != "" {
		return name
	}
	host := "profile"
	if u := parseURL(raw); u != nil {
		host = strings.ToLower(u.Hostname())
		path := u.EscapedPath()
		file := path[strings.LastIndexByte(path, '/')+1:]
		if !sensitive(file) {
			if name := normalizeName(trimYAML(file)); name != "" {
				return name
			}
		}
	}
	return host + "-" + id[:min(len(id), 8)]
}

const idleTimeout = 30 * time.Second

var download = &http.Client{
	Timeout: 2 * time.Minute,
	Transport: &http.Transport{
		DialContext: (&net.Dialer{Timeout: 15 * time.Second}).DialContext, ResponseHeaderTimeout: idleTimeout, TLSHandshakeTimeout: 15 * time.Second,
		MaxIdleConns: 2, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10,
	},
	CheckRedirect: func(req *http.Request, prev []*http.Request) error {
		if len(prev) > 5 || !ValidURL(req.URL.String()) {
			return http.ErrUseLastResponse
		}
		req.Header.Del("Referer")
		if req.URL.Host != prev[0].URL.Host || req.URL.Scheme != prev[0].URL.Scheme {
			req.Header.Del("Authorization")
		}
		return nil
	},
}

type idleReader struct {
	body  io.Reader
	timer *time.Timer
}

func (r idleReader) Read(p []byte) (int, error) {
	n, err := r.body.Read(p)
	if n > 0 {
		r.timer.Reset(idleTimeout)
	}
	return n, err
}

func metadataName(h http.Header) string {
	title := strings.TrimSpace(h.Get("profile-title"))
	if len(title) <= 80 && normalizeName(title) != "" {
		return title
	}
	_, params, err := mime.ParseMediaType(h.Get("content-disposition"))
	if err != nil {
		return ""
	}
	name := trimYAML(strings.TrimSpace(params["filename"]))
	if len(name) > 80 {
		return ""
	}
	return normalizeName(name)
}

type Subscription struct {
	Name  string
	Usage *Usage
}

type Usage struct {
	Total     uint64  `json:"total_bytes,omitempty"`
	Remaining *uint64 `json:"remaining_bytes,omitempty"`
	Expires   int64   `json:"expires_at_unix_ms,omitempty"`
}

func parseUsage(header string) *Usage {
	var u Usage
	var upload, download uint64
	var hasUpload, hasDownload bool
	for field := range strings.SplitSeq(header, ";") {
		key, value, ok := strings.Cut(field, "=")
		if !ok {
			continue
		}
		n, err := strconv.ParseUint(strings.TrimSpace(value), 10, 64)
		if err != nil {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "total":
			u.Total = n
		case "upload":
			upload, hasUpload = n, true
		case "download":
			download, hasDownload = n, true
		case "expire":
			if n <= 253402300799 { // Last Unix second in year 9999.
				u.Expires = int64(n) * 1000
			}
		}
	}
	if u.Total == 0 && u.Expires == 0 {
		return nil
	}
	if u.Total > 0 && hasUpload && hasDownload {
		left := u.Total - min(upload, u.Total)
		left -= min(download, left)
		u.Remaining = &left
	}
	return &u
}

func Download(ctx context.Context, raw, version string) ([]byte, Subscription, error) {
	failed := errors.New("Profile download failed")
	if !ValidURL(raw) {
		return nil, Subscription{}, failed
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, raw, nil)
	if err != nil {
		return nil, Subscription{}, failed
	}
	req.Header.Set("User-Agent", "clash-verge/v"+version)
	// Bound each response wait independently from the total download budget.
	timer := time.AfterFunc(idleTimeout, cancel)
	defer timer.Stop()
	resp, err := download.Do(req)
	if err != nil {
		return nil, Subscription{}, failed
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 || resp.ContentLength > 16<<20 {
		return nil, Subscription{}, failed
	}
	timer.Reset(idleTimeout)
	b, err := io.ReadAll(io.LimitReader(idleReader{resp.Body, timer}, (16<<20)+1))
	if err != nil || len(b) > 16<<20 || len(b) == 0 {
		return nil, Subscription{}, failed
	}
	return b, Subscription{Name: metadataName(resp.Header), Usage: parseUsage(resp.Header.Get("Subscription-Userinfo"))}, nil
}
