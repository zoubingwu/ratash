package main

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

var version = "dev"

func main() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	root := stateDir()
	if root == "" {
		log.Fatal("Could not locate Ratash state.")
	}
	if launchDesktop(root) {
		return
	}
	prefPath := filepath.Join(root, "desktop.mygo.json")
	prefs, err := loadPrefs(prefPath)
	_, manifestErr := os.Stat(filepath.Join(root, "state", "manifest.json"))
	d := &desktop{
		ctx: ctx, client: &client{root: root}, prefs: prefs, link: "connecting",
		started: make(chan struct{}), initial: make(chan update), saved: !errors.Is(manifestErr, os.ErrNotExist),
		viewState: newView(), saves: make(chan preferences, 1),
	}
	d.watch()
	d.art = loadArt()
	if err != nil {
		d.message = "Could not read Ratash preferences."
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for p := range d.saves {
			if savePrefs(prefPath, p) != nil {
				d.update(func() { d.message = "Could not save Ratash preferences." })
			}
		}
	}()
	mygo.App.SetName("Ratash")
	mygo.App.SetVersion(version)
	mygo.Theme.SetSource(mygo.ThemeSource(prefs.Appearance))
	mygo.App.OnBeforeQuit(func(*mygo.QuitEvent) { d.quitting = true })
	mygo.App.OnQuit(func() {
		if u := d.upgrade.desktop; u != nil {
			u.install()
		}
	})
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		cancel()
		if d.upgrade.phase == "ready" {
			d.upgrade.pkg.discard()
		}
		if d.tray != nil {
			d.tray.Destroy()
		}
	})
	mygo.App.WhenReady(d.ready)
	err = mygo.App.Run()
	close(d.saves)
	<-done
	if err != nil {
		log.Print(err)
	}
}

// All foreground state, including the current window, belongs to the main thread.
func (d *desktop) update(fn func()) {
	mygo.RunOnMain(func() {
		if d.quitting {
			return
		}
		fn()
		d.redraw()
	})
}

func (d *desktop) redraw() {
	if d.visible() && d.win != nil {
		d.win.Invalidate()
	}
}

func (d *desktop) openWindow() {
	opts := mygo.WindowOptions{
		Title: "Ratash", Width: 980, Height: 748, MinWidth: 796, MinHeight: 550,
		UseContentSize: true, StateKey: "main", Content: ui.View(d.view),
	}
	if runtime.GOOS == "darwin" {
		opts.TitleBarStyle = mygo.TitleBarHidden
		opts.Vibrancy = mygo.VibrancySidebar
		opts.TrafficLightPosition = &mygo.Point{X: 19, Y: 16}
		opts.TitleBarHeight = 48
	}
	d.win = mygo.NewWindow(opts)
	d.meter.native = newMeter(d.win.NativeHandle())
	// A preloaded window has a single presentation and no superseded
	// artwork. Keep cleanup for later navigation, reopening and closing.
	if d.art.scene == nil {
		d.trimLater()
	}
	d.win.OnClosed(func() {
		d.pauseMeter()
		d.nativeSidebar = false
		if d.elapsedTimer != nil {
			d.elapsedTimer.Stop()
		}
		if d.meter.native != nil {
			d.meter.native.close()
			d.meter.native = nil
		}
		d.win = nil
		if d.quitting {
			return
		}
		d.hidden, d.minimized = true, false
		d.trayOnly.Store(!d.prefs.MenuBar || !d.prefs.Speed)
		d.clearWindow()
		if d.tab == connections || d.tab == proxies {
			d.watch()
		}
		// Drop the virtual lists and renderer allocations before tray idle.
		d.trimLater()
	})
	d.win.OnMinimize(func() {
		d.pauseMeter()
		d.minimized = true
		d.trayOnly.Store(!d.prefs.MenuBar || !d.prefs.Speed)
		d.cancelRead()
		d.history = history{}
		if d.tab == connections || d.tab == proxies {
			d.watch()
		}
	})
	d.win.OnRestore(func() {
		d.minimized = false
		d.trayOnly.Store(false)
		d.watch()
		d.load()
		d.loadScene()
	})
}

// Coalesce rapid navigation. Profiling shows the JSON and image decode
// buffers would otherwise stay resident until an unrelated collection.
func (d *desktop) trimLater() {
	if d.started == nil {
		return
	}
	wait := 2500 * time.Millisecond
	if d.hidden {
		wait = 1200 * time.Millisecond
	}
	if d.trim == nil {
		d.trim = time.AfterFunc(wait, debug.FreeOSMemory)
	} else {
		d.trim.Reset(wait)
	}
}

func (d *desktop) ready() {
	if runtime.GOOS != "linux" {
		mygo.App.OnWindowAllClosed(func() {})
	}
	// Never delay window creation for a slow or disconnected Supervisor.
	select {
	case u := <-d.initial:
		d.receive(u)
	default:
	}
	close(d.started)
	mygo.Theme.OnUpdated(d.loadScene)
	d.openWindow()
	if runtime.GOOS == "windows" && !elevated() {
		d.checkSkill(skillSync)
	}
	d.loadScene()
	mygo.App.OnActivate(func(visible bool) {
		if !visible {
			d.show(d.tab)
		}
	})
	d.menu()
	d.syncTray()
	if version != "dev" && canUpdate() {
		go func() {
			timer := time.NewTimer(5 * time.Second)
			defer timer.Stop()
			for {
				select {
				case <-d.ctx.Done():
					return
				case <-timer.C:
					d.update(func() { d.checkUpdate(false) })
					timer.Reset(6 * time.Hour)
				}
			}
		}()
	}
}

func (d *desktop) hide() {
	if d.win != nil {
		d.win.Close()
	}
}

func (d *desktop) show(t tab) {
	reopen := d.hidden
	d.hidden = false
	if reopen {
		d.trayOnly.Store(false)
	}
	if t != d.tab {
		if reopen && t != connections && d.tab != connections && t != proxies && d.tab != proxies {
			d.watch()
		}
		d.navigate(t)
	} else if reopen {
		d.watch()
		d.load()
	}
	// Fetch the fresh snapshot and catalog while the native window opens.
	if reopen {
		d.openWindow()
		d.loadScene()
		if d.tab == settings {
			d.checkSettings()
		}
	}
	if d.win.IsMinimized() {
		d.win.Restore()
	}
	d.win.Show()
	d.win.Focus()
	d.win.Invalidate()
}

type menuItem = mygo.MenuItem

func item(label, key string, fn func()) *menuItem {
	return &menuItem{Label: label, Accelerator: key, Click: func(*menuItem, *mygo.Window) { fn() }}
}

func (d *desktop) menu() {
	sep := mygo.Separator
	app := &menuItem{Label: "Ratash", Submenu: []*menuItem{
		{Role: mygo.RoleAbout}, sep(), item("Settings…", "CmdOrCtrl+,", func() { d.show(settings) }), sep(),
		{Role: mygo.RoleHide}, {Role: mygo.RoleHideOthers}, {Role: mygo.RoleUnhide}, sep(), {Role: mygo.RoleQuit},
	}}
	if runtime.GOOS == "darwin" {
		app.Role = mygo.RoleAppMenu
	}
	edit := &menuItem{Label: "Edit", Submenu: []*menuItem{
		{Role: mygo.RoleUndo}, {Role: mygo.RoleRedo}, sep(), {Role: mygo.RoleCut}, {Role: mygo.RoleCopy}, {Role: mygo.RolePaste}, {Role: mygo.RoleSelectAll}, sep(),
		item("Find", "CmdOrCtrl+F", func() {
			if d.win != nil && d.sheet == nil && d.tab >= rules && d.tab <= logs {
				d.find = true
				d.win.Invalidate()
			}
		}),
	}}
	view := &menuItem{Label: "View"}
	for t := range settings {
		view.Submenu = append(view.Submenu, item(pages[t], "CmdOrCtrl+"+strconv.Itoa(int(t)+1), func() { d.show(t) }))
	}
	view.Submenu = append(view.Submenu, sep(), item("Reload", "CmdOrCtrl+R", func() {
		if d.link != "live" {
			d.watch()
		} else {
			d.reload()
		}
	}))
	window := &menuItem{Label: "Window", Submenu: []*menuItem{{Role: mygo.RoleMinimize}, {Role: mygo.RoleZoom}, {Role: mygo.RoleToggleFullScreen}, sep(), item("Close Window", "CmdOrCtrl+W", d.hide)}}
	mygo.App.SetMenu(mygo.NewMenu([]*menuItem{app, edit, view, window}))
}

type trayKey struct {
	label, group, node, id, profile                 string
	generation, prefs                               uint64
	online, busy, running, issue, ready, canRestart bool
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
	key := trayKey{
		label: d.label(), group: s.Group.Value, node: s.Node.Value.Name, id: s.Node.Value.ID,
		profile: s.Profile.Value.ID, generation: s.Generation.Value, prefs: d.prefsVersion,
		online: online, busy: d.busy(), running: d.connected(), issue: d.message != "",
		ready: d.upgrade.phase == "ready", canRestart: d.canRestart(),
	}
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
		if runtime.GOOS == "windows" {
			tray.OnClick(func() { d.show(d.tab) })
		}
	}
	if d.prefs.Speed && s.liveTraffic() {
		d.tray.SetTitle("↓ " + bytesText(s.Traffic.Down) + "/s  ↑ " + bytesText(s.Traffic.Up) + "/s")
	} else if created || d.menuKey.prefs != key.prefs || d.menuKey.online != online || d.prefs.Speed {
		d.tray.SetTitle("")
	}
	if !created && key == d.menuKey {
		return
	}
	if !created && key.online != d.menuKey.online {
		_ = d.tray.SetIcon(icon, runtime.GOOS == "darwin")
	}
	d.menuKey = key
	d.tray.SetToolTip("Ratash · " + key.label)
	list := []*menuItem{{Label: key.label, Disabled: true}}
	if online && key.group != "" {
		label := displayName(key.group)
		if key.node != "" {
			label += "  ·  " + displayName(key.node)
		}
		list = append(list, &menuItem{Label: label, Disabled: true})
	}
	add := func(label string, blocked bool, fn func()) *menuItem {
		m := item(label, "", func() { fn(); d.redraw() })
		m.Disabled = blocked
		list = append(list, m)
		return m
	}
	sep := func() { list = append(list, mygo.Separator()) }
	if d.reconnecting() {
		add("Disconnect", key.busy, d.toggle)
	} else if key.running {
		label := "Stop Ratash"
		if online {
			label = "Disconnect"
		}
		add(label, key.busy, func() { d.run(action{op: "stop"}, nil) })
		if !online && s.configured() {
			add("Connect", key.busy, d.toggle)
		}
	} else {
		add("Connect", key.busy || d.link == "connecting", func() { d.run(action{op: "start"}, nil) })
	}
	sep()
	if key.ready {
		add("Restart to Update", !key.canRestart, d.restartUpdate)
		sep()
	}
	if key.issue {
		add("View error…", false, func() { d.show(d.tab) })
		sep()
	}
	if online {
		count := 0
		for _, r := range d.prefs.Recent {
			if r.Profile != key.profile {
				continue
			}
			name := displayName(r.Name)
			if r.Group != key.group {
				name += "  ·  " + displayName(r.Group)
			}
			m := add(name, key.busy, func() {
				if d.status.key() == s.key() {
					d.selectNode(group{ID: r.GroupID, Name: r.Group}, node{ID: r.ID, Name: r.Name}, key.generation)
				}
			})
			m.Type, m.Checked = mygo.MenuItemCheckbox, r.ID == key.id && r.Group == key.group
			count++
			if count == 6 {
				break
			}
		}
		if count > 0 {
			sep()
		}
	}
	add("Open Ratash", false, func() { d.show(d.tab) })
	add("Settings…", false, func() { d.show(settings) })
	sep()
	list = append(list, &menuItem{Label: "Quit Ratash", Role: mygo.RoleQuit})
	d.tray.SetMenu(mygo.NewMenu(list))
}
