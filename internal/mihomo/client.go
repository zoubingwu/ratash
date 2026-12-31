package mihomo

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

var errInvalid = errors.New("invalid Mihomo response")
var ErrUnavailable = errors.New("Mihomo is unavailable")

type Client struct {
	token  string
	http   *http.Client
	socket websocket.Dialer
}

func New(path, secret string) *Client {
	conn := func(ctx context.Context, _, _ string) (net.Conn, error) { return dial(ctx, path) }
	tr := &http.Transport{DialContext: conn, MaxIdleConnsPerHost: 32, MaxConnsPerHost: 40, IdleConnTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10, DisableCompression: true}
	return &Client{secret, &http.Client{Transport: tr, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, websocket.Dialer{NetDialContext: conn, HandshakeTimeout: 5 * time.Second}}
}

func (c *Client) Close() { c.http.CloseIdleConnections() }
func (c *Client) request(ctx context.Context, path string, body []byte, output any) error {
	if c.token == "" {
		return ErrUnavailable
	}
	method := http.MethodGet
	if body != nil {
		method = http.MethodPut
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://localhost"+path, bytes.NewReader(body))
	if err != nil {
		return errInvalid
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return ErrUnavailable
	}
	if output == nil && resp.StatusCode == 204 {
		return nil
	}
	mediatype, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if resp.StatusCode != 200 || mediatype != "application/json" || output == nil {
		return errInvalid
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, (64<<20)+1))
	if err != nil || len(data) > 64<<20 || json.Unmarshal(data, output) != nil {
		return errInvalid
	}
	return nil
}

func (c *Client) Ready(ctx context.Context) error {
	var v struct {
		Meta    bool
		Version string
	}
	if err := c.request(ctx, "/version", nil, &v); err != nil {
		return err
	}
	if !v.Meta || strings.TrimPrefix(v.Version, "v") != "1.19.35" {
		return errInvalid
	}
	return nil
}

func (c *Client) Catalog(ctx context.Context, order []string, generation uint64, previous *Catalog) (*Catalog, error) {
	var p proxies
	var ext providers
	if err := c.request(ctx, "/proxies", nil, &p); err != nil {
		return nil, err
	}
	if err := c.request(ctx, "/providers/proxies", nil, &ext); err != nil && !errors.Is(err, ErrUnavailable) {
		return nil, err
	}
	return project(p, ext, order, generation, previous)
}

func (c *Client) Select(ctx context.Context, group, name string) error {
	if group == "" || name == "" {
		return errInvalid
	}
	body, _ := json.Marshal(map[string]string{"name": name})
	return c.request(ctx, "/proxies/"+url.PathEscape(group)+"/", body, nil)
}

func (c *Client) Probe(ctx context.Context, n Node) (uint64, error) {
	path := "/proxies/" + url.PathEscape(n.Name) + "/delay"
	if n.Source != nil && n.Source.Kind == "provider" {
		path = "/providers/proxies/" + url.PathEscape(n.Source.Provider) + "/" + url.PathEscape(n.Name) + "/healthcheck"
	}
	var result struct{ Delay *uint64 }
	err := c.request(ctx, path+"?url=https%3A%2F%2Fwww.gstatic.com%2Fgenerate_204&timeout=5000", nil, &result)
	if err != nil {
		return 0, err
	}
	if result.Delay == nil {
		return 0, errInvalid
	}
	return *result.Delay, nil
}

// Subscribe opens one generation-scoped stream. Closing the owning context
// interrupts an idle reader, including a log stream with no pending messages.
func (c *Client) Subscribe(ctx context.Context, kind string, opened func(), receive func([]byte) error) error {
	path := "/" + kind
	switch kind {
	case "logs":
		path += "?level=debug"
	case "traffic", "connections":
	default:
		return errInvalid
	}
	socket, resp, err := c.socket.DialContext(ctx, "ws://localhost"+path, http.Header{"Authorization": {"Bearer " + c.token}})
	if resp != nil {
		resp.Body.Close()
	}
	if err != nil {
		return ErrUnavailable
	}
	defer socket.Close()
	cancel := context.AfterFunc(ctx, func() { socket.Close() })
	defer cancel()
	socket.SetReadLimit(16 << 20)
	opened()
	for {
		if kind != "logs" {
			socket.SetReadDeadline(time.Now().Add(10 * time.Second))
		}
		message, b, err := socket.ReadMessage()
		if err != nil {
			return ErrUnavailable
		}
		if message != websocket.TextMessage || receive(b) != nil {
			return errInvalid
		}
	}
}

type Connection struct {
	ID          string         `json:"id"`
	Network     string         `json:"network"`
	Host        *string        `json:"host"`
	HostSource  string         `json:"host_source"`
	SniffedHost string         `json:"sniffed_host,omitempty"`
	Process     string         `json:"process,omitempty"`
	Source      netip.AddrPort `json:"-"`
	IP          *string        `json:"destination_ip"`
	Port        *string        `json:"destination_port"`
	Chains      []string       `json:"chains"`
	Rule        string         `json:"rule"`
	Payload     *string        `json:"rule_payload"`
	Up          uint64         `json:"upload_bytes"`
	Down        uint64         `json:"download_bytes"`
}

// A normal v1.19.35 connection uses over 512 bytes even with empty names.
// This fits all such rows in a 16 MiB frame and bounds malformed tiny rows.
const MaxConnections = 1 << 15

type Connections struct {
	Count                      int
	UploadTotal, DownloadTotal uint64
	Memory                     *uint64
	Rows                       []Connection
}

// MatchesHost compares names or equivalent IP literals without resolving them.
func MatchesHost(query string, candidates ...string) bool {
	canonical := func(s string) string {
		if strings.Contains(s, ":") {
			if ip, err := netip.ParseAddr(strings.Trim(s, "[]")); err == nil {
				return ip.Unmap().String()
			}
		}
		return s
	}
	query = canonical(query)
	for _, name := range candidates {
		if sameHost(query, canonical(name)) {
			return true
		}
	}
	return false
}

func sameHost(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(strings.TrimSuffix(a, "."), strings.TrimSuffix(b, "."))
}

func bounded(s string) string {
	if len(s) > 512 {
		return strings.ToValidUTF8(s[:512], "")
	}
	return s
}

func optional(s string) *string {
	if s == "" {
		return nil
	}
	s = bounded(s)
	return &s
}

type connectionMetadata struct {
	Network, Host, SniffHost, DNSMode, DestinationIP, DestinationPort, Process string
	SourceIP, SourcePort                                                       string
}

func (m connectionMetadata) source(hostSource string) netip.AddrPort {
	if hostSource != "ip_only" || m.Process != "" || !strings.Contains(m.SourceIP, ":") {
		return netip.AddrPort{}
	}
	addr, err := netip.ParseAddr(m.SourceIP)
	port, e := strconv.ParseUint(m.SourcePort, 10, 16)
	if err != nil || e != nil || port == 0 {
		return netip.AddrPort{}
	}
	return netip.AddrPortFrom(addr, uint16(port))
}

// With override-destination, Mihomo copies sniffHost into host and resets
// dnsMode. Otherwise the name used for rules can differ from the destination.
func (m *connectionMetadata) name() (*string, string, string) {
	name := m.Host
	if name == "" {
		name = m.SniffHost
	}
	if name == "" {
		if m.DestinationIP != "" {
			return nil, "ip_only", ""
		}
		return nil, "unknown", ""
	}
	// Keep the literal even when it only appears in Host. Prefer a real
	// sniffed name if the destination already accounts for the literal.
	if ip, err := netip.ParseAddr(strings.Trim(name, "[]")); err == nil {
		if m.DestinationIP == "" {
			m.DestinationIP = ip.String()
		}
		if m.SniffHost == "" || sameHost(name, m.SniffHost) {
			return optional(name), "ip_only", ""
		}
		dest, _ := netip.ParseAddr(m.DestinationIP)
		if ip.Unmap() == dest.Unmap() && net.ParseIP(strings.Trim(m.SniffHost, "[]")) == nil {
			return optional(m.SniffHost), "sniffed", ""
		}
		return optional(name), "unknown", bounded(m.SniffHost)
	}
	host := optional(name)
	source := "unknown"
	switch {
	case sameHost(name, m.SniffHost):
		return host, "sniffed", ""
	case m.DNSMode == "fake-ip":
		source = "fake_ip"
	case m.DNSMode == "redir-host":
		source = "dns_mapping"
	case m.DNSMode == "hosts":
		source = "hosts"
	}
	return host, source, bounded(m.SniffHost)
}

func DecodeConnections(frame []byte) (Connections, error) {
	var snap struct {
		UploadTotal, DownloadTotal uint64
		Memory                     *uint64
		Connections                connectionRows
	}
	// The pinned Core emits one metadata object per row. Use it only
	// as a capacity hint, since empty or malformed rows can lack one.
	snap.Connections.rows = make([]Connection, 0, min(MaxConnections, bytes.Count(frame, []byte(`"metadata"`))))
	if json.Unmarshal(frame, &snap) != nil {
		return Connections{}, errInvalid
	}
	return Connections{
		Count: snap.Connections.count, Rows: snap.Connections.rows,
		UploadTotal: snap.UploadTotal, DownloadTotal: snap.DownloadTotal, Memory: snap.Memory,
	}, nil
}

type connectionRows struct {
	count int
	rows  []Connection
}

type connectionRecord struct {
	ID, Rule, RulePayload string
	Upload, Download      uint64
	Chains                []string
	Metadata              connectionMetadata
}

// Project each row immediately instead of copying the entire Core frame
// into individual RawMessages. Keep counting after the projection limit.
func (c *connectionRows) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	c.count, c.rows = 0, c.rows[:0]
	start, err := dec.ReadToken()
	if err != nil || start.Kind() == 'n' {
		return err
	}
	if start.Kind() != '[' {
		return errInvalid
	}
	var r connectionRecord
	for dec.PeekKind() != ']' {
		c.count++
		if c.count > MaxConnections {
			if err := dec.SkipValue(); err != nil {
				return err
			}
			continue
		}
		clear(r.Chains)
		r = connectionRecord{Chains: r.Chains[:0]}
		if err := jsonv2.UnmarshalDecode(dec, &r); err != nil {
			return err
		}
		m := r.Metadata
		host, source, sniffed := m.name()
		chain := make([]string, min(16, len(r.Chains)))
		for i := range chain {
			chain[i] = bounded(r.Chains[i])
		}
		c.rows = append(c.rows, Connection{
			ID: bounded(r.ID), Network: bounded(m.Network), Host: host,
			HostSource: source, SniffedHost: sniffed, Source: m.source(source),
			Process: bounded(m.Process[strings.LastIndexAny(m.Process, `/\`)+1:]),
			IP:      optional(m.DestinationIP), Port: optional(m.DestinationPort),
			Chains: chain, Rule: bounded(r.Rule), Payload: optional(r.RulePayload),
			Up: r.Upload, Down: r.Download,
		})
	}
	_, err = dec.ReadToken()
	return err
}

// Inbounds is the allowlisted subset of /configs needed by doctor. Listener
// ports and the allocated TUN name can differ from the requested settings.
type Inbounds struct {
	IPv6  bool   `json:"ipv6"`
	HTTP  uint16 `json:"port"`
	Mixed uint16 `json:"mixed-port"`
	SOCKS uint16 `json:"socks-port"`
	TUN   struct {
		Enable *bool    `json:"enable"`
		Device string   `json:"device"`
		Inet6  []string `json:"inet6-address"`
	} `json:"tun"`
}

func (c *Client) Inbounds(ctx context.Context) (Inbounds, error) {
	var in Inbounds
	if err := c.request(ctx, "/configs", nil, &in); err != nil {
		return Inbounds{}, err
	}
	if in.TUN.Enable == nil || len(in.TUN.Device) > 128 {
		return Inbounds{}, errInvalid
	}
	return in, nil
}
