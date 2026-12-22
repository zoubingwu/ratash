package main

import "time"

func (d *desktop) run(a action, done func()) {
	if d.client == nil || d.pending.op != "" || d.upgrade.phase == "installing" || (a.op != "stop" && d.busy()) {
		return
	}
	modal := d.sheet
	fail := func(msg string) {
		if modal != nil && d.sheet == modal {
			modal.err = msg
		} else {
			d.message = msg
		}
	}
	first := a.op == "profile_add" && d.disconnected()
	if !d.connected() && !first && a.op != "start" && a.op != "stop" {
		fail("Wait for the Supervisor to reconnect.")
		return
	}
	if a.generation != 0 && d.status.Generation.Value != a.generation {
		fail("The configuration changed. Close this editor and reopen the rule.")
		return
	}
	d.pauseMeter()
	window := d.win
	var draft *choice
	if a.op == "start" && d.browsing() {
		draft = d.draft
	}
	d.pending, d.message = a, ""
	d.pending.url = ""
	d.syncTray()
	go func() {
		var err error
		if first {
			err = d.client.run(d.ctx, action{op: "start"})
		}
		if err == nil {
			err = d.client.run(d.ctx, a)
		}
		d.update(func() {
			d.pending = action{}
			defer d.syncTray()
			if first {
				d.watch()
			}
			if err != nil {
				fail(err.Error())
				if d.connected() {
					d.reload()
				}
				return
			}
			switch a.op {
			case "start", "stop", "restart":
				d.cancelRead()
				if d.win == window {
					d.onConnect = draft
				}
				d.status = status{}
				d.history = history{}
				d.link, d.connectError = "connecting", ""
				if a.op == "stop" {
					d.link, d.desired = "stopped", false
				} else {
					d.clearData()
				}
				d.watch()
			case "rule_add", "rule_replace", "rule_remove":
				// Wait for status to publish the new Runtime Generation.
			case "delay_probe":
				if d.connected() && !d.pushNodes {
					d.reload()
				}
			default:
				if d.connected() {
					d.reload()
				}
			}
			if done != nil && (modal == nil || d.sheet == modal) {
				done()
			}
		})
	}()
}

func (d *desktop) selectNode(g group, n node, generation uint64) {
	key := d.status.key()
	entry := recent{favorite{key.profile, g.ID, n.ID}, g.Name, n.Name}
	d.run(action{op: "proxy_select", generation: generation, group: g.ID, node: n.ID}, func() {
		d.remember(entry)
		if c := d.catalog; c != nil && c.owner == key && c.group.ID == g.ID {
			for i := range c.nodes {
				if c.nodes[i].ID == n.ID {
					pending := *c
					pending.selected, pending.pages = &c.nodes[i], nil
					d.catalog = &pending
					break
				}
			}
			d.loadScene()
		}
	})
}

func (d *desktop) choose(n node) {
	c := d.catalog
	if c == nil || d.busy() || d.loadError != "" || n.issue() != "" {
		return
	}
	if n.opensGroup() {
		if !d.browsing() {
			for _, g := range c.groups {
				if n.Name == g.Name {
					d.showGroup(g.ID, false)
					break
				}
			}
		}
		return
	}
	if !c.group.Selectable || n.ID == "" || d.selected(n) {
		return
	}
	if d.browsing() {
		if c.selected != nil && n.ID == c.selected.ID {
			d.draft = nil
		} else {
			d.draft = &choice{c.owner, c.group, n}
		}
		d.loadScene()
	} else {
		d.selectNode(c.group, n, c.owner.generation)
	}
}

func (d *desktop) showGroup(id string, fav bool) {
	d.favoritesOnly = fav
	if d.catalog != nil && d.catalog.group.ID == id {
		d.sortNodes(true)
		return
	}
	if d.browsing() {
		return
	}
	d.catalog, d.indices, d.cursor, d.groupID = nil, nil, -1, id
	d.list.ScrollTo(0, 0)
	d.reload()
}

func (d *desktop) picked() *node {
	if d.browsing() && d.draft != nil {
		return &d.draft.node
	}
	if d.catalog != nil {
		return d.catalog.selected
	}
	return nil
}

func (d *desktop) selected(n node) bool {
	if p := d.picked(); p != nil && p.ID != "" && n.ID != "" {
		return p.ID == n.ID
	}
	return n.Selected
}

func (d *desktop) probe(id string) {
	if !d.status.online() || d.catalog == nil || d.busy() || d.loadError != "" {
		return
	}
	if !d.pushNodes {
		d.pollUntil = time.Now().Add(12 * time.Second)
	}
	d.run(action{op: "delay_probe", generation: d.catalog.owner.generation, node: id}, nil)
}
