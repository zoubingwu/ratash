package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func (d *desktop) appearance(value string) {
	d.prefs.Appearance = value
	if d.win != nil {
		mygo.Theme.SetSource(mygo.ThemeSource(value))
		d.loadScene()
	}
	d.save()
}

func (d *desktop) checkSettings() {
	d.checkLogin(false)
	d.checkSkill(skillCheck)
}

func (d *desktop) checkSkill(action skillAction) {
	if d.checkingSkill || d.win == nil {
		return
	}
	d.checkingSkill, d.skillError = true, ""
	go func() {
		home, err := os.UserHomeDir()
		var installed bool
		if err == nil {
			installed, err = configureSkill(bundledSkill(), filepath.Join(home, skillDir), action)
		}
		d.update(func() {
			d.checkingSkill, d.skillInstalled = false, installed
			if err != nil {
				d.skillError = err.Error()
			}
		})
	}()
}

func (d *desktop) checkLogin(toggle bool) {
	if d.savingLogin || d.win == nil {
		return
	}
	d.savingLogin, d.loginError = true, ""
	desired := !d.login
	go func() {
		var err error
		if toggle {
			err = mygo.App.SetOpenAtLogin(desired)
		}
		enabled := openAtLogin()
		d.update(func() {
			d.savingLogin, d.login = false, enabled
			if err != nil {
				d.loginError = err.Error()
			} else if toggle && desired && !enabled {
				d.loginError = "Allow Ratash in System Settings under Login Items."
			}
		})
	}()
}

func (d *desktop) refreshGeo() {
	if d.checkingGeo || d.win == nil {
		return
	}
	d.checkingGeo, d.geo = true, ""
	go func() {
		detail := refreshGeo(d.ctx)
		d.update(func() { d.checkingGeo, d.geo = false, detail })
	}()
}

func (d *desktop) preference(c *ui.Context, label string, on, blocked bool, change func()) {
	row(c, 0).Height(45).Border(.5, d.palette.line).BorderWidth(.5, 0, 0, 0).Children(func() {
		line(c, label, 14, 400, d.palette.ink).Grow(1)
		d.switcher(c, label, on, blocked, change)
	})
}

func (d *desktop) settingsPage(c *ui.Context) {
	p := d.palette
	d.header(c, "Settings", "", nil)
	ui.Scroll(c).Grow(1).Padding(0, 22, 24).Children(func() {
		surface(ui.Column(c), p).Padding(4, 16).Children(func() {
			row(c, 0).Height(47).Children(func() {
				line(c, "Appearance", 14, 400, p.ink).Grow(1)
				row(c, 0).Padding(3).Radius(11).Background(p.panel).Children(func() {
					for _, mode := range []string{"System", "Light", "Dark"} {
						value := strings.ToLower(mode)
						sel := d.prefs.Appearance == value
						b := ui.ButtonBase(c).Size(65, 25).Label(mode).AccessSelected(sel).Radius(8)
						fg := p.secondary
						if sel {
							b.Background(p.surface).Shadow(0, 1, 4, 0, p.shadow)
							fg = p.ink
						}
						b.OnClick(func() { d.appearance(value) }).Children(func() { line(c, mode, 12.5, 530, fg) })
					}
				})
			})
			d.preference(c, "Open at login", d.login, d.savingLogin, func() { d.checkLogin(true) })
			if d.loginError != "" {
				d.messageBox(c, d.loginError, false, nil, nil)
			}
			if runtime.GOOS == "darwin" {
				d.preference(c, "Show menu bar icon", d.prefs.MenuBar, false, func() { d.prefs.MenuBar = !d.prefs.MenuBar; d.save() })
			}
			d.preference(c, "Menu bar speeds", d.prefs.Speed, !d.prefs.MenuBar, func() { d.prefs.Speed = !d.prefs.Speed; d.save() })
			d.preference(c, "Sidebar traffic", d.prefs.Traffic, false, func() {
				d.pauseMeter()
				d.prefs.Traffic = !d.prefs.Traffic
				d.history = history{}
				d.save()
			})
			row(c, 10).Height(45).Border(.5, p.line).BorderWidth(.5, 0, 0, 0).Children(func() {
				line(c, "Agent skill", 14, 400, p.ink)
				line(c, "~/"+skillDir, 12, 400, p.muted).Grow(1)
				if d.skillInstalled && !d.checkingSkill {
					icon(c, "check", 16, p.green)
					line(c, "Installed", 13, 500, p.green)
				} else {
					d.button(c, "Install", "", "Install Ratash agent skill", small|off(d.checkingSkill)).OnClick(func() {
						d.checkSkill(skillInstall)
					})
				}
			})
			if d.skillError != "" {
				d.messageBox(c, d.skillError, false, nil, nil)
			}
		})
		line(c, "Network", 16, 620, p.ink).Margin(20, 0, 9, 4)
		surface(ui.Column(c), p).Padding(6, 16).Children(func() { d.network(c) })
		row(c, 10).Padding(20, 0, 0, 4).Children(func() {
			d.mark(c, 38)
			ui.Column(c).Grow(1).Gap(3).Children(func() {
				line(c, "Ratash "+version, 14, 600, p.ink)
				ui.Text(c, d.upgrade.detail()).TextColor(p.muted).FontSize(12)
			})
			if d.upgrade.phase == "ready" || d.upgrade.phase == "staged" {
				d.button(c, "Restart to Update", "", "", primary|small|off(!d.canRestart())).OnClick(d.restartUpdate)
			} else {
				d.button(c, "Check for Updates", "", "", small|off(d.upgrade.phase != "")).OnClick(func() { d.checkUpdate(true) })
			}
		})
	})
}

func capital(s string) string {
	if s == "" {
		return ""
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (d *desktop) network(c *ui.Context) {
	p, s := d.palette, d.status
	info := func(label, value string) {
		fg := p.muted
		if label == "Connection" && s.online() {
			fg = p.green
		}
		row(c, 16).Height(37).Children(func() {
			line(c, label, 14, 400, p.ink)
			line(c, value, 13, 400, fg).Grow(1).TextAlign(ui.End)
		})
	}
	profile, supervisor := "—", "Unavailable"
	if d.connected() {
		profile = fallback(s.Profile.Value.Name, "None")
		supervisor = capital(s.Supervisor.Lifecycle)
	} else if d.link == "stopped" {
		supervisor = "Stopped"
	}
	info("Profile", profile)
	info("Supervisor", supervisor)
	info("Mihomo", capital(fallback(s.Core.Lifecycle, "Unavailable")))
	info("Routing", "Rule")
	row(c, 12).MinHeight(37).Children(func() {
		line(c, "Geo data", 14, 400, p.ink)
		line(c, d.geo, 12, 400, p.muted).Grow(1).TextAlign(ui.End)
		label := "Update Now"
		if d.checkingGeo {
			label = "Checking…"
		}
		d.button(c, label, "", "", small|off(d.checkingGeo)).OnClick(d.refreshGeo)
	})
	info("Connection", d.label())
	reason := map[string]string{"no_active_profile": "Add a subscription to connect.", "permission_denied": "Network access was denied. Check the installed Ratash service.", "unsupported": "This system does not support network capture.", "core_unavailable": "The Mihomo Core is unavailable."}[s.Tun.Reason.Value]
	if reason != "" {
		d.messageBox(c, reason, true, nil, nil)
	}
	if len(s.Supervisor.Health) > 0 {
		var reasons []string
		for _, reason := range s.Supervisor.Health {
			words := strings.Split(reason, "_")
			for i, w := range words {
				words[i] = capital(w)
			}
			reasons = append(reasons, strings.Join(words, " "))
		}
		d.messageBox(c, strings.Join(reasons, ", "), true, nil, nil)
	}
	if v := s.Runtime.Recovery.Status; v != "" && v != "not_required" {
		info("Recovery", capital(v))
	}
	if !d.connected() && d.link != "stopped" && d.connectError != "" {
		d.messageBox(c, d.connectError, false, d.reload, nil)
	}
}
