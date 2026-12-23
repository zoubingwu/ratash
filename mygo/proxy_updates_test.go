package main

import (
	"strconv"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func TestNodeChangesDuringAndAfterPaging(t *testing.T) {
	d := testDesktop()
	d.pushNodes, d.order = true, "Latency"
	a, b := 72, 95
	tokyo := node{ID: "tokyo", Member: "node", Delay: &a, Availability: "available"}
	c := &catalog{owner: d.status.key(), snapshot: 42, nodes: []node{
		tokyo, {ID: "osaka", Member: "node", Delay: &b, Availability: "available"}, tokyo,
		{ID: "tokyo", Member: "ambiguous"},
	}}
	c.selected = &c.nodes[0]
	reading := nodeReading{ID: "tokyo", Delay: &a, Tested: 5, Freshness: "fresh", Probe: "in_flight"}
	batch := &proxyUpdate{Snapshot: 42, Generation: 6, Nodes: []nodeReading{reading}}
	d.read = func() {}
	d.updateNodes(batch)
	batch.Nodes[0].Probe = "succeeded"
	d.updateNodes(batch)
	p := d.pendingNodes
	d.cancelRead()
	if len(p.byID) != 1 || p.matches(&catalog{snapshot: 43}) || !p.matches(c) || !p.apply(c) {
		t.Fatal("lost a reading or accepted it for a different baseline")
	}
	d.setCatalog(c)
	d.cursor = 0
	if !d.nextRead.IsZero() || c.selected.Probe != "succeeded" || c.nodes[2].Probe != "succeeded" || c.nodes[3].Probe != "" {
		t.Fatal("expected both occurrences of the Node to change without a poll")
	}
	batch.Nodes[0] = nodeReading{ID: "tokyo", Tested: 8, Freshness: "unavailable", Probe: "failed"}
	d.receive(update{status: d.status, changes: batch})
	if c.selected.Delay != nil || c.nodes[2].Delay != nil || c.nodes[1].Delay != &b ||
		d.cursor != 1 || d.indices[d.cursor] != 0 || d.indices[0] != 1 {
		t.Fatal("a failed probe must clear the delay and retain focus through a reorder")
	}
	if p.matches(&catalog{snapshot: 42, probeGeneration: 7}) {
		t.Fatal("accepted a reading from a different Probe Generation")
	}
	d.receive(update{err: errContact})
	if !d.awaitingNodes || d.catalog != c {
		t.Fatal("a stream gap must preserve the last view and require a fresh baseline")
	}
	d.receive(update{initial: true, status: d.status})
	d.scheduleNodes(c)
	if d.pushNodes || d.awaitingNodes || !d.nextRead.After(time.Now()) {
		t.Fatal("a legacy Supervisor must retain polling")
	}
}

func TestOffscreenReadingsReachTheGridBeforeScrolling(t *testing.T) {
	d := testDesktop()
	d.pushNodes = true
	d.status.Core.Lifecycle, d.status.Tun.Effective = "ready", true
	c := &catalog{owner: d.status.key(), snapshot: 42, nodes: make([]node, 10000)}
	for i := range c.nodes {
		id := strconv.Itoa(i)
		c.nodes[i] = node{ID: id, Name: "Tokyo " + id, Member: "node", Availability: "available"}
	}
	c.nodes[1] = node{ID: "auto", Member: "group", Target: &urlTestTarget{nodeReading: nodeReading{ID: "8000"}}}
	c.nodes[6000] = node{ID: "selected", Member: "group", Target: &urlTestTarget{nodeReading: nodeReading{ID: "9000"}}}
	c.selected = &c.nodes[6000]
	d.setCatalog(c)
	view := ui.NewTester(d.view, 980, 748)
	d.meter.native = &testMeter{}
	d.elapsedTimer = time.NewTimer(time.Hour)
	defer d.elapsedTimer.Stop()
	d.prepareMeter()
	delay := 999
	p := &proxyUpdate{Snapshot: 42, Generation: 3, Nodes: []nodeReading{
		{ID: "9999", Delay: &delay, Tested: 1, Freshness: "fresh", Probe: "succeeded"},
	}}
	if !d.meter.publish(t.Context(), d.status, p) || c.nodes[9999].Delay != nil {
		t.Fatal("an offscreen reading touched the foreground")
	}
	for _, id := range []string{"0", "8000", "9000"} {
		p.Nodes[0].ID = id
		if d.meter.publish(t.Context(), d.status, p) {
			t.Fatal("a visible reading bypassed the foreground", id)
		}
	}
	view.Key(0, ui.KeyEnd)
	if !view.HasText("Tokyo 9999") || c.nodes[9999].Delay != &delay || len(d.meter.pending.byID) != 0 {
		t.Fatal("the last row did not receive its reading")
	}
}

func TestURLTestFollowsTargetOutsideGroup(t *testing.T) {
	frame := []byte(`{"protocol_version":1,"request_id":1,"data":{"output":"proxy_page","data":{"group":{"id":"primary"},"nodes":[{"id":"auto","member_kind":"group","url_test_target":{"id":"tokyo","name":"Tokyo","delay_ms":45,"freshness":"fresh","probe_status":"succeeded"}}]}}}`)
	page, err := decodeProxyPage(frame, header{1, 1}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	c := &catalog{nodes: page.Nodes}
	n := &c.nodes[0]
	if n.ID != "auto" || n.canTest() || n.Delay == nil || *n.Delay != 45 || n.Target.Name != "Tokyo" {
		t.Fatal(n)
	}
	p := pendingReadings{generation: 1, byID: map[string]nodeReading{"tokyo": {Probe: "failed", Freshness: "unavailable"}}}
	if !p.apply(c) || n.Delay != nil || n.ID != "auto" {
		t.Fatal(n)
	}
}
