package main

import (
	"context"
	"log"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

type tab int

const (
	proxies tab = iota
	profiles
	configuration
	rules
	connections
	logs
	settings
)

var pages = [...]string{"Proxies", "Profiles", "Configuration", "Rules", "Connections", "Logs", "Settings"}

type choice struct {
	scope
	group group
	node  node
}

type viewState struct {
	list                     ui.ListState
	query, loadError         string
	find                     bool
	read                     context.CancelFunc
	pendingNodes             pendingReadings
	awaitingNodes, pushNodes bool
	nextRead                 time.Time
	order, groupID           string
	configuration            *configurationView
	ruleMode                 string
	indices                  []int
	cursor, gridCols         int
	profiles                 []profile
	rules                    []rule
	matches                  []int
	flows                    []connection
	entries                  []logLine
	paused                   bool
	level                    int
	gap                      string
	cursorLog                *uint64
	dropped                  uint64
	copied                   string
	copyUntil                time.Time
}

type desktop struct {
	trim, elapsedTimer          *time.Timer
	trayOnly                    atomic.Bool
	ctx                         context.Context
	started                     chan struct{}
	initial                     chan update
	client                      *client
	win                         *mygo.Window
	tray                        *mygo.Tray
	menuKey                     trayKey
	hidden, minimized, quitting bool
	prefs                       preferences
	saves                       chan preferences
	trayOpening                 bool
	art                         artwork
	palette                     *palette
	tab                         tab
	viewState
	sheet                 *sheet
	status                status
	link                  string
	saved, desired        bool
	connectError, message string
	watchCancel           context.CancelFunc
	meter                 sidebarMeter
	nativeSidebar         bool
	history               history
	since                 int64
	pending               action
	catalog               *catalog
	draft, onConnect      *choice
	pollUntil             time.Time
	login, savingLogin    bool
	loginError, geo       string
	checkingGeo           bool
	skillInstalled        bool
	checkingSkill         bool
	skillError            string
	upgrade               updater
}

func newView() viewState { return viewState{cursor: -1, order: "Default"} }

func (d *desktop) visible() bool { return !d.hidden && !d.minimized }

func (d *desktop) connected() bool { return d.status.at != 0 }

func (d *desktop) disconnected() bool { return d.link == "offline" || d.link == "stopped" }

func (d *desktop) browsing() bool { return d.link == "stopped" && d.catalog != nil }

func (d *desktop) needsSetup() bool {
	if d.connected() {
		return !d.status.configured()
	}
	return d.disconnected() && !d.saved
}

func (d *desktop) busy() bool {
	return d.pending.op != "" || d.status.Apply == "applying" || d.status.Apply == "recovering" || d.upgrade.phase == "installing"
}

func (d *desktop) canToggle() bool {
	if d.busy() || d.link == "connecting" {
		return false
	}
	if d.connected() {
		return d.status.configured()
	}
	return d.saved
}

func (d *desktop) reconnecting() bool {
	return d.desired && d.saved && !d.status.online() && d.pending.op == "" && d.status.Core.Lifecycle != "reloading"
}

func (d *desktop) label() string {
	switch {
	case d.pending.op == "stop":
		return "Disconnecting…"
	case d.pending.op == "start" || d.pending.op == "restart" || d.link == "connecting":
		return "Connecting…"
	case d.reconnecting():
		return "Reconnecting…"
	case d.status.online():
		return "Connected"
	case d.status.Apply == "applying" || d.status.Apply == "recovering" || d.status.Core.Lifecycle == "starting":
		return "Connecting…"
	}
	return "Disconnected"
}

func (d *desktop) toggle() {
	if !d.canToggle() {
		return
	}
	op := "start"
	if d.status.online() || d.reconnecting() {
		op = "stop"
	} else if d.connected() {
		op = "restart"
	}
	d.run(action{op: op}, nil)
}

func (d *desktop) navigate(next tab) {
	if next == d.tab || d.sheet != nil {
		return
	}
	resubscribe := next == connections || d.tab == connections || next == proxies || d.tab == proxies
	d.pauseMeter()
	d.cancelRead()
	d.tab, d.message, d.viewState = next, "", newView()
	d.trimLater()
	if resubscribe {
		d.watch()
	}
	if d.tab == proxies && d.catalog != nil {
		d.groupID = d.catalog.group.ID
		d.sortNodes(false)
	}
	if next == settings {
		d.checkSettings()
	}
	d.load()
}

func (d *desktop) cancelRead() {
	d.pendingNodes = pendingReadings{}
	if d.read != nil {
		d.read()
		d.read = nil
	}
}

func (d *desktop) clearWindow() {
	d.pauseMeter()
	d.cancelRead()
	d.viewState = newView()
	d.catalog, d.draft, d.onConnect, d.sheet = nil, nil, nil, nil
	d.history = history{}
	d.art.clear()
}

func (d *desktop) minimize() {
	d.pauseMeter()
	d.minimized = true
	d.trayOnly.Store(!d.prefs.MenuBar || !d.prefs.Speed)
	d.cancelRead()
	d.history = history{}
	if d.tab == connections {
		d.flows, d.matches = nil, nil
		d.trimLater()
	}
	if d.tab == connections || d.tab == proxies {
		d.watch()
	}
}

func (d *desktop) watch() {
	if d.client == nil {
		return
	}
	d.pauseMeter()
	if d.watchCancel != nil {
		d.watchCancel()
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.watchCancel = cancel
	op := summaryFeed
	d.awaitingNodes = d.visible() && d.tab == proxies
	if d.awaitingNodes {
		d.cancelRead()
		op = proxyFeed
	} else if d.visible() && d.tab == connections {
		op = fullFeed
	}
	// Start the first catalog concurrently with native application startup.
	// Later reads run only for a visible window. Synchronous delivery bounds
	// the stream to one pending status even while a native menu is open.
	var last status
	dark := d.prefs.Appearance == "dark"
	go d.client.watch(ctx, op, func(u update) bool {
		if u.initial || u.err != nil || u.status.configured() && !last.configured() {
			u.desired = d.client.wantsConnection()
			if u.desired && (u.stopped || u.err == errContact) {
				d.client.resume(d.ctx)
			}
		}
		// Telemetry alone cannot change a speedless tray. Reopening takes
		// a new snapshot so the first visible reading is current.
		if d.trayOnly.Load() && u.err == nil && last.at != 0 && last.sameTray(u.status) {
			return true
		}
		last = u.status
		if u.err == nil && !u.initial && op != fullFeed && d.meter.publish(ctx, u.status, u.changes) {
			return false
		}
		select {
		case <-d.started:
		default:
			if u.status.configured() {
				read, stop := context.WithCancel(ctx)
				result := make(chan catalogResult, 1)
				u.early = &earlyRead{stop, result}
				go func() {
					cat, err := d.client.nodes(read, u.status.key(), "")
					r := catalogResult{catalog: cat, err: err}
					// Reuse startup time for the first visible artwork. Once
					// the app is ready, never hold a late catalog for images.
					if cat != nil && read.Err() == nil {
						select {
						case <-d.started:
						default:
							r.images = decodeScene(sceneName(cat.selected, dark), nil)
						}
					}
					result <- r
				}()
			}
			select {
			case <-ctx.Done():
				return false
			case d.initial <- u:
				return false
			case <-d.started:
			}
		}
		mygo.RunOnMain(func() {
			if d.quitting || ctx.Err() != nil {
				return
			}
			onlyReading := u.err == nil && d.canPublishReading() && d.status.sameLayout(u.status)
			d.receive(u)
			d.syncTray()
			if onlyReading {
				d.prepareMeter()
			} else {
				d.redraw()
			}
		})
		return false
	})
}

type catalogResult struct {
	catalog *catalog
	images  sceneImages
	err     error
}

type earlyRead struct {
	cancel context.CancelFunc
	result <-chan catalogResult
}

func (d *desktop) receive(u update) {
	if u.initial || u.err != nil || u.status.configured() && !d.status.configured() {
		d.desired = u.desired
	}
	d.pauseMeter()
	if u.err != nil {
		if d.tab == proxies && (d.pushNodes || d.awaitingNodes) {
			d.cancelRead()
			d.awaitingNodes = true
		}
		if d.onConnect != nil {
			d.onConnect = nil
			d.message = "Could not confirm the connection. Check the selected node before continuing."
		}
		if !u.stopped && d.connected() {
			if d.link == "live" {
				log.Print("Supervisor status interrupted: ", u.err)
			}
			d.link = "stale"
		} else if d.link != "stopped" && d.pending.op != "stop" && d.pending.op != "restart" {
			d.status = status{}
			d.link = "offline"
			d.connectError = ""
			if !u.stopped {
				d.connectError = u.err.Error()
			}
			d.clearData()
			d.history = history{}
		}
		return
	}
	prev, s := d.status, u.status
	if u.early != nil && (d.tab != proxies || !d.visible() || d.groupID != "") {
		u.early.cancel()
		u.early = nil
	}
	if s.online() && (!prev.online() || prev.Supervisor.Session != s.Supervisor.Session) {
		d.since = s.at
	}
	if prev.Supervisor.Session != s.Supervisor.Session {
		d.history = history{}
	}
	if d.visible() && d.prefs.Traffic && s.liveTraffic() && prev.at != s.at {
		d.history.push(s.Traffic)
	}
	d.status, d.link, d.saved, d.connectError = s, "live", s.Profile.Value.ID != "", ""
	d.draft = nil
	if prev.key() != s.key() {
		d.clearData()
		if d.tab == logs && prev.Supervisor.Session != s.Supervisor.Session && (prev.at != 0 || d.cursorLog != nil) {
			d.entries, d.cursorLog, d.dropped = nil, nil, 0
			d.gap = "The Supervisor restarted. Some log entries may be missing."
		}
		if prev.Profile.Value.ID != s.Profile.Value.ID {
			d.groupID = ""
		}
	}
	if draft := d.onConnect; draft != nil {
		d.onConnect = nil
		if s.online() && draft.profile == s.Profile.Value.ID && draft.generation == s.Generation.Value && draft.node.ID != "" && !d.busy() {
			d.selectNode(draft.group, draft.node, draft.generation)
		} else {
			d.message = "The connection changed. Select the node again."
		}
	}
	if !d.visible() {
		return
	}
	// A live 1 Hz status drives the clock. Arm a separate repaint only if
	// that sample does not arrive on time.
	if s.online() && d.started != nil {
		if d.elapsedTimer == nil {
			d.elapsedTimer = time.AfterFunc(1050*time.Millisecond, func() { mygo.RunOnMain(d.redraw) })
		} else {
			d.elapsedTimer.Reset(1050 * time.Millisecond)
		}
	}
	// After two idle seconds Metal drops textures. Retain the two source
	// images on macOS so the next interaction needs no main-thread decode.
	if d.meter.native == nil {
		d.art.releasePixels()
	}
	switch d.tab {
	case connections:
		// Coalesce cleanup after large bursts, never on ordinary updates.
		if len(d.flows) >= 4096 && len(d.flows) > 4*len(u.rows) {
			d.trimLater()
		}
		d.flows = u.rows
		if cap(d.matches) > max(256, 4*len(d.flows)) {
			d.matches = nil
		}
		d.filter(false)
	case logs:
		d.load()
	case proxies:
		if u.initial {
			d.cancelRead()
			d.awaitingNodes, d.pushNodes = false, u.push
			d.loadFrom(u.early)
		} else if u.early != nil {
			d.loadFrom(u.early)
		} else if prev.key() != s.key() || prev.Node.Value.ID != s.Node.Value.ID {
			d.reload()
		} else if d.pushNodes && u.changes != nil {
			d.updateNodes(u.changes)
		} else if !d.busy() && !d.nextRead.IsZero() && time.Now().After(d.nextRead) {
			d.load()
		}
	case configuration:
		if d.configuration == nil && time.Now().After(d.nextRead) {
			d.load()
		}
	case profiles, rules:
		if (d.tab == profiles || d.rules == nil) && time.Now().After(d.nextRead) {
			d.load()
		}
	}
}

func (d *desktop) clearData() {
	d.cancelRead()
	d.catalog, d.draft, d.indices = nil, nil, nil
	d.configuration = nil
	d.ruleMode = ""
	d.profiles, d.rules, d.flows, d.matches = nil, nil, nil, nil
	d.cursor = -1
	d.nextRead = time.Time{}
	d.loadError = ""
}

func (d *desktop) reload() {
	d.cancelRead()
	if !d.connected() || d.tab == connections {
		d.watch()
		return
	}
	d.load()
}

func (d *desktop) setCatalog(cat *catalog) {
	d.loadError = ""
	d.catalog, d.groupID = cat, cat.group.ID
	d.sortNodes(false)
	d.loadScene()
	d.scheduleNodes(cat)
}

func (d *desktop) usePreview(images sceneImages) {
	if images.name == "" {
		return
	}
	d.art.flags = images.flags
	// System appearance becomes authoritative only when the app is ready.
	if strings.HasSuffix(images.name, "-dark") == mygo.Theme.IsDark() {
		d.art.sceneImages = images
	}
}

func (d *desktop) scheduleNodes(cat *catalog) {
	if d.pushNodes {
		// No timer and no page digests while the stream owns updates.
		d.nextRead = time.Time{}
		cat.pages = nil
		return
	}
	d.nextRead = time.Now().Add(10 * time.Second)
	if d.status.Probes.Testing > 0 || time.Now().Before(d.pollUntil) || slices.ContainsFunc(cat.nodes[:min(96, len(cat.nodes))], node.testing) {
		d.nextRead = time.Now().Add(1600 * time.Millisecond)
	}
}

func (d *desktop) load() { d.loadFrom(nil) }

func (d *desktop) loadFrom(early *earlyRead) {
	if d.client == nil || !d.visible() || !d.status.configured() || d.read != nil || d.awaitingNodes ||
		d.tab == settings || d.tab == connections || d.tab == logs && d.paused {
		return
	}
	if d.pushNodes {
		d.pauseMeter()
	}
	ctx, cancel := context.WithCancel(d.ctx)
	d.read = cancel
	if early != nil {
		d.read = func() { early.cancel(); cancel() }
		select {
		case r := <-early.result:
			d.cancelRead()
			if r.err == nil {
				d.usePreview(r.images)
				d.setCatalog(r.catalog)
			} else {
				d.loadError = r.err.Error()
				d.nextRead = time.Now().Add(15 * time.Second)
			}
			return
		default:
		}
	}
	key, id, t, cursor := d.status.key(), d.groupID, d.tab, d.cursorLog
	previous := d.catalog
	if d.pushNodes {
		previous = nil
	}
	go func() {
		var cat *catalog
		var images sceneImages
		var cfg *configurationView
		var data *page
		var batch *tail
		var err error
		switch t {
		case proxies:
			if early == nil {
				cat, err = d.client.refreshNodes(ctx, key, id, previous)
			} else {
				select {
				case <-ctx.Done():
					return
				case r := <-early.result:
					cat, images, err = r.catalog, r.images, r.err
				}
			}
		case configuration:
			cfg, err = d.client.configuration(ctx, key.generation)
		case rules:
			data, err = d.client.list(ctx, "rule")
		case profiles:
			data, err = d.client.list(ctx, "profile")
		case logs:
			batch, err = d.client.logs(ctx, cursor)
		}
		mygo.RunOnMain(func() {
			if d.quitting || ctx.Err() != nil {
				return
			}
			pending := d.pendingNodes
			d.cancelRead()
			if key != d.status.key() || t != d.tab {
				return
			}
			if cat != nil && !pending.matches(cat) {
				d.load()
				return
			}
			if err == nil && cat != nil && cat == d.catalog && d.loadError == "" {
				d.scheduleNodes(cat)
				d.prepareMeter()
				return
			}
			defer d.redraw()
			d.nextRead = time.Now().Add(15 * time.Second)
			if err != nil {
				d.loadError = err.Error()
				if t == logs {
					d.gap = "The log stream was interrupted. Some entries may be missing."
				}
				return
			}
			d.loadError = ""
			switch t {
			case proxies:
				pending.apply(cat)
				d.usePreview(images)
				d.setCatalog(cat)
			case configuration:
				d.configuration = cfg
			case profiles:
				d.profiles = data.Profiles
			case rules:
				d.rules = data.Rules
				d.ruleMode = data.Mode
				if d.rules == nil {
					d.rules = []rule{}
				}

				d.filter(true)
			case logs:
				d.appendLogs(batch)
			}
		})
	}()
}

func (d *desktop) appendLogs(b *tail) {
	if d.paused {
		return
	}
	if b.Gap || d.cursorLog != nil && b.Dropped > d.dropped {
		d.gap = "Earlier entries were dropped. Showing the latest available logs."
	}
	d.dropped = b.Dropped
	if b.Horizon != nil {
		d.cursorLog = b.Horizon
	} else if b.Latest != nil {
		d.cursorLog = b.Latest
	}
	if len(b.Records) == 0 && d.entries != nil {
		return
	}
	slices.Reverse(b.Records)
	next := make([]logLine, 0, min(500, len(b.Records)+len(d.entries)))
	size := 0
	for _, rows := range [][]logLine{b.Records, d.entries} {
		for _, l := range rows {
			size += textLength(l.Message)
			if len(next) == 500 || size > 512<<10 {
				break
			}
			next = append(next, l)
		}
	}
	d.entries = next
	d.filter(false)
}

func (d *desktop) filter(reset bool) {
	needle := strings.ToLower(strings.TrimSpace(d.query))
	match := func(s string) bool { return needle == "" || strings.Contains(strings.ToLower(s), needle) }
	d.matches = d.matches[:0]
	switch d.tab {
	case rules:
		for i := range d.rules {
			if strings.Contains(d.rules[i].search, needle) {
				d.matches = append(d.matches, i)
			}
		}
	case connections:
		for i, c := range d.flows {
			if match(c.destination) || match(c.sniffedHost) || match(c.address) || match(c.tailscaleName) ||
				match(c.process) || match(c.network) || match(c.rule) || match(c.chain) {
				d.matches = append(d.matches, i)
			}
		}
	case logs:
		for i, l := range d.entries {
			if (d.level == 0 || strings.EqualFold(levels[d.level], l.Level)) && (match(l.Message) || match(l.Source)) {
				d.matches = append(d.matches, i)
			}
		}
	}
	if reset {
		d.list.ScrollTo(0, ui.Start)
	}
}

func (d *desktop) sortNodes(reset bool) {
	if d.catalog == nil {
		return
	}
	d.pauseMeter()
	d.indices = d.catalog.order(d.indices, d.order)
	if reset {
		d.cursor = -1
		d.list.ScrollTo(0, ui.Start)
	}
}
