package main

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"strings"
	"time"
)

// A missing field in an event means unchanged. An explicit null clears it.
// The fields projected here contain only values and immutable strings.
type optional[T any] struct{ Value T }

func (o *optional[T]) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		var clearValue T
		o.Value = clearValue
		return nil
	}
	return json.Unmarshal(b, &o.Value)
}

type identity struct{ ID, Name string }

type sample struct {
	Up    uint64 `json:"upload_bytes_per_second"`
	Down  uint64 `json:"download_bytes_per_second"`
	State string
}

type flows []connection

// Keep one immutable list shared by the subscription and the view. An
// omitted connections field reuses it. A replacement never edits old rows.
func (f *flows) UnmarshalJSONFrom(dec *jsontext.Decoder) error {
	start, err := dec.ReadToken()
	if err != nil || start.Kind() == 'n' {
		*f = nil
		return err
	}
	if start.Kind() != '[' {
		return errReply
	}
	hint := bytes.Count(dec.UnreadBuffer(), []byte(`"destination_ip"`))
	rows := make(flows, 0, min(maxConnections, hint))
	var r flow
	for dec.PeekKind() != ']' {
		if len(rows) >= maxConnections {
			return errReply
		}
		clear(r.Chains)
		r = flow{Chains: r.Chains[:0]}
		if err := jsonv2.UnmarshalDecode(dec, &r); err != nil {
			return err
		}
		rows = append(rows, r.project())
	}
	_, err = dec.ReadToken()
	*f = rows
	return err
}

type status struct {
	Supervisor struct {
		Lifecycle string
		Session   int64    `json:"started_at_unix_ms"`
		Health    []string `json:"health_reasons"`
	}
	Core struct{ Lifecycle string }
	Tun  struct {
		Effective bool
		Reason    optional[string]
	}
	Profile     optional[identity] `json:"active_profile"`
	Group       optional[string]   `json:"primary_proxy_group"`
	Node        optional[identity] `json:"selected_node"`
	Traffic     sample
	Count       int `json:"connection_count"`
	Connections flows
	Generation  optional[uint64]                           `json:"runtime_generation"`
	Apply       string                                     `json:"apply_state"`
	Runtime     struct{ Recovery struct{ Status string } } `json:"runtime_apply"`
	Probes      struct {
		Count   int `json:"active_node_count"`
		Testing int `json:"in_flight_count"`
	} `json:"probe_queue"`
	Streams struct{ Traffic, Connections, Logs string } `json:"stream_health"`
	Changes *proxyUpdate                                `json:"proxy_update"`
	at      int64
}

func (s status) sameTray(t status) bool {
	return s.key() == t.key() && s.Core == t.Core && s.Tun == t.Tun && s.Apply == t.Apply &&
		s.Node == t.Node && s.Group == t.Group && s.Supervisor.Lifecycle == t.Supervisor.Lifecycle
}

func (s status) online() bool { return s.Core.Lifecycle == "ready" && s.Tun.Effective }

func (s status) liveTraffic() bool {
	return s.online() && s.Traffic.State == "fresh" && s.Streams.Traffic == "healthy"
}

func (s status) configured() bool { return s.Profile.Value.ID != "" && s.Generation.Value != 0 }

func (s status) key() scope {
	return scope{s.Supervisor.Session, s.Profile.Value.ID, s.Generation.Value}
}

type scope struct {
	session    int64
	profile    string
	generation uint64
}

type flow struct {
	Network, Host, Rule string
	HostSource          string `json:"host_source"`
	SniffedHost         string `json:"sniffed_host"`
	TailscaleName       string `json:"tailscale_name"`
	Process             string
	IP                  string `json:"destination_ip"`
	Port                string `json:"destination_port"`
	Chains              []string
	Payload             string `json:"rule_payload"`
	Upload              uint64 `json:"upload_bytes"`
	Download            uint64 `json:"download_bytes"`
}

type connection struct {
	destination, source, address, network, rule, chain string
	sniffedHost, tailscaleName, process, title, port   string
	ipOnly                                             bool
	upload, download                                   uint64
}

var nameSources = map[string]string{
	"fake_ip": "Fake-IP", "dns_mapping": "DNS mapping", "hosts": "Hosts",
	"sniffed": "Sniffed", "ip_only": "IP only", "unknown": "Unknown",
}

func (f flow) project() connection {
	c := connection{
		destination: f.Host, source: nameSources[f.HostSource], sniffedHost: f.SniffedHost,
		tailscaleName: f.TailscaleName, process: f.Process,
		address: f.IP, port: f.Port, network: strings.ToUpper(f.Network),
		ipOnly: f.Host == "" || f.HostSource == "ip_only",
		rule:   f.Rule, upload: f.Upload, download: f.Download,
	}
	if strings.Contains(f.IP, ":") {
		if ip, err := netip.ParseAddr(f.IP); err == nil {
			c.address = ip.Unmap().String()
		}
	}
	if c.destination == "" || c.ipOnly && f.IP != "" {
		c.destination = f.IP
	}
	c.title = c.destination
	if c.ipOnly {
		c.title = fallback(c.tailscaleName, fallback(c.address, c.destination))
		if c.tailscaleName != "" {
			c.source = "Tailscale"
		} else if c.process != "" && c.title != "" {
			c.title = c.process + "  ·  " + c.title
		}
	}
	if f.Port != "" {
		if c.address == "" {
			c.address = "Port " + f.Port
		} else {
			c.address = net.JoinHostPort(c.address, f.Port)
		}
	}
	if f.Payload != "" {
		c.rule += " · " + f.Payload
	}
	var chain strings.Builder
	for i := len(f.Chains) - 1; i >= 0; i-- {
		if chain.Len() > 0 {
			chain.WriteString(" → ")
		}
		chain.WriteString(f.Chains[i])
	}
	c.chain = chain.String()
	return c
}

type streamFrame struct {
	header
	Error  *failure
	Stream string
	Item   struct {
		Kind            string
		Sequence        uint64
		Timestamp       int64 `json:"timestamp_unix_ms"`
		Snapshot, Event json.RawMessage
	}
}

type subscription struct {
	current status
	seq     uint64
}

func (w *subscription) merge(f streamFrame) (status, error) {
	item := f.Item
	data := item.Snapshot
	if w.current.at == 0 {
		if item.Kind != "snapshot" {
			return status{}, errReply
		}
	} else {
		if item.Kind != "event" || item.Sequence == 0 || item.Sequence != w.seq+1 {
			return status{}, errReply
		}
		data = item.Event
	}
	if item.Timestamp <= 0 || len(data) == 0 || data[0] != '{' {
		return status{}, errReply
	}
	// A proxy update is a one-shot event, never part of the next merge.
	w.current.Changes = nil
	if json.Unmarshal(data, &w.current) != nil || w.current.Supervisor.Lifecycle == "" ||
		w.current.Core.Lifecycle == "" || !w.current.Changes.valid() {
		return status{}, errReply
	}
	w.seq = item.Sequence
	w.current.at = item.Timestamp
	// Health is decoded in place on the next delta.
	s := w.current
	w.current.Changes = nil
	s.Supervisor.Health = slices.Clone(s.Supervisor.Health)
	return s, nil
}

type update struct {
	early            *earlyRead
	status           status
	initial, push    bool
	changes          *proxyUpdate
	rows             []connection
	err              error
	stopped, desired bool
}

const (
	maxConnections = 1 << 15 // Matches the Supervisor's bounded Core frame projection.
	summaryFeed    = "subscribe_summary"
	fullFeed       = "subscribe_connections"
	legacyFullFeed = "subscribe_status"
	proxyFeed      = "subscribe_proxies"
)

var errLegacyFeed = errors.New("The Supervisor does not support this subscription.")

func (cl *client) stream(ctx context.Context, op string, emit func(update) bool, delay *time.Duration) error {
	full := op == fullFeed || op == legacyFullFeed
	const limit = 5 * time.Second
	p, err := cl.open(ctx, op, nil, limit)
	if err != nil {
		return err
	}
	defer p.close()
	var buf []byte
	var w subscription
	initial := true
	for {
		var frame streamFrame
		if err := p.read(&buf, &frame); err != nil {
			return err
		}
		// A long-lived subscription can outlast a large connection burst.
		if full && cap(buf) > max(256<<10, 4*(len(frame.Item.Snapshot)+len(frame.Item.Event))) {
			buf = nil
		}
		// Older V1 servers reject an unknown operation either before or
		// after decoding the request ID. Only fall back before a baseline.
		if (op == proxyFeed || op == fullFeed) && w.current.at == 0 && frame.Version == 1 &&
			(frame.ID == 0 || frame.ID == p.ID) && frame.Stream == "" &&
			frame.Error != nil && frame.Error.Code == "protocol_mismatch" {
			return errLegacyFeed
		}
		if frame.header != p.header {
			return errReply
		}
		if frame.Stream == "heartbeat" {
			continue
		}
		if frame.Stream != "status" {
			return errReply
		}
		s, err := w.merge(frame)
		if err != nil {
			return err
		}
		if err = p.SetReadDeadline(time.Now().Add(limit)); err != nil {
			return errContact
		}
		*delay = 500 * time.Millisecond
		if age := time.Since(time.UnixMilli(s.at)); age > limit {
			if op == proxyFeed {
				return errContact
			}
			emit(update{err: fmt.Errorf("Status delayed by %.0fs", age.Seconds())})
			continue
		}
		var rows []connection
		if full {
			rows = s.Connections
		}
		s.Connections = nil
		changes := s.Changes
		s.Changes = nil
		// A speedless tray can coalesce telemetry until a structural
		// change. Restoring the window starts a fresh subscription.
		if emit(update{status: s, rows: rows, initial: initial, push: op == proxyFeed, changes: changes}) && !full {
			if err := p.waitForChange(ctx, &w, limit); err != nil {
				return err
			}
		}
		initial = false
	}
}

func (cl *client) watch(ctx context.Context, op string, emit func(update) bool) {
	delay := 500 * time.Millisecond
	for ctx.Err() == nil {
		err := cl.stream(ctx, op, emit, &delay)
		if err == errLegacyFeed && ctx.Err() == nil {
			fallback := summaryFeed
			if op == fullFeed {
				fallback = legacyFullFeed
			}
			err = cl.stream(ctx, fallback, emit, &delay)
		}
		if ctx.Err() != nil {
			return
		}
		emit(update{err: err, stopped: cl.stopped()})
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(delay*2, 8*time.Second)
	}
}
