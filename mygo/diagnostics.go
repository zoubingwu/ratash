package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
)

var levels = []string{"All levels", "Debug", "Info", "Warn", "Error"}

func (d *desktop) copy(c *ui.Context, label string, blocked bool, value func() string) {
	glyph := "copy"
	if d.copied != "" && c.Now().Before(d.copyUntil) {
		label = d.copied
		if label == "Copied" {
			glyph = "check"
		}
		c.After(d.copyUntil.Sub(c.Now()))
	}
	d.button(c, label, glyph, "", off(blocked)).OnClick(func() {
		c.WriteClipboardThen(value(), func(err error) {
			d.copied = "Copied"
			if err != nil {
				d.copied = "Copy failed"
			}
			d.copyUntil = time.Now().Add(1500 * time.Millisecond)
			c.Invalidate()
		})
	})
}

func (d *desktop) warning(c *ui.Context, msg string, dismiss func()) {
	if msg != "" {
		ui.Box(c).Margin(0, 25, 10).Children(func() { d.messageBox(c, msg, true, nil, dismiss) })
	}
}

func (d *desktop) connectionPage(c *ui.Context) {
	p := d.palette
	d.header(c, "Connections", "", func() { d.search(c, "Search connections", 246) })
	if d.status.Streams.Connections != "healthy" {
		d.warning(c, "Connection data is not live.", nil)
	}
	if len(d.matches) > 0 {
		d.panel(c, 56, func(i int) {
			f := d.flows[i]
			name := fallback(f.title, fallback(f.address, "Unknown"))
			d.listRow(c, 56).Role(ui.RoleButton).Focusable().Label(name).OnClick(func() { d.sheet = &sheet{op: "connection", title: "Connection snapshot", width: 490, flow: f} }).Children(func() {
				ui.Column(c).Grow(1).Gap(4).PaddingRight(12).MinWidth(0).Children(func() {
					line(c, name, 14, 560, p.ink)
					info := f.network
					if f.ipOnly && f.port != "" {
						info += " " + f.port
					}
					if f.rule != "" {
						info += "  ·  " + f.rule
					}
					if f.chain != "" {
						info += "  ·  " + f.chain
					}
					line(c, info, 12, 400, p.muted)
				})
				for _, down := range []bool{true, false} {
					row(c, 4).Width(99).Children(func() {
						value := f.upload
						if down {
							icon(c, "download", 14, p.primary)
							value = f.download
						} else {
							icon(c, "upload", 14, p.cyan)
						}
						line(c, bytesText(value), 12, 400, p.secondary)
					})
				}
				icon(c, "next", 14, p.muted)
			})
		})
	} else if strings.TrimSpace(d.query) != "" {
		d.empty(c, "connections", "No matching connections", "", nil)
	} else if d.status.Count == 0 {
		d.empty(c, "connections", "No active connections", "", nil)
	}
	if d.status.Count > len(d.flows) {
		msg := fmt.Sprintf("Showing %d of %d connections.", len(d.flows), d.status.Count)
		line(c, msg, 12, 400, p.muted).Padding(16)
	}
}

func fallback(s, alt string) string {
	if s != "" {
		return s
	}
	return alt
}

func (p *palette) level(level string) ui.Color {
	switch level {
	case "error":
		return p.red
	case "warn":
		return p.orange
	case "info":
		return p.blue
	}
	return p.muted
}

func (l logLine) text() string {
	return date(l.Time) + "  " + strings.ToUpper(l.Level) + "  " + l.Source + "  " + l.Message
}

func (d *desktop) logPage(c *ui.Context) {
	p := d.palette
	d.header(c, "Logs", "", func() {
		d.search(c, "Search logs", 182)
		d.button(c, levels[d.level], "down", "", 0).Menu(func(m *ui.Menu) {
			for i, name := range levels {
				if m.Item(name).Checked(i == d.level).Chosen() {
					d.level = i
					d.filter(true)
				}
			}
		})
		label, glyph := "Pause", "pause"
		if d.paused {
			label, glyph = "Resume", "play"
		}
		d.button(c, label, glyph, "", 0).OnClick(func() {
			d.paused = !d.paused
			if d.paused {
				d.cancelRead()
			} else {
				d.load()
			}
		})
		d.copy(c, "Copy", len(d.matches) == 0, func() string {
			var b strings.Builder
			for j, i := range d.matches {
				if j != 0 {
					b.WriteByte('\n')
				}
				b.WriteString(d.entries[i].text())
			}
			return b.String()
		})
	})
	var dismiss func()
	if d.gap != "" {
		dismiss = func() { d.gap = "" }
	}
	msg := fallback(d.loadError, d.gap)
	if msg == "" && d.status.Streams.Logs != "healthy" {
		msg = "The Core log stream is not live."
	}
	d.warning(c, msg, dismiss)
	if len(d.matches) > 0 {
		d.panel(c, 40, func(i int) {
			l := d.entries[i]
			d.listRow(c, 40).Role(ui.RoleButton).Label(l.Message).OnClick(func() { d.sheet = &sheet{op: "log", title: "Log entry", width: 516, log: l} }).Children(func() {
				line(c, time.UnixMilli(l.Time).Format("15:04:05"), 12, 400, p.muted).Width(85)
				line(c, strings.ToUpper(l.Level), 11, 650, p.level(l.Level)).Width(63)
				line(c, l.Message, 12, 400, p.ink).Font("Menlo").Grow(1)
			})
		})
	} else if d.entries != nil {
		label := "No log entries"
		if len(d.entries) > 0 {
			label = "No matching entries"
		}
		d.empty(c, "logs", label, "", nil)
	}
}

func (d *desktop) detail(c *ui.Context, s *sheet) {
	p := d.palette
	label := "Copy"
	value := s.log.text
	if s.op == "log" {
		l := s.log
		d.field(c, "Time", date(l.Time), p.ink)
		d.field(c, "Source", l.Source, p.ink)
		d.field(c, "Level", strings.ToUpper(l.Level), p.level(l.Level))
		ui.Scroll(c).MaxHeight(225).Children(func() {
			ui.Text(c, l.Message).Font("Menlo").FontSize(12).FixedLineHeight(19).TextColor(p.ink).Selectable()
		})
	} else {
		f := s.flow
		label = "Copy destination"
		if f.ipOnly {
			label = "Copy IP"
		}
		value = func() string { return f.destination }
		ui.Scroll(c).MaxHeight(320).Gap(15).Children(func() {
			if !f.ipOnly {
				d.field(c, "Destination", f.destination, p.ink)
			} else if f.tailscaleName != "" {
				d.field(c, "Destination", f.tailscaleName, p.ink)
			}
			d.field(c, "Address", f.address, p.ink)
			if f.source != "" {
				d.field(c, "Name source", f.source, p.ink)
			}
			if !f.ipOnly && f.tailscaleName != "" {
				d.field(c, "Tailscale", f.tailscaleName, p.ink)
			}
			if f.process != "" {
				d.field(c, "Process", f.process, p.ink)
			}
			if f.sniffedHost != "" {
				d.field(c, "Sniffed host", f.sniffedHost, p.ink)
			}
			d.field(c, "Network", f.network, p.ink)
			d.field(c, "Matched rule", fallback(f.rule, "—"), p.ink)
			d.field(c, "Proxy chain", fallback(f.chain, "—"), p.ink)
			d.field(c, "Transferred", bytesText(f.download)+" down, "+bytesText(f.upload)+" up", p.ink)
		})
	}
	row(c, 8).Justify(ui.End).Children(func() {
		d.copy(c, label, s.op == "connection" && s.flow.destination == "", value)
		d.button(c, "Done", "", "", primary).OnClick(func() { d.sheet = nil })
	})
}
