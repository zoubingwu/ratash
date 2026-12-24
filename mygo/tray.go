package main

import (
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
)

type trayKey struct {
	scope                                           scope
	label, profile, node                            string
	online, running, busy, ready, canRestart, issue bool
	up, down                                        string
}

func (d *desktop) syncTray() {
	if d.started == nil || d.quitting {
		return
	}
	if !d.prefs.MenuBar {
		if d.tray != nil {
			d.tray.Destroy()
			d.tray = nil
		}
		return
	}
	s := d.status
	online := s.online()
	icon := d.art.tray[0]
	if online {
		icon = d.art.tray[1]
	}
	created := d.tray == nil
	if created {
		tray, err := mygo.NewTray(mygo.TrayOptions{Icon: icon, IconIsTemplate: runtime.GOOS == "darwin"})
		if err != nil {
			return
		}
		d.tray = tray
		if runtime.GOOS == "darwin" {
			tray.OnClick(d.openTray)
			tray.OnRightClick(d.openTray)
		} else if runtime.GOOS == "windows" {
			tray.OnClick(func() { d.show(d.tab) })
		}
	}
	key := trayKey{
		scope: s.key(),
		label: d.label(), profile: s.Profile.Value.Name, node: s.Node.Value.Name,
		online: online, running: d.connected(), busy: d.busy(), issue: d.message != "",
		ready: d.upgrade.phase == "ready", canRestart: d.canRestart(),
	}
	if d.prefs.Speed && s.liveTraffic() {
		key.up, key.down = rate(s, false), rate(s, true)
	}
	prev := d.menuKey
	if !created && prev == key {
		return
	}
	d.menuKey = key
	if created || prev.label != key.label {
		d.tray.SetToolTip("Ratash · " + key.label)
	}
	if runtime.GOOS == "darwin" {
		if created || prev.up != key.up || prev.down != key.down || prev.online != online {
			if key.up != "" {
				icon = speedIcon(icon, key.up, key.down)
			}
			_ = d.tray.SetIcon(icon, true)
		}
		return
	}
	if prev.up != key.up || prev.down != key.down {
		title := ""
		if key.up != "" {
			title = "↓ " + key.down + "  ↑ " + key.up
		}
		d.tray.SetTitle(title)
	}
	if !created && prev.online != online {
		_ = d.tray.SetIcon(icon, false)
	}
	prev.up, prev.down = key.up, key.down
	if created || prev != key {
		d.tray.SetMenu(mygo.NewMenu(d.trayItems(nil)))
	}
}

type traySnapshot struct {
	Generation uint64 `json:"runtime_generation"`
	Mode       string
	Profiles   []identity
	Groups     []trayGroup
	More       bool
}

type trayGroup struct {
	group
	Active, More bool
	Nodes        []node
}

// Request a single bounded projection only while opening the status menu.
func (d *desktop) openTray() {
	if d.trayOpening || d.tray == nil || d.quitting {
		return
	}
	t, key := d.tray, d.status.key()
	show := func(data *traySnapshot) {
		if d.tray != t || d.quitting {
			return
		}
		if d.status.key() != key || !d.status.online() {
			data = nil
		}
		t.SetMenu(mygo.NewMenu(d.trayItems(data)))
		popupTray(t.PopUpMenu)
		t.SetMenu(nil)
	}
	if !d.status.online() {
		show(nil)
		return
	}
	d.trayOpening = true
	go func() {
		var buf []byte
		out, err := call[output[traySnapshot]](d.ctx, d.client, "tray_snapshot", fields{}, time.Second, &buf)
		d.update(func() {
			defer func() { d.trayOpening = false }()
			if err != nil || out.Output != "tray_snapshot" || out.Data == nil || out.Data.Generation != key.generation {
				show(nil)
				return
			}
			show(out.Data)
		})
	}()
}

func (d *desktop) trayItems(data *traySnapshot) []*menuItem {
	s := d.status
	sep := mygo.Separator
	toggle := item("Ratash", "", func() {
		if d.status.key() == s.key() && d.status.online() == s.online() {
			d.toggle()
		}
	})
	if runtime.GOOS == "darwin" {
		// The native connection row reads this even on macOS 14.0–14.3,
		// where NSMenuItem has no subtitle.
		toggle.ToolTip = d.label()
	} else {
		toggle.Subtitle = d.label()
	}
	toggle.Type = mygo.MenuItemCheckbox
	toggle.Checked = s.online() || d.reconnecting()
	toggle.Disabled = !d.canToggle()
	list := []*menuItem{toggle, sep()}
	if d.connected() && !s.online() && !d.reconnecting() {
		stop := item("Stop Ratash", "", func() { d.run(action{op: "stop"}, nil) })
		stop.Disabled = d.busy()
		list = append(list, stop, sep())
	}
	if d.upgrade.phase == "ready" {
		restart := item("Restart to Update", "", d.restartUpdate)
		restart.Disabled = !d.canRestart()
		list = append(list, restart, sep())
	}
	if d.message != "" {
		list = append(list, item("View error…", "", func() { d.show(d.tab) }), sep())
	}
	if s.configured() {
		list = append(list, d.profileMenu(data))
	}
	if data != nil {
		key := s.key()
		mode := &menuItem{Label: "Routing Mode", Disabled: d.busy()}
		for _, name := range []string{"Rule", "Global", "Direct"} {
			value := strings.ToLower(name)
			m := item(name, "", func() {
				if d.status.key() == key && d.status.online() {
					d.run(action{op: "routing_mode", generation: key.generation, mode: value}, nil)
				}
			})
			m.Type, m.Checked = mygo.MenuItemCheckbox, value == data.Mode
			if m.Checked {
				mode.Label = trayLabel("Routing Mode", name)
			}
			mode.Submenu = append(mode.Submenu, m)
		}
		list = append(list, mode)
		if data.Mode != "direct" {
			list = append(list, d.proxyMenu(data))
		}
	} else if s.online() {
		proxy := trayLink("Proxy", displayName(s.Node.Value.Name), func() { d.show(proxies) })
		proxy.Label += "…"
		list = append(list, proxy)
	}
	if s.configured() {
		list = append(list, sep())
	}
	open := item("Open Ratash", "", func() { d.show(d.tab) })
	prefs := item("Settings…", "", func() { d.show(settings) })
	return append(list, open, prefs, sep(), &menuItem{Label: "Quit Ratash", Role: mygo.RoleQuit})
}

func trayLabel(label, value string) string {
	if value == "" {
		return label
	}
	return label + ": " + value
}

func trayLink(label, value string, open func()) *menuItem {
	if runtime.GOOS == "darwin" {
		return item(trayLabel(label, value), "", open)
	}
	m := item(label, "", open)
	m.Badge = value
	return m
}

func (d *desktop) profileMenu(data *traySnapshot) *menuItem {
	key := d.status.key()
	name := d.status.Profile.Value.Name
	manage := func() { d.show(profiles) }
	if data == nil || len(data.Profiles) == 0 {
		return trayLink("Profile", name, manage)
	}
	menu := &menuItem{Label: trayLabel("Profile", name)}
	for _, p := range data.Profiles {
		choice := item(p.Name, "", func() {
			if p.ID != key.profile && d.status.key() == key && d.status.online() && !d.busy() {
				d.run(action{op: "profile_use", profile: p.ID}, nil)
			}
		})
		choice.Type, choice.Checked = mygo.MenuItemCheckbox, p.ID == key.profile
		choice.Disabled = d.busy()
		menu.Submenu = append(menu.Submenu, choice)
	}
	menu.Submenu = append(menu.Submenu, mygo.Separator(), item("Manage Profiles…", "", manage))
	return menu
}

func (d *desktop) proxyMenu(data *traySnapshot) *menuItem {
	s := d.status
	proxy := &menuItem{Label: "Proxy", Disabled: d.busy()}
	header := func(text string) *menuItem { return &menuItem{Label: text, Disabled: true} }
	groups := map[string]*trayGroup{}
	for i := range data.Groups {
		g := &data.Groups[i]
		groups[g.Name] = g
	}
	seen := map[string]bool{}
	var active, others []*menuItem
	for i := range data.Groups {
		g := &data.Groups[i]
		if data.Mode == "global" {
			if g.Name == "GLOBAL" {
				proxy.Label = trayLabel("Proxy", trayName(g.Current))
				proxy.Submenu = d.trayGroup(g).Submenu
				break
			}
			continue
		}
		if g.Active {
			active = append(active, d.trayGroup(g))
			seen[g.Name] = true
			if g.Name == s.Group.Value {
				proxy.Label = trayLabel("Proxy", trayName(g.Current))
			}
		}
	}
	if len(active) > 0 {
		proxy.Submenu = append([]*menuItem{header(s.Profile.Value.Name + " · Active")}, active...)
		for i := range data.Groups {
			g := &data.Groups[i]
			if !g.Active {
				continue
			}
			for next := groups[g.Current]; next != nil && !seen[next.Name]; next = groups[g.Current] {
				seen[next.Name] = true
				proxy.Submenu = append(proxy.Submenu, mygo.Separator(), header("Selected by "+displayName(g.Name)), d.trayGroup(next))
				g = next
			}
		}
	}
	last := ""
	if data.Mode == "rule" {
		for i := range data.Groups {
			g := &data.Groups[i]
			if seen[g.Name] {
				continue
			}
			source := g.Source
			if source == "" {
				source = "Global"
			}
			if last != source {
				others = append(others, header(source))
				last = source
			}
			others = append(others, d.trayGroup(g))
		}
	}
	if len(others) > 0 {
		if len(proxy.Submenu) > 0 {
			proxy.Submenu = append(proxy.Submenu, mygo.Separator())
		}
		proxy.Submenu = append(proxy.Submenu, &menuItem{Label: "Other groups", Submenu: others})
	}
	if data.More || len(proxy.Submenu) == 0 {
		proxy.Submenu = append(proxy.Submenu, item("All groups…", "", func() { d.show(proxies) }))
	}
	return proxy
}

// Keep provider annotations available without widening every menu column.
func trayName(name string) string {
	name = displayName(name)
	short, _, _ := strings.Cut(name, "|")
	if short = strings.TrimSpace(short); short != "" {
		return short
	}
	return name
}

func (d *desktop) trayGroup(g *trayGroup) *menuItem {
	key := d.status.key()
	m := &menuItem{Label: displayName(g.Name), Badge: trayName(g.Current)}
	counts := make(map[string]int, len(g.Nodes))
	for _, n := range g.Nodes {
		counts[trayName(n.Name)]++
	}
	for _, n := range g.Nodes {
		label := trayName(n.Name)
		if counts[label] > 1 {
			label = displayName(n.Name)
		}
		choice := item(label, "", func() {
			if d.status.key() == key && d.status.online() {
				d.selectNode(g.group, n, key.generation)
			}
		})
		if label != displayName(n.Name) {
			choice.ToolTip = displayName(n.Name)
		}
		choice.Type = mygo.MenuItemCheckbox
		choice.Checked = g.Current == n.Name && (g.Selected == nil || g.Selected.ID == n.ID)
		choice.Disabled = !g.Selectable || n.ID == ""
		if n.Delay != nil {
			choice.Badge = strconv.Itoa(*n.Delay) + " ms"
		}
		m.Submenu = append(m.Submenu, choice)
	}
	if g.More {
		m.Submenu = append(m.Submenu, item("Open in Ratash…", "", func() { d.show(proxies); d.showGroup(g.ID) }))
	}
	m.Disabled = len(m.Submenu) == 0
	return m
}
