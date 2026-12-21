package main

import (
	"context"
	"slices"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

const (
	clockText = iota
	upText
	downText
	countText
	chart
)

type history [45]sample

func (h *history) push(s sample) {
	copy(h[:], h[1:])
	h[len(h)-1] = s
}

func (h *history) peak() uint64 {
	top := uint64(1024)
	for _, s := range h {
		top = max(top, s.Up, s.Down)
	}
	return top
}

func rate(s status, down bool) string {
	if !s.liveTraffic() {
		return "—"
	}
	n := s.Traffic.Up
	if down {
		n = s.Traffic.Down
	}
	return bytesText(n) + "/s"
}

// Only the clock, traffic and connection count can change without a layout.
// Crossing the three-digit threshold changes the navigation spacing.
func (s status) sameLayout(t status) bool {
	sameWidth := s.Count == t.Count || s.Count < 1000 && t.Count < 1000 && (s.Count >= 100) == (t.Count >= 100)
	return sameWidth && s.sameTray(t) && s.Profile == t.Profile && s.Runtime == t.Runtime &&
		s.Probes.Count == t.Probes.Count && (s.Probes.Testing > 0) == (t.Probes.Testing > 0) && s.Streams == t.Streams &&
		slices.Equal(s.Supervisor.Health, t.Supervisor.Health)
}

type meterView interface {
	show(active, traffic, count bool)
	place(int, ui.Rect, ui.Color, ui.Color)
	post(status, int64, *history)
	close()
}

// The stream can publish a new reading without waking the Go window loop.
// The next main-thread operation takes the latest snapshot and history before
// switching views or applying a structural update. Never queue a list of ticks.
type sidebarMeter struct {
	sync.Mutex
	native          meterView
	active, traffic bool
	until           time.Time
	since           int64
	latest          status
	samples         history
	timer           *time.Timer
	visible         map[string]bool
	pending         pendingReadings
}

func (m *sidebarMeter) publish(ctx context.Context, s status, batch *proxyUpdate) bool {
	m.Lock()
	defer m.Unlock()
	if !m.active || ctx.Err() != nil || !m.latest.sameLayout(s) ||
		!m.until.IsZero() && !time.Now().Before(m.until) {
		return false
	}
	if batch != nil {
		if len(m.visible) == 0 || batch.Snapshot != m.pending.snapshot {
			return false
		}
		for _, r := range batch.Nodes {
			if m.visible[r.ID] {
				return false
			}
		}
		if !m.pending.add(batch) {
			return false
		}
	}
	if m.traffic && s.liveTraffic() && m.latest.at != s.at {
		m.samples.push(s.Traffic)
	}
	m.latest = s
	m.timer.Reset(1050 * time.Millisecond)
	m.native.post(s, m.since, &m.samples)
	return true
}

func (d *desktop) pauseMeter() {
	m := &d.meter
	m.Lock()
	defer m.Unlock()
	if m.active {
		d.status, d.history = m.latest, m.samples
		if d.catalog != nil && m.pending.matches(d.catalog) {
			m.pending.apply(d.catalog)
		}
		clear(m.visible)
		m.pending = pendingReadings{}
		m.active = false
		m.latest, m.samples = status{}, history{}
	}
}

func (d *desktop) canPublishReading() bool {
	return d.nativeSidebar && d.link == "live" && d.visible() && d.sheet == nil &&
		d.tab != connections && d.tab != logs && !d.busy() && d.onConnect == nil
}

func (d *desktop) prepareMeter() {
	m := &d.meter
	if m.native == nil {
		return
	}
	d.pauseMeter()
	d.nativeSidebar = d.visible() && d.status.online() && d.sheet == nil && d.pending.op != "stop"
	m.native.show(d.nativeSidebar, d.prefs.Traffic, d.status.Streams.Connections == "healthy")
	if !d.nativeSidebar {
		return
	}
	m.native.post(d.status, d.since, &d.history)
	if !d.canPublishReading() || d.elapsedTimer == nil || d.prefs.MenuBar && d.prefs.Speed {
		return
	}
	m.Lock()
	defer m.Unlock()
	m.latest, m.samples, m.since = d.status, d.history, d.since
	m.active, m.traffic, m.timer = true, d.prefs.Traffic, d.elapsedTimer
	m.until = time.Time{}
	if d.tab == proxies && d.pushNodes && d.catalog != nil && d.read == nil && d.loadError == "" && d.order != "Latency" {
		// Keep background delivery independent from the mutable grid. Only
		// changed visible rows and the selected banner need a window frame.
		first, last := d.list.Visible()
		if d.gridCols != 0 && last >= first {
			if m.visible == nil {
				m.visible = make(map[string]bool)
			}
			if n := d.picked(); n != nil {
				m.visible[n.ID] = true
			}
			end := min(len(d.indices), (last+1)*d.gridCols)
			for i := first * d.gridCols; i < end; i++ {
				m.visible[d.catalog.nodes[d.indices[i]].ID] = true
			}
			m.pending = pendingReadings{snapshot: d.catalog.snapshot, generation: d.catalog.probeGeneration}
		}
	}
	if d.tab == proxies && (!d.pushNodes || d.loadError != "") || d.tab == profiles || d.tab == rules && d.rules == nil {
		m.until = d.nextRead
		m.active = !m.until.IsZero()
	}
}

// Keep MyGo's text metrics for layout. On macOS the corresponding AppKit
// label owns the pixels and the accessible value.
func (d *desktop) reading(c *ui.Context, slot int, value string, weight int, color ui.Color) {
	e := line(c, value, 12, weight, color)
	if slot != countText {
		e.FontFeatures("tnum")
	}
	if d.nativeSidebar {
		e.TextColor(ui.Transparent).AccessHidden(true).Draw(func(_ *ui.Painter, r ui.Rect) {
			d.meter.native.place(slot, r, color, ui.Transparent)
		})
	}
}
