package main

import (
	"context"
	"time"

	"github.com/egoist/mygo/ui"
)

type configurationView struct {
	Generation uint64 `json:"runtime_generation"`
	Base       identity
	Sections   []configurationSection
}

type configurationSection struct {
	Title string
	Rows  []setting
}

type setting struct{ Label, Value string }

func (cl *client) configuration(ctx context.Context, generation uint64) (*configurationView, error) {
	var buf []byte
	out, err := call[output[configurationView]](ctx, cl, "config_show", fields{}, 15*time.Second, &buf)
	if err != nil {
		return nil, err
	}
	if out.Output != "configuration" || out.Data == nil || out.Data.Generation != generation {
		return nil, errReply
	}
	return out.Data, nil
}

func (d *desktop) configurationPage(c *ui.Context) {
	p := d.palette
	d.header(c, "Configuration", "", nil)
	d.loadIssue(c)
	cfg := d.configuration
	if cfg == nil {
		return
	}
	ui.Scroll(c).Grow(1).Padding(0, 22, 24).Children(func() {
		for i, section := range cfg.Sections {
			row(c, 8).Margin(3, 3, 9).Children(func() {
				line(c, section.Title, 16, 610, p.ink)
				if i == 0 {
					spacer(c)
					line(c, "Base · "+cfg.Base.Name, 13, 480, p.secondary).Shrink(1)
				}
			})
			surface(ui.Column(c), p).MarginBottom(20).PaddingX(16).Children(func() {
				for j, item := range section.Rows {
					r := row(c, 16).MinHeight(40).PaddingY(9)
					if j > 0 {
						r.Border(.5, p.line).BorderWidth(.5, 0, 0, 0)
					}
					r.Children(func() {
						line(c, item.Label, 14, 420, p.ink)
						spacer(c)
						ui.Text(c, item.Value).FontSize(13.5).FixedLineHeight(19).TextColor(p.secondary).Shrink(1).Selectable()
					})
				}
			})
		}
	})
}
