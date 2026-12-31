package control

import (
	"context"
	"encoding/json"
	"maps"
	"net/netip"
	"reflect"
	"slices"
	"strconv"
	"time"

	"github.com/zoubingwu/ratash/internal/conninfo"
	"github.com/zoubingwu/ratash/internal/doctor"
	"github.com/zoubingwu/ratash/internal/mihomo"
)

type rates struct {
	Up   uint64 `json:"up"`
	Down uint64 `json:"down"`
	At   int64  `json:"-"`
}

type telemetry struct {
	history [300]rates
	index   int
	flows   mihomo.Connections
	flowsAt int64
	streams map[string]string
}

func (t *telemetry) connectionHealth(now time.Time) string {
	health := t.streams["connections"]
	if health == "" {
		return "disconnected"
	}
	if health == "healthy" && now.UnixMilli()-t.flowsAt > 10000 {
		return "stale"
	}
	return health
}

// Keep destination names and addresses out of doctor snapshots.
func (t *telemetry) connectionNames() object {
	var named, ipOnly, sniffed, fake int
	for _, row := range t.flows.Rows {
		switch row.HostSource {
		case "ip_only":
			ipOnly++
			continue
		case "sniffed":
			sniffed++
		case "fake_ip":
			fake++
		}
		if row.Host != nil {
			named++
		}
	}
	n := len(t.flows.Rows)
	return object{
		"sampled": n, "total": t.flows.Count, "truncated": n < t.flows.Count,
		"named": named, "ip_only": ipOnly, "unknown": n - named - ipOnly,
		"sniffed": sniffed, "fake_ip": fake, "observed_at_unix_ms": t.flowsAt,
	}
}

func (s *Supervisor) stream(ctx context.Context, kind, state string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if s.telemetry.streams == nil {
		s.telemetry.streams = map[string]string{}
	}
	if kind == "logs" && state == "disconnected" {
		s.event("warn", "Core log stream disconnected")
	}
	if kind == "logs" && state == "healthy" {
		s.event("info", "Core log stream connected")
	}
	s.telemetry.streams[kind] = state
}

func (s *Supervisor) observe(ctx context.Context, core *mihomo.Client, kind string) {
	delay := 250 * time.Millisecond
	for ctx.Err() == nil {
		s.stream(ctx, kind, "connecting")
		_ = core.Subscribe(ctx, kind, func() {
			// An established log stream can be quiet indefinitely. Traffic and
			// connection streams require fresh frames before reporting health.
			if kind == "logs" {
				s.stream(ctx, kind, "healthy")
			}
		}, func(frame []byte) error {
			now := time.Now().UnixMilli()
			var sample rates
			var flows mihomo.Connections
			var log struct{ Type, Payload string }
			var err error
			switch kind {
			case "traffic":
				err = json.Unmarshal(frame, &sample)
				sample.At = now
			case "connections":
				flows, err = mihomo.DecodeConnections(frame)
			case "logs":
				err = json.Unmarshal(frame, &log)
			}
			if err != nil {
				return err
			}
			delay = 250 * time.Millisecond
			s.mu.Lock()
			if ctx.Err() != nil {
				s.mu.Unlock()
				return ctx.Err()
			}
			t := &s.telemetry
			t.streams[kind] = "healthy"
			switch kind {
			case "traffic":
				t.history[t.index] = sample
				t.index = (t.index + 1) % len(t.history)
			case "connections":
				t.flows = flows
				t.flowsAt = now
			}
			s.mu.Unlock()
			if kind == "logs" {
				switch log.Type {
				case "warning":
					log.Type = "warn"
				case "debug", "info", "warn", "error":
				default:
					log.Type = "error"
				}
				s.logs.append(logRecord{Time: now, Level: log.Type, Source: "core_api", Message: log.Payload})
			}
			return nil
		})
		s.stream(ctx, kind, "disconnected")
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		delay = min(10*time.Second, 2*delay)
	}
}

func restartStatus(pending bool, attempts int, ms int64) object {
	var diagnostic any
	if !pending && attempts >= 3 {
		diagnostic = "restart_limit_reached"
	}
	return object{"pending": pending, "attempts": attempts, "backoff_ms": optional(ms), "diagnostic": diagnostic}
}

// Earlier V1 clients reject status frames containing more than 256 rows.
const legacyConnectionLimit = 256

func (s *Supervisor) Status() object {
	return s.snapshot(legacyConnectionLimit)
}

func (s *Supervisor) snapshot(connectionLimit int) object {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status(connectionLimit, time.Now())
}

// Enrich only requested lists, outside the Supervisor lock. Peer names are
// display hints and must never replace the Core's routing evidence.
func labelConnections(ctx context.Context, m object, lookup func(context.Context) conninfo.Names) {
	if m["stream_health"].(map[string]string)["connections"] != "healthy" {
		return
	}
	type labeled struct {
		*mihomo.Connection
		Process       string `json:"process,omitempty"`
		TailscaleName string `json:"tailscale_name,omitempty"`
	}
	rows := m["connections"].([]mihomo.Connection)
	var names conninfo.Names
	var owners conninfo.Owners
	var display []labeled
	for i, row := range rows {
		if row.IP == nil {
			continue
		}
		ip, err := netip.ParseAddr(*row.IP)
		if err != nil {
			continue
		}
		ip = ip.Unmap()
		if lookup != nil && conninfo.TailscaleAddress(ip) {
			names = lookup(ctx)
			lookup = nil
		}
		var port string
		if row.Port != nil {
			port = *row.Port
		}
		name := names.Label(ip, port)
		var process string
		if name == "" && row.HostSource == "ip_only" && ip.Is6() && row.Source.IsValid() && row.Process == "" {
			if n, err := strconv.ParseUint(port, 10, 16); err == nil && n != 0 {
				process = owners.Name(ctx, row.Network, row.Source, netip.AddrPortFrom(ip, uint16(n)))
			}
		}
		if name == "" && process == "" {
			continue
		}
		if display == nil {
			// Share immutable Core rows even when just one needs a label.
			display = make([]labeled, len(rows))
			for j := range rows {
				display[j].Connection = &rows[j]
				display[j].Process = rows[j].Process
			}
			m["connections"] = display
		}
		display[i].TailscaleName = name
		if process != "" {
			display[i].Process = process
		}
	}
}

func (s *Supervisor) doctorSnapshot(ctx context.Context) object {
	id, settings := s.doctorSettings(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	m := s.status(0, now)
	if settings != nil && s.instance == id.Instance && s.st.Generation == id.Generation && s.pid == id.PID {
		m["network"] = settings
	}
	health := s.telemetry.connectionHealth(now)
	m["stream_health"].(map[string]string)["connections"] = health
	if health == "healthy" && m["core"].(object)["lifecycle"] == "ready" {
		m["connection_names"] = s.telemetry.connectionNames()
	}
	return m
}

// Keep controller I/O off the regular status path and outside both locks.
// A busy or replaced Core supplies no listener ownership evidence.
func (s *Supervisor) doctorSettings(ctx context.Context) (InstanceIdentity, *doctor.Settings) {
	if !s.tx.TryLock() {
		return InstanceIdentity{}, nil
	}
	core, cfg := s.core, s.applied
	id := s.Identity()
	s.tx.Unlock()
	if id.Instance == 0 || cfg == nil {
		return id, nil
	}
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	in, err := core.Inbounds(ctx)
	if err != nil {
		return id, nil
	}
	settings := doctor.Settings{
		TUN: *in.TUN.Enable, Device: in.TUN.Device, IPv6: in.IPv6, TUNIPv6: len(in.TUN.Inet6) > 0,
		DNSIPv6: cfg.DNSIPv6, Fake4: cfg.Fake4, Fake6: cfg.Fake6,
	}
	switch {
	case in.Mixed >= 1024:
		settings.Proxy, settings.Port = "http", in.Mixed
	case in.HTTP >= 1024:
		settings.Proxy, settings.Port = "http", in.HTTP
	case in.SOCKS >= 1024:
		settings.Proxy, settings.Port = "socks5", in.SOCKS
	}
	return id, &settings
}

func Stopped() object {
	s := &Supervisor{started: time.Now()}
	return s.offline()
}

func (s *Supervisor) offline() object {
	m := s.status(0, s.started)
	m["supervisor"] = object{"lifecycle": "stopped", "uptime_seconds": 0, "started_at_unix_ms": s.started.UnixMilli(), "health_reasons": []string{}}
	m["core"].(object)["lifecycle"] = "stopped"
	m["memory_bytes"] = nil
	m["probe_queue"].(object)["oldest_due_age_ms"] = nil
	m["tun"] = object{"requested": true, "capable": false, "effective": false, "reason": "core_unavailable"}
	return m
}

func (s *Supervisor) status(connectionLimit int, now time.Time) object {
	var active, group, selected, latency, reason any
	var generation uint64
	var pending bool
	lifecycle := "ready"
	reasons := []string{}
	for _, cause := range []string{"runtime_recovery", "configuration_storage", "selection_compensation", "configuration_projection", "probe_scheduler", "selection_restoration"} {
		if s.health[cause] {
			reasons = append(reasons, cause)
		}
	}
	if len(reasons) > 0 {
		lifecycle = "degraded"
	}
	core := "unconfigured"
	reason = "no_active_profile"
	if s.st != nil {
		generation = s.st.Generation
		if p := s.st.Active(); p != nil {
			active = mihomo.Identity{ID: p.ID, Name: p.Name}
			core = "degraded"
			reason = "core_unavailable"
			if s.instance != 0 {
				core = "ready"
				reason = nil
			}
			pending = s.restore < selectionAttempts && len(s.st.Selections()) > 0
		}
	}
	apply := s.apply
	if apply == nil {
		apply = object{"phase": "idle", "candidate_generation": nil, "committed_generation": optional(generation), "recovery": recovery("not_required", 0)}
	}
	phase := apply["phase"]
	if phase == "succeeded" {
		phase = "idle"
	}
	if phase == "applying" || phase == "recovering" {
		core = "reloading"
	}
	if s.view != nil && s.view.Primary != nil {
		g := s.view.Primary
		group = g.Name
		if g.Selected != nil {
			selected = g.Selected
			if p := s.probes.nodes[g.Selected.ID]; p != nil && p.reading.Time != nil {
				latency = object{"node_id": p.id, "delay_ms": p.reading.Delay, "sampled_at_unix_ms": p.reading.Time, "state": p.reading.Freshness, "probe_generation": s.probeGeneration}
			}
		}
	}
	restart := s.restart
	if restart == nil {
		restart = restartStatus(false, 0, 0)
	}
	t := &s.telemetry
	streams := map[string]string{"connections": "disconnected", "traffic": "disconnected", "logs": "disconnected"}
	maps.Copy(streams, t.streams)
	if connectionLimit == mihomo.MaxConnections {
		streams["connections"] = t.connectionHealth(now)
	}
	sample := t.history[(t.index+len(t.history)-1)%len(t.history)]
	freshness := "unavailable"
	if sample.At > 0 {
		freshness = "fresh"
		if now.UnixMilli()-sample.At > 10000 || streams["traffic"] != "healthy" {
			freshness = "stale"
		}
	}
	rows := []mihomo.Connection{}
	if n := min(connectionLimit, len(t.flows.Rows)); n > 0 {
		rows = t.flows.Rows[:n:n]
		if n < len(t.flows.Rows) {
			// A legacy subscriber retains its sample until the next delta.
			rows = slices.Clone(rows)
		}
	}
	return object{
		"supervisor":     object{"lifecycle": lifecycle, "started_at_unix_ms": s.started.UnixMilli(), "uptime_seconds": int64(now.Sub(s.started) / time.Second), "health_reasons": reasons},
		"core":           object{"lifecycle": core, "pid": optional(s.pid), "instance_generation": optional(s.instance), "restart": restart},
		"tun":            object{"requested": true, "capable": s.instance != 0, "effective": s.instance != 0, "reason": reason},
		"active_profile": active, "primary_proxy_group": group, "selected_node": selected, "latency": latency,
		"traffic":          object{"upload_bytes_per_second": sample.Up, "download_bytes_per_second": sample.Down, "sampled_at_unix_ms": optional(sample.At), "state": freshness},
		"connection_count": t.flows.Count, "upload_total_bytes": t.flows.UploadTotal, "download_total_bytes": t.flows.DownloadTotal, "memory_bytes": t.flows.Memory, "connections": rows,
		"runtime_generation": optional(generation), "apply_state": phase, "runtime_apply": apply, "selection_restore_pending": pending, "probe_queue": s.metrics(now), "stream_health": streams,
	}
}

type subscription struct {
	signal  chan struct{}
	changes map[string]mihomo.Reading
	changed bool
}

type reading struct {
	ID string `json:"id"`
	mihomo.Reading
}

func (s *Supervisor) notify() {
	for sub := range s.subscribers {
		wake(sub.signal)
	}
}

// Register before taking the baseline. Each subscriber retains at most one
// volatile reading per Node between sends, regardless of the producer rate.
func (s *Supervisor) subscribe(ctx context.Context, in input, reply func(object) error) {
	sub := &subscription{signal: make(chan struct{}, 1)}
	var connectionLimit int
	switch in.op {
	case "subscribe_proxies":
		sub.changes = map[string]mihomo.Reading{}
	case "subscribe_status":
		connectionLimit = legacyConnectionLimit
	case "subscribe_connections":
		connectionLimit = mihomo.MaxConnections
	}
	s.mu.Lock()
	s.subscribers[sub] = true
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.subscribers, sub); s.mu.Unlock() }()
	ticks := time.NewTicker(time.Second)
	defer ticks.Stop()
	var prior object
	var seq uint64
	if in.after != nil {
		seq = *in.after
	}
	for {
		now := time.Now()
		s.mu.Lock()
		current := s.status(connectionLimit, now)
		var update object
		if sub.changed && s.view != nil && prior != nil {
			rows := make([]reading, 0, len(sub.changes))
			for id, r := range sub.changes {
				rows = append(rows, reading{id, r})
			}
			clear(sub.changes)
			sub.changed = false
			update = object{"snapshot_id": s.view.Snapshot, "probe_generation": s.probeGeneration, "nodes": rows}
		}
		s.mu.Unlock()
		if in.op == "subscribe_connections" {
			labelConnections(ctx, current, s.tailnet.Snapshot)
		}
		seq++
		item := object{"sequence": seq, "timestamp_unix_ms": now.UnixMilli()}
		if prior == nil {
			item["kind"] = "snapshot"
			item["snapshot"] = current
		} else {
			delta := object{}
			for k, v := range current {
				if !reflect.DeepEqual(v, prior[k]) {
					delta[k] = v
				}
			}
			if update != nil {
				delta["proxy_update"] = update
			}
			item["kind"] = "event"
			item["event"] = delta
		}
		if reply(object{"stream": "status", "item": item}) != nil {
			return
		}
		prior = current
		select {
		case <-ctx.Done():
			return
		case <-s.ctx.Done():
			return
		case <-ticks.C:
		case <-sub.signal:
		}
	}
}
