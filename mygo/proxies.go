package main

import (
	"math"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
)

type grid struct {
	cols                          int
	height, gap, banner, bar, top float32
	narrow                        bool
}

func geometry(width, height float32) grid {
	g := grid{cols: max(4, int((width-26)/167)), height: 56, gap: 9, banner: 142, bar: 54, top: 18, narrow: width < 705}
	if height < 740 {
		g.height, g.gap, g.banner, g.bar = 52, 7, 122, 50
	}
	if g.cols > 4 {
		g.banner = float32(math.Round(float64(min(188, height*.24))))
	}
	if g.banner < 140 {
		g.top = 14
	}
	return g
}

func (d *desktop) move(index, cols int) {
	if len(d.indices) == 0 {
		return
	}
	d.cursor = max(0, min(len(d.indices)-1, index))
	d.list.ScrollIntoView(d.cursor / cols)
}

func (d *desktop) keys(c *ui.Context, g grid) {
	if d.sheet != nil || len(d.indices) == 0 {
		return
	}
	c.OnWindowShortcut(0, ui.KeyHome, func() { d.move(0, g.cols) })
	c.OnWindowShortcut(0, ui.KeyEnd, func() { d.move(len(d.indices)-1, g.cols) })
	step := func(n int) {
		if d.cursor < 0 {
			d.move(0, g.cols)
		} else {
			d.move(d.cursor+n, g.cols)
		}
	}
	c.OnWindowShortcut(0, ui.KeyUp, func() { step(-g.cols) })
	c.OnWindowShortcut(0, ui.KeyDown, func() { step(g.cols) })
	if d.cursor >= 0 {
		c.OnWindowShortcut(0, ui.KeyLeft, func() { step(-1) })
		c.OnWindowShortcut(0, ui.KeyRight, func() { step(1) })
		c.OnWindowShortcut(0, ui.KeyEscape, func() { d.cursor = -1 })
		c.OnWindowShortcut(0, ui.KeyEnter, func() {
			if d.cursor >= 0 && d.cursor < len(d.indices) {
				d.choose(d.catalog.nodes[d.indices[d.cursor]])
			}
		})
	}
}

func (d *desktop) banner(c *ui.Context, g grid) {
	p := d.palette
	n := d.picked()
	label := "Proxies"
	if n != nil {
		label = title(n.Name)
	}
	bg := ui.Hex("#f3f8ff")
	if p == &dark {
		bg = ui.Hex("#17213d")
	}
	surface(ui.Column(c), p).MarginX(18).MarginTop(g.top).Height(g.banner).Shrink(0).Clip().Radius(20).DragWindow().Justify(ui.Center).Background(p.wash).Children(func() {
		back := ui.Box(c).Absolute().Fill().Top(0).Left(0).Background(bg)
		if !d.status.online() {
			back.Opacity(.56)
		}
		back.Children(func() {
			if d.art.scene != nil {
				ui.Image(c, d.art.scene).Absolute().Right(0).Top(0).Height(g.banner).Width(g.banner*(1500.0/384)).MaxWidthPercent(100).Fit(ui.Cover).ObjectPosition(1, .5).MaskLinearGradient(ui.LinearGradient{Angle: 90, From: ui.Transparent, To: white, End: .18})
			}
		})
		info := ui.Column(c).ZIndex(2).AlignSelf(ui.Start).MaxWidthPercent(54).PaddingLeft(25).Gap(8)
		if n != nil {
			tip := displayName(n.Name)
			if n.Source.Provider != "" {
				tip += " · " + displayName(n.Source.Provider)
			}
			info.Tooltip(tip).Label(n.Name)
			if d.draft == nil && !d.busy() && d.loadError == "" {
				info.Role(ui.RoleButton).Label("Show selected node · " + n.Name).OnClick(func() {
					for i, idx := range d.indices {
						if d.selected(d.catalog.nodes[idx]) {
							d.move(i, g.cols)
							return
						}
					}
				})
			}
		}
		info.Children(func() {
			size := float32(37)
			if g.banner < 140 {
				size = 32
			}
			if textLength(label) > 18 {
				size = 25
			}
			line(c, label, size, 695, p.title).LetterSpacing(-1.05).TruncateMiddle()
			if n == nil {
				return
			}
			row(c, 7).Children(func() {
				detail := n.kind()
				if n.Target != nil {
					detail += "  ·  " + displayName(n.Target.Name)
				}
				if n.issue() != "" {
					detail = n.issue()
				} else if d.status.online() && n.Delay != nil && n.Freshness != "stale" && n.Probe != "failed" {
					icon(c, "pulse", 17, p.caption)
					detail = strconv.Itoa(*n.Delay) + " ms  ·  " + detail
				}
				line(c, detail, 13, 510, p.caption).Shrink(1)
			})
		})
	})
}

func displayName(name string) string {
	if prefix, short, ok := strings.Cut(name, "::"); ok && (prefix == "local" || len(prefix) == 36) {
		return short
	}
	return name
}

func selectedLeaf(current map[string]string, name string) string {
	for range 64 {
		next, group := current[name]
		if !group {
			return displayName(name)
		}
		name = next
	}
	return ""
}

func (d *desktop) groups(m *ui.Menu) {
	cat := d.catalog
	if cat == nil {
		return
	}
	groups := cat.groups
	if d.browsing() {
		groups = []group{cat.group}
	}
	current := make(map[string]string, len(groups))
	for _, g := range groups {
		name := g.Current
		if name == "" && g.Selected != nil {
			name = g.Selected.Name
		}
		current[g.Name] = name
	}
	m.MaxWidth(460)
	last := ""
	for i, g := range groups {
		prefix, _, _ := strings.Cut(g.Name, "::")
		if g.Source == "" {
			prefix = ""
		}
		if i == 0 || prefix != last {
			if i != 0 {
				m.Separator()
			}
			if g.Source != "" {
				m.Item(g.Source).Disabled(true)
			}
			last = prefix
		}
		if m.Item(displayName(g.Name)).ID(g.ID).Trailing(selectedLeaf(current, g.Name)).Checked(cat.group.ID == g.ID).Chosen() {
			d.showGroup(g.ID)
			return
		}
	}
}

func (d *desktop) sortMenu(m *ui.Menu) {
	for _, v := range []string{"Default", "Latency", "Name"} {
		if m.Item(v).Checked(d.order == v).Chosen() {
			d.order = v
			d.sortNodes(true)
		}
	}
}

func (d *desktop) options(m *ui.Menu, n node) {
	if d.catalog == nil || n.ID == "" || d.busy() {
		return
	}
	m.Item(displayName(n.Name) + " · " + n.kind()).Disabled(true)
	if d.status.online() && n.canTest() && m.Item("Test latency").Disabled(n.Probe == "in_flight").Chosen() {
		d.probe(n.ID)
	}
}

func (d *desktop) nodeGrid(c *ui.Context) {
	width, height := c.Size()
	g := geometry(width-188, height)
	p := d.palette
	d.keys(c, g)
	d.banner(c, g)
	row(c, 8).MarginX(18).Height(g.bar).Shrink(0).Children(func() {
		name, count := "Proxy groups", "Loading…"
		if d.catalog != nil {
			name = displayName(d.catalog.group.Name)
			count = strconv.Itoa(len(d.indices)) + " nodes"
			if len(d.indices) == 1 {
				count = "1 node"
			}
		}
		row(c, 5).MaxWidthPercent(42).Height(30).Radius(7).Label(name).PopoverMenuButton(d.groups).Children(func() {
			line(c, name, 16, 650, p.ink).LetterSpacing(-.3).Shrink(1)
			icon(c, "down", 14, p.secondary)
		})
		line(c, count, 12.5, 400, p.muted)
		spacer(c)
		d.button(c, "", "sort", "Sort nodes · "+d.order, highlight(d.order != "Default")).Menu(d.sortMenu)
		testing := d.pending.op == "delay_probe" || d.status.Probes.Testing > 0
		hint := "Test all nodes"
		if testing {
			hint = "Testing latency…"
		}
		blocked := d.busy() || d.catalog == nil || !d.status.online() || d.status.Probes.Count == 0 || d.loadError != ""
		d.button(c, "", "speed", hint, highlight(testing)|off(blocked)).OnClick(func() { d.probe("") })
	})
	d.loadIssue(c)
	if d.catalog == nil {
		return
	}
	if !d.catalog.group.Selectable {
		ui.Box(c).Margin(0, 18, 8).Children(func() { d.messageBox(c, d.catalog.group.Kind+" chooses automatically.", true, nil, nil) })
	}
	if len(d.indices) == 0 {
		d.empty(c, "nodes", "No nodes in this group", "", nil)
		return
	}
	rows := (len(d.indices) + g.cols - 1) / g.cols
	d.gridCols = g.cols
	d.list.RowHeight = g.height + g.gap
	ui.List(c.Key("nodes"), &d.list, rows, func(i int) {
		ui.Row(c).AlignItems(ui.Start).Padding(2, 5, 0).Height(g.height + g.gap).Gap(g.gap).Children(func() {
			for col := range g.cols {
				pos := i*g.cols + col
				if pos >= len(d.indices) {
					spacer(c)
					continue
				}
				d.card(c, g, pos, d.catalog.nodes[d.indices[pos]])
			}
		})
	}).Grow(1).MarginX(13)
}

func (d *desktop) card(c *ui.Context, g grid, index int, n node) {
	p := d.palette
	selected := d.selected(n)
	changing := d.pending.op == "proxy_select" && d.pending.node == n.ID
	targetLatency := n.Target != nil && n.issue() == "" && n.Delay != nil && n.Freshness == "fresh"
	latency := d.status.online() && !changing && (n.canTest() || targetLatency)
	disabled := d.busy() || d.loadError != "" || n.issue() != "" || n.opensGroup() && d.browsing() || !n.opensGroup() && !d.catalog.group.Selectable
	menu := func(m *ui.Menu) { d.options(m, n) }
	card := surface(ui.Box(c), p).Grow(1).MinWidth(0).Height(g.height).Radius(14)
	hover := card.Hovered() && n.ID != "" && !d.busy()
	ink, detail := p.ink, p.muted
	if selected {
		ink, detail = white, white
		from, to := ui.Hex("#319aff"), ui.Hex("#0971f6")
		if p == &dark {
			from, to = ui.Hex("#1c8af5"), ui.Hex("#066be4")
		}
		card.Gradient(from, to, 130).BorderColor(ui.Hex("#ffffff26")).Shadow(0, 2, 5, 0, ui.Hex("#0874ea28"))
	} else if hover {
		card.BorderColor(p.border)
	}
	if index == d.cursor {
		card.Border(2, p.blue)
	}
	card.ContextMenu(menu).Children(func() {
		pad, gap, size, font := float32(11), float32(9), float32(28), float32(13.5)
		if g.narrow {
			pad, gap, size, font = 8, 7, 25, 12.5
		}
		desc := n.kind()
		if n.Source.Provider != "" {
			desc += " · " + displayName(n.Source.Provider)
		}
		if n.issue() != "" {
			desc += " · " + n.issue()
		}
		if n.Freshness == "stale" {
			desc += " · Stale"
		}
		body := row(c, gap).Grow(1).Role(ui.RoleButton).Label(n.Name).Description(desc).AccessSelected(selected).Busy(changing).Disabled(disabled).DimDisabled(false).PaddingX(pad).Tooltip(displayName(n.Name) + "\n" + desc)
		if n.issue() != "" {
			body.Opacity(.7)
		}
		body.OnClick(func() { d.choose(n) }).Children(func() {
			name := d.region(c, n.Name, n.Member == "group", size)
			text := ui.Column(c).Grow(1).MinWidth(0).Gap(3)
			if hover {
				text.MarginRight(17)
			}
			text.Children(func() {
				line(c, name, font, 590, ink).LetterSpacing(-.15).TruncateMiddle()
				sub := n.kind()
				switch {
				case changing:
					sub = "Switching…"
					detail = p.blue
				case latency:
					sub = ""
				case n.issue() != "":
					sub = n.issue()
					detail = p.orange
				case n.Target != nil || n.Kind == "URLTest":
					sub = "—"
				}
				line(c, sub, 11.5, 400, detail).Height(14)
			})
			if !hover && selected {
				ui.Box(c).Size(15, 15).Center().Radius(8).Background(white).Children(func() { icon(c, "check", 12, ui.Hex("#1178f8")) })
			} else if n.opensGroup() {
				icon(c, "next", 14, p.muted)
			}
		})
		if latency {
			d.latency(c, n, selected, g.narrow)
		}
		if hover {
			fg := p.blue
			if selected {
				fg = white
			}
			ui.ButtonBase(c).Label("Options for "+n.Name).Absolute().Right(5).Top((g.height-24)/2).Size(23, 23).Radius(12).Menu(menu).Children(func() { icon(c, "more", 16, fg) })
		}
	})
}

func (d *desktop) latency(c *ui.Context, n node, selected, narrow bool) {
	p := d.palette
	left := float32(45)
	if narrow {
		left = 36
	}
	b := row(c, 5).Absolute().Left(left).Bottom(6).PaddingX(4).Height(19).Radius(6)
	fg := p.muted
	if selected {
		fg = white
	}
	if n.Target != nil {
		b.PassThrough().Children(func() {
			d.signal(c, *n.Delay, selected)
			line(c, strconv.Itoa(*n.Delay)+" ms", 11.5, 490, fg)
		})
		return
	}
	tip, label := "Test latency", "Test"
	if n.Tested != 0 {
		tip = "Last test · " + date(n.Tested)
		if n.Freshness == "stale" {
			tip = "Stale · " + date(n.Tested)
		}
	}
	switch n.Probe {
	case "in_flight":
		label = "Testing…"
	case "queued":
		label, tip = "Queued", "Test this node next"
	case "failed":
		label = "Failed"
		if !selected {
			fg = p.red
		}
	default:
		if n.Delay != nil {
			label = strconv.Itoa(*n.Delay) + " ms"
		}
	}
	b.Role(ui.RoleButton).Label("Test " + n.Name).Tooltip(tip).Disabled(d.busy() || n.Probe == "in_flight").DimDisabled(false)
	if b.Hovered() {
		b.Background(p.hover)
	}
	b.OnClick(func() { d.probe(n.ID) }).Children(func() {
		if n.Probe == "succeeded" && n.Freshness != "stale" && n.Delay != nil && n.issue() == "" {
			d.signal(c, *n.Delay, selected)
		} else {
			glyph := "bolt"
			if n.Freshness == "stale" || n.Probe == "failed" {
				glyph = "refresh"
			}
			icon(c, glyph, 12, fg)
		}
		line(c, label, 11.5, 490, fg)
	})
}

func (d *desktop) signal(c *ui.Context, delay int, selected bool) {
	p := d.palette
	strength, color, bars := 3, p.fast, p.bars
	if delay >= 145 {
		strength, color = 2, p.orange
	}
	if delay > 208 {
		strength, color = 1, p.red
	}
	if selected {
		color, bars = white, tint(white, 86)
	}
	ui.Box(c).Size(12, 11).Draw(func(p *ui.Painter, r ui.Rect) {
		for i := range 3 {
			h := float32(4 + 3*i)
			if i >= strength {
				color = bars
			}
			p.Fill(ui.Rect{X: r.X + float32(4*i), Y: r.Y + 11 - h, W: 2.5, H: h}, color, 1)
		}
	})
}
