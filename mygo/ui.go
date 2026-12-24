package main

import (
	"fmt"
	"strconv"
	"time"
	"unicode/utf16"

	"github.com/egoist/mygo/ui"
)

var white = ui.RGB(255, 255, 255)
var glyphs = map[string]*ui.SVG{}

func icon(c *ui.Context, name string, size float32, color ui.Color) ui.Element {
	return ui.Icon(c, glyph(name)).Size(size, size).Shrink(0).TextColor(color)
}

func glyph(name string) *ui.SVG {
	svg := glyphs[name]
	if svg == nil {
		weight := "1.85"
		switch name {
		case "more":
			weight = "3.7"
		case "check":
			weight = "2.8"
		case "down", "download", "upload":
			weight = "2.4"
		}
		svg = ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path fill="none" stroke="currentColor" stroke-width="` + weight + `" stroke-linecap="round" stroke-linejoin="round" d="` + paths[name] + `"/></svg>`))
		glyphs[name] = svg
	}
	return svg
}

// Match the original desktop's UTF-16 limits without allocating a copy.
func textLength(text string) int {
	n := 0
	for _, r := range text {
		n += utf16.RuneLen(r)
	}
	return n
}

func bytesText(n uint64) string {
	if n < 1024 {
		return strconv.FormatUint(n, 10) + " B"
	}
	v := float64(n)
	for _, unit := range [...]string{"KB", "MB", "GB", "TB"} {
		v /= 1024
		if v < 1024 || unit == "TB" {
			digits := 0
			if v < 10 {
				digits = 1
			}
			return strconv.FormatFloat(v, 'f', digits, 64) + " " + unit
		}
	}
	return "—"
}

func date(ms int64) string {
	if ms == 0 {
		return "—"
	}
	return time.UnixMilli(ms).Format("Jan 2, 15:04:05")
}

func elapsed(ms int64) string {
	s := max(0, ms/1000)
	return fmt.Sprintf("%02d:%02d:%02d", s/3600, s/60%60, s%60)
}

func line(c *ui.Context, s string, size float32, weight int, color ui.Color) ui.Element {
	return ui.Text(c, s).FontSize(size).FontWeight(weight).TextColor(color).MaxLines(1).MinWidth(0)
}

func row(c *ui.Context, gap float32) ui.Element { return ui.Row(c).AlignItems(ui.Center).Gap(gap) }

func spacer(c *ui.Context) ui.Element { return ui.Box(c).Grow(1) }

func surface(e ui.Element, p *palette) ui.Element {
	return e.Background(p.surface).Radius(15).Border(.5, p.hairline).Shadow(0, 1, 3, 0, p.shadow)
}

func tint(color ui.Color, a uint8) ui.Color { color.A = a; return color }

func (d *desktop) mark(c *ui.Context, size float32) {
	ui.Image(c, d.art.mark).Size(size, size).Shrink(0)
}

type style uint

const (
	small style = 1 << iota
	primary
	danger
	active
	quiet
	disabled
)

func off(disable bool) style {
	if disable {
		return disabled
	}
	return 0
}

func highlight(on bool) style {
	if on {
		return active
	}
	return 0
}

func (d *desktop) button(c *ui.Context, label, glyph, hint string, flags style) ui.Element {
	p := d.palette
	size, pad, font, symbol := float32(32), float32(14), float32(13), float32(16)
	if flags&small != 0 {
		size, pad, font, symbol = 27, 11, 12, 14
	}
	name := label
	if hint != "" {
		name = hint
	}
	b := ui.ButtonBase(c).Row().Center().Label(name).Height(size).Gap(6).Radius(16).Shrink(0).FocusRingColor(p.blue).Disabled(flags&disabled != 0)
	if hint != "" {
		b.Tooltip(hint)
	}
	if label == "" {
		b.Width(size)
	} else {
		b.PaddingX(pad)
	}
	bg, fg := p.surface, p.ink
	switch {
	case flags&active != 0:
		bg, fg = p.wash, p.blue
	case flags&primary != 0:
		bg, fg = p.primary, white
		if flags&danger != 0 {
			bg = ui.Hex("#c7343b")
		}
	case flags&quiet != 0:
		bg, fg = ui.Transparent, p.secondary
	}
	if flags&quiet == 0 {
		b.Shadow(0, 1, 3, 0, p.shadow)
		if flags&primary == 0 {
			b.Border(.5, p.line)
		}
	}
	if flags&disabled != 0 {
		b.DimDisabled(false).Opacity(.48)
	} else {
		if b.Hovered() {
			switch {
			case flags&danger != 0:
				bg = ui.Hex("#ae2831")
			case flags&primary != 0:
				bg = ui.Hex("#006be2")
			case flags&quiet != 0:
				bg = p.hover
			default:
				bg = p.subtle
			}
		}
		if b.Pressed() {
			b.Opacity(.78)
		}
	}
	return b.Background(bg).Children(func() {
		if glyph != "" {
			icon(c, glyph, symbol, fg)
		}
		if label != "" {
			line(c, label, font, 550, fg)
		}
	})
}

func (d *desktop) switcher(c *ui.Context, label string, on, blocked bool, change func()) {
	p := d.palette
	b := ui.ButtonBase(c).Role(ui.RoleSwitch).Checked(on).Label(label).Size(34, 22).Justify(ui.Center).Disabled(blocked).DimDisabled(false)
	if blocked {
		b.Opacity(.55)
	}
	x, color := float32(0), p.track
	if on {
		x, color = 14, ui.Hex("#34c759")
	}
	x = b.Animate("thumb", x, 180*time.Millisecond)
	color = b.AnimateColor("track", color, ui.Animation{Duration: 180 * time.Millisecond})
	b.Children(func() {
		ui.Box(c).Size(34, 20).Radius(10).Background(color).Padding(2).Children(func() {
			ui.Box(c).Size(16, 16).MarginLeft(x).Radius(8).Background(white).Shadow(0, 1, 3, 0, ui.Hex("#0f162333"))
		})
	})
	b.OnClick(change)
}

func (d *desktop) header(c *ui.Context, title, badge string, actions func()) {
	p := d.palette
	row(c, 9).DragWindow().PaddingX(22).Height(70).Shrink(0).Children(func() {
		line(c, title, 24, 670, p.ink).LetterSpacing(-.65)
		if badge != "" {
			line(c, badge, 13, 400, p.muted)
		}
		spacer(c)
		if actions != nil {
			actions()
		}
	})
}

func (d *desktop) search(c *ui.Context, placeholder string, width float32) {
	p := d.palette
	box := row(c, 6).Width(width).Shrink(1).MinWidth(128).Height(32).Radius(16).PaddingX(11).Border(1, ui.Transparent).Background(p.panel)
	if box.FocusWithin() {
		box.BorderColor(p.primary).Background(p.surface)
	}
	box.Children(func() {
		icon(c, "search", 15, p.muted)
		in := ui.TextInputBase(c.Key("search"), &d.query).Label(placeholder).Placeholder(placeholder).MaxLength(256).Autocorrect(false).Grow(1).Height(28).FontSize(13).TextColor(p.ink).PlaceholderColor(p.muted).FocusRing(false)
		if d.find {
			in.Focus()
			d.find = false
		}
		if in.Changed() {
			d.filter(true)
		}
		if d.query != "" {
			ui.ButtonBase(c).Center().Label("Clear search").Size(15, 15).Radius(8).Background(p.muted).Children(func() { icon(c, "cross", 11, p.surface) }).OnClick(func() { d.query = ""; d.filter(true) })
		}
	})
}

func (d *desktop) messageBox(c *ui.Context, msg string, warning bool, retry, dismiss func()) {
	p := d.palette
	bg, fg := p.dangerWash, p.red
	if warning {
		bg, fg = p.panel, p.secondary
	}
	row(c, 9).Background(bg).Radius(9).Padding(9, 12).Shrink(0).Children(func() {
		icon(c, "info", 17, fg)
		ui.Text(c, msg).Grow(1).FontSize(13).FixedLineHeight(18).TextColor(fg)
		if retry != nil {
			d.button(c, "Retry", "", "", small).OnClick(retry)
		}
		if dismiss != nil {
			d.button(c, "", "cross", "Dismiss", quiet|small).OnClick(dismiss)
		}
	})
}

func (d *desktop) loadIssue(c *ui.Context) {
	if d.loadError == "" {
		return
	}
	ui.Box(c).Margin(0, 22, 10).Children(func() {
		d.messageBox(c, d.loadError, false, func() {
			if d.tab == proxies {
				d.groupID = ""
			}
			d.reload()
		}, nil)
	})
}

func (d *desktop) empty(c *ui.Context, glyph, title, detail string, actions func()) {
	p := d.palette
	ui.Column(c).Grow(1).Center().Padding(36).Gap(10).Children(func() {
		if glyph == "" {
			d.mark(c, 92)
		} else {
			icon(c, glyph, 31, p.muted)
		}
		line(c, title, 22, 660, p.ink).LetterSpacing(-.45)
		if detail != "" {
			ui.Text(c, detail).MaxWidth(385).FontSize(14).TextAlign(ui.Center).FixedLineHeight(21).TextColor(p.secondary)
		}
		if actions != nil {
			ui.Box(c).PaddingTop(8).Children(actions)
		}
	})
}

func (d *desktop) panel(c *ui.Context, height float32, render func(int)) {
	d.list.RowHeight = height
	n := len(d.matches)
	surface(ui.Box(c), d.palette).Grow(1).MaxHeight(float32(n)*height+2).Margin(0, 22, 16).Clip().Children(func() {
		ui.List(c, &d.list, n, func(i int) { render(d.matches[i]) }).Fill()
	})
}

func (d *desktop) listRow(c *ui.Context, height float32) ui.Element {
	p := d.palette
	r := row(c, 0).Height(height).MarginX(12).PaddingX(5).Border(.5, p.hairline).BorderWidth(0, 0, .5, 0)
	if r.Hovered() {
		r.Background(p.panel)
	}
	return r
}
