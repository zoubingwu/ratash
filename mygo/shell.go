package main

import (
	"runtime"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
)

var symbols = [...]string{"nodes", "profiles", "rules", "connections", "logs", "settings"}
var themes = [...]*ui.Theme{ui.LightTheme(), ui.DarkTheme()}

func (d *desktop) view(c *ui.Context) {
	darkMode := d.prefs.Appearance == "dark" || d.prefs.Appearance == "system" && c.Theme().Dark
	p, theme := &light, themes[0]
	if darkMode {
		p, theme = &dark, themes[1]
	}
	if c.Preferences().ReduceMotion {
		c.DisableAnimations()
	}
	d.palette = p
	c.SetTheme(theme)
	background := p.background
	if c.Vibrancy() {
		background = ui.Transparent
	}
	ui.Row(c).Fill().AlignItems(ui.Stretch).Background(background).Children(func() {
		d.sidebar(c)
		ui.Column(c.Key(d.tab)).Grow(1).MinWidth(0).Clip().Background(p.background).Children(func() {
			if d.message != "" {
				ui.Box(c).Padding(14, 24, 0).Children(func() { d.messageBox(c, d.message, false, nil, func() { d.message = ""; d.syncTray() }) })
			}
			switch {
			case d.tab == settings:
				d.settingsPage(c)
			case d.browsing() && d.tab == proxies:
				d.nodeGrid(c)
			case d.needsSetup() || d.disconnected() && d.tab == profiles:
				d.welcome(c)
			case !d.connected():
				if d.canToggle() {
					d.empty(c, "", "Ready to connect", "Connect to route system traffic and DNS using your active profile.", func() { d.button(c, "Connect", "power", "", primary).OnClick(d.toggle) })
				} else {
					d.empty(c, "", d.label(), "", nil)
				}
			case d.tab == proxies:
				d.nodeGrid(c)
			case d.tab == profiles:
				d.profilePage(c)
			case d.tab == rules:
				d.rulePage(c)
			case d.tab == connections:
				d.connectionPage(c)
			case d.tab == logs:
				d.logPage(c)
			}
		})
	})
	if d.sheet != nil {
		d.dialog(c, d.sheet)
	}
}

func (d *desktop) nav(c *ui.Context, t tab) {
	p := d.palette
	selected := t == d.tab
	gap := float32(10)
	if t == connections && d.status.Count >= 100 {
		gap = 6
	}
	btn := row(c.Key(t), gap).Height(37).PaddingX(12).Radius(13).Focusable().Role(ui.RoleButton).Label(pages[t]).AccessSelected(selected).FocusRingColor(p.blue).OnClick(func() { d.navigate(t) })
	if t == settings {
		btn.Grow(1)
	}
	opacity := float32(1)
	fg, symbol, weight := p.secondary, p.muted, 480
	if selected {
		btn.Background(p.subtle).Shadow(0, 1, 3, 0, p.shadow)
		fg, symbol, weight = p.blue, p.blue, 595
	} else if btn.Hovered() {
		opacity = .82
	}
	if btn.Pressed() {
		opacity = .74
	}
	btn.Opacity(btn.Animate("opacity", opacity, 100*time.Millisecond))
	fg = btn.AnimateColor("label", fg, ui.Animation{Duration: 120 * time.Millisecond})
	btn.Children(func() {
		icon(c, symbols[t], 18, symbol)
		line(c, pages[t], 14, weight, fg).Grow(1).LetterSpacing(-.22)
		if t == connections && d.status.Streams.Connections == "healthy" {
			line(c, strconv.Itoa(d.status.Count), 12, 530, p.muted)
		}
	})
}

func (d *desktop) sidebar(c *ui.Context) {
	p := d.palette
	top := float32(18)
	if runtime.GOOS == "darwin" {
		top = 54
	}
	ui.Box(c).Width(188).Shrink(0).Background(p.sidebar).Children(func() {
		ui.Column(c).Grow(1).Padding(0, 12, 12).LinearGradient(p.chrome).
			Border(.5, p.hairline).BorderWidth(0, .5, 0, 0).Children(func() {
			row(c, 9).DragWindow().PaddingTop(top).Margin(0, 9, 14).Children(func() {
				d.mark(c, 36)
				line(c, "Ratash", 20, 680, p.ink).LetterSpacing(-.6)
			})
			row(c, 10).MarginX(9).Height(40).Children(func() {
				on := d.status.online() && d.pending.op != "stop"
				toggleLabel := "Connect Ratash"
				if on {
					toggleLabel = "Disconnect Ratash"
				}
				ui.Column(c).Grow(1).Gap(2).Children(func() {
					line(c, d.label(), 13.5, 620, p.ink)
					if on {
						line(c, elapsed(c.Now().UnixMilli()-d.since), 12, 400, p.muted).FontFeatures("tnum")
						if d.visible() && c.Now().UnixMilli()-d.status.at >= 1000 {
							c.After(1050 * time.Millisecond)
						}
					}
				})
				d.switcher(c, toggleLabel, on, !d.canToggle(), d.toggle)
			})
			ui.Box(c).Height(1).Margin(13, 9, 14).Background(p.line)
			ui.Column(c).Gap(4).Children(func() {
				for i := range settings {
					d.nav(c, i)
				}
			})
			spacer(c).DragWindow()
			if d.upgrade.phase == "ready" {
				d.button(c, "Restart to Update", "", "", small|primary|off(!d.canRestart())).Margin(0, 6, 12).OnClick(d.restartUpdate)
			}
			if d.prefs.Traffic {
				d.activity(c)
			}
			ui.Box(c).Height(1).Margin(0, 9, 10).Background(p.line)
			row(c, 6).Children(func() {
				d.nav(c, settings)
				glyph, next := "moon", "dark"
				if p == &dark {
					glyph, next = "sun", "light"
				}
				d.button(c, "", glyph, "Switch to "+next+" mode", quiet).OnClick(func() { d.appearance(next) })
			})
		})
	})
}

func (d *desktop) activity(c *ui.Context) {
	p := d.palette
	ui.Column(c).Padding(0, 11, 16).Gap(8).Children(func() {
		ui.Box(c).Height(50).MarginBottom(3).Draw(d.graph)
		for _, down := range []bool{true, false} {
			row(c, 6).Children(func() {
				label, glyph, color, value := "Up", "upload", p.cyan, d.status.Traffic.Up
				if down {
					label, glyph, color, value = "Down", "download", p.primary, d.status.Traffic.Down
				}
				icon(c, glyph, 15, color)
				line(c, label, 12, 400, p.secondary).Grow(1)
				rate := "—"
				if d.status.liveTraffic() {
					rate = bytesText(value) + "/s"
				}
				line(c, rate, 12, 560, p.ink).FontFeatures("tnum")
			})
		}
	})
}

func (d *desktop) graph(p *ui.Painter, r ui.Rect) {
	peak := uint64(1024)
	for _, s := range d.history {
		peak = max(peak, s.Up, s.Down)
	}
	w, h := r.W-6, r.H-4
	for _, down := range []bool{true, false} {
		color := d.palette.cyan
		if down {
			color = d.palette.primary
		}
		var path ui.Path
		var last float32
		for i, s := range d.history {
			v := s.Up
			if down {
				v = s.Down
			}
			x := r.X + float32(i)*w/44
			y := r.Y + h - float32(v)/float32(peak)*(h-4)
			if i == 0 {
				path.MoveTo(x, y)
			} else {
				mid := x - w/88
				path.CubeTo(mid, last, mid, y, x, y)
			}
			last = y
		}
		p.StrokePath(&path, 1.55, color)
		path.LineTo(r.X+w, r.Y+h).LineTo(r.X, r.Y+h).Close()
		p.FillPathGradient(&path, ui.LinearGradient{Angle: 180, From: tint(color, 68), To: tint(color, 4)})
		p.Fill(ui.Rect{X: r.X + w - 2.8, Y: last - 2.8, W: 5.6, H: 5.6}, color, 2.8)
	}
}
