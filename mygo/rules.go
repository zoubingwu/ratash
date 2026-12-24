package main

import (
	"strconv"

	"github.com/egoist/mygo/ui"
)

func (d *desktop) rulePage(c *ui.Context) {
	p := d.palette
	badge := ""
	if d.rules != nil {
		badge = strconv.Itoa(len(d.matches))
	}
	d.header(c, "Rules", badge, func() {
		d.search(c, "Search rules", 202)
	})
	line(c, "Rules from "+d.status.Profile.Value.Name, 13, 500, p.secondary).Margin(0, 24, 14)
	d.loadIssue(c)
	if d.rules == nil {
		return
	}
	if d.ruleMode == "global" || d.ruleMode == "direct" {
		d.empty(c, "rules", "Rules are inactive", "The current routing mode is "+d.ruleMode+".", nil)
		return
	}
	if len(d.matches) == 0 {
		title := "No rules"
		if d.query != "" {
			title = "No matching rules"
		}
		d.empty(c, "rules", title, "", nil)
	} else {
		d.panel(c, 54, func(i int) {
			r := d.rules[i]
			d.listRow(c, 54).Children(func() {
				line(c, strconv.Itoa(i+1), 12, 400, p.muted).Width(45).PaddingLeft(1)
				ui.Column(c).Grow(2).MinWidth(0).Gap(3).PaddingRight(12).Tooltip(r.Text).Children(func() {
					label := r.Value
					if r.Kind == "MATCH" {
						label = "All traffic"
					} else if label == "" {
						label = r.Kind
					}
					line(c, label, 14, 570, p.ink)
					line(c, r.Kind, 11, 400, p.muted)
				})
				color := p.secondary
				if r.Validation != "valid" {
					color = p.orange
				}
				line(c, displayName(r.Target), 13, 400, color).Grow(1).Tooltip(r.Target)
			})
		})
	}
}
