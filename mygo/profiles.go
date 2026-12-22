package main

import (
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/egoist/mygo/ui"
)

type sheet struct {
	title, op, draft, err string
	width                 float32
	profile               profile
	old, position         string
	count                 int
	key                   scope
	flow                  connection
	log                   logLine
}

func (d *desktop) dialog(c *ui.Context, s *sheet) {
	open := true
	p := d.palette
	panel := ui.DialogBase(c.Key(s.op), &open, func(back, panel ui.Element) {
		back.Background(ui.Hex("#0c0c1240"))
		panel.Column().Label(s.title).Width(s.width).MaxHeightPercent(94).Shadow(0, 14, 54, 0, ui.Hex("#07081540")).Border(.5, p.border).Radius(21).Padding(24).Gap(15).Background(p.background)
		line(c, s.title, 18, 650, p.ink)
		switch s.op {
		case "profile_add":
			d.addProfile(c, s)
		case "profile_remove":
			ui.Text(c, "Remove “"+s.profile.Name+"” and its saved node selections? Your local rules will be kept.").FontSize(14).FixedLineHeight(20).TextColor(p.secondary)
			d.actions(c, s, "Remove", false, true, func() { d.run(action{op: "profile_remove", profile: s.profile.ID}, func() { d.sheet = nil }) })
		case "connection", "log":
			d.detail(c, s)
		default:
			d.ruleEditor(c, s)
		}
	})
	if panel.Dismissed() && (!d.busy() || s.op == "connection" || s.op == "log") {
		d.sheet = nil
		c.Invalidate()
	}
}

func (d *desktop) field(c *ui.Context, label, value string, color ui.Color) {
	row(c, 18).AlignItems(ui.Start).Children(func() {
		line(c, label, 13, 400, d.palette.muted).Width(96).FixedLineHeight(18)
		ui.Text(c, value).FontSize(13).FixedLineHeight(18).Grow(1).TextColor(color).Selectable()
	})
}

func (d *desktop) input(c *ui.Context, label string, text *string) ui.Element {
	p := d.palette
	in := ui.TextInputBase(c.Key(label), text).Label(label).FontSize(13).Height(34).PaddingX(9).TextColor(p.ink).Background(p.panel).Radius(7).Border(1, p.border).FocusRing(false).Autocorrect(false).ReadOnly(d.busy())
	if in.Focused() {
		in.BorderColor(p.blue)
	}
	return in
}

func (d *desktop) actions(c *ui.Context, s *sheet, label string, blocked, destructive bool, save func()) {
	if s.err != "" {
		d.messageBox(c, s.err, false, nil, nil)
	}
	row(c, 9).Justify(ui.End).PaddingTop(6).Children(func() {
		d.button(c, "Cancel", "", "", off(d.busy())).OnClick(func() { d.sheet = nil })
		flags := primary | off(blocked || d.busy())
		if destructive {
			flags |= danger
		}
		d.button(c, label, "", "", flags).OnClick(func() {
			if !d.busy() && !blocked {
				s.err = ""
				save()
			}
		})
	})
}

func (d *desktop) openProfile() {
	d.sheet = &sheet{op: "profile_add", title: "Add subscription", width: 448}
}

func (d *desktop) addProfile(c *ui.Context, s *sheet) {
	first := d.needsSetup()
	connects := first || d.disconnected()
	save := func() {
		raw := strings.TrimSpace(s.draft)
		if raw == "" || d.busy() {
			return
		}
		u, err := url.Parse(raw)
		if err != nil || len(raw) > 8192 || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") || strings.IndexFunc(raw, unicode.IsSpace) >= 0 {
			s.err = "Enter a valid HTTP or HTTPS subscription URL."
			return
		}
		s.err = ""
		d.run(action{op: "profile_add", url: raw}, func() {
			d.sheet = nil
			if first {
				d.navigate(proxies)
			}
		})
	}
	d.input(c, "Subscription URL", &s.draft).Height(36).PaddingX(10).FontSize(14).Password().AutoFocus().Placeholder("Subscription URL").OnSubmit(save)
	label := "Add profile"
	if connects {
		text := "Ratash will connect using your saved profile before adding this subscription."
		if first {
			text = "Adding this subscription connects Ratash and routes system traffic and DNS through its rules."
		}
		ui.Text(c, text).TextColor(d.palette.secondary).FontSize(13).FixedLineHeight(19)
		label = "Add and connect"
	}
	if d.busy() {
		label = "Validating…"
	}
	d.actions(c, s, label, strings.TrimSpace(s.draft) == "", false, save)
}

func (d *desktop) welcome(c *ui.Context) {
	if d.tab == profiles {
		d.header(c, "Profiles", "", nil)
	}
	title, detail := "Disconnected", "Connect to manage your saved profiles."
	if d.needsSetup() {
		title, detail = "Add your first subscription", "Import a Clash subscription to connect with Ratash."
	}
	d.empty(c, "", title, detail, func() { d.button(c, "Add subscription", "plus", "", primary).OnClick(d.openProfile) })
}

func (d *desktop) profilePage(c *ui.Context) {
	p := d.palette
	badge := ""
	if d.profiles != nil {
		badge = strconv.Itoa(len(d.profiles))
	}
	d.header(c, "Profiles", badge, func() { d.button(c, "Add profile", "plus", "", primary|off(d.busy())).OnClick(d.openProfile) })
	d.loadIssue(c)
	ui.List(c, &d.list, len(d.profiles), func(i int) {
		item := d.profiles[i]
		surface(ui.Column(c), p).Gap(6).Padding(13, 16).Margin(2, 4, 8).Children(func() {
			row(c, 10).Children(func() {
				ui.Box(c).Size(33, 33).Radius(10).Center().Background(p.wash).Children(func() { icon(c, "profiles", 19, p.blue) })
				line(c, item.Name, 16, 610, p.ink).Shrink(1)
				spacer(c)
				if item.Active {
					row(c, 4).Radius(12).PaddingX(10).Height(24).Background(tint(p.fast, 24)).Children(func() { icon(c, "check", 13, p.green); line(c, "Active", 12, 600, p.green) })
				} else {
					d.button(c, "Activate", "", "", small|off(d.busy())).OnClick(func() { d.run(action{op: "profile_use", profile: item.ID}, nil) })
				}
				hint := "Refresh " + item.Name
				if d.pending.op == "profile_refresh" && d.pending.profile == item.ID {
					hint = "Refreshing…"
				}
				d.button(c, "", "refresh", hint, quiet|small|off(d.busy())).OnClick(func() { d.run(action{op: "profile_refresh", profile: item.ID}, nil) })
				if !item.Active {
					d.button(c, "", "trash", "Remove "+item.Name, quiet|small|off(d.busy())).OnClick(func() { d.sheet = &sheet{op: "profile_remove", profile: item, title: "Remove profile?", width: 448} })
				}
			})
			line(c, item.URL, 13, 400, p.secondary).MarginLeft(43)
			d.profileUsage(c, item)
			line(c, "Updated "+date(item.Updated)+"    ·    Next refresh "+date(item.Next), 12, 400, p.muted).MarginLeft(43)
			if item.LastError != nil {
				d.messageBox(c, item.LastError.Message, false, nil, nil)
			}
		})
	}).Grow(1).MarginX(18)
}

func (d *desktop) profileUsage(c *ui.Context, item profile) {
	if item.Total == 0 && item.Expires == 0 {
		return
	}
	p := d.palette
	color := p.blue
	var percent float32
	showBar := item.Total > 0 && item.Remaining != nil
	row(c, 8).MarginLeft(43).Children(func() {
		if showBar {
			percent = 100 * float32(*item.Remaining) / float32(item.Total)
			if percent < 10 {
				color = p.red
			} else if percent < 20 {
				color = p.orange
			}
			line(c, bytesText(*item.Remaining)+" left of "+bytesText(item.Total), 13, 550, p.ink)
		} else if item.Total > 0 {
			line(c, bytesText(item.Total)+" total", 13, 550, p.ink)
		}
		if item.Expires > 0 {
			expires := time.UnixMilli(item.Expires)
			label, fg := "Expires ", p.secondary
			if expires.Before(time.Now()) {
				label, fg = "Expired ", p.red
			}
			if item.Total > 0 {
				spacer(c)
			}
			line(c, label+expires.Format("Jan 2, 2006"), 13, 400, fg)
		}
	})
	if showBar {
		ui.Box(c).MarginLeft(43).Height(4).Radius(2).Background(p.track).Children(func() {
			ui.Box(c).WidthPercent(percent).Height(4).Radius(2).Background(color)
		})
	}
}
