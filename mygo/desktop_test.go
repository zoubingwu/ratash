package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

func testDesktop() *desktop {
	d := &desktop{viewState: newView(), link: "live", saved: true, prefs: defaults(), art: loadArt()}
	d.status.at = 1
	d.status.Profile.Value = identity{"work", "Work"}
	d.status.Generation.Value = 7
	return d
}

func TestFirstProfileRequiresConsent(t *testing.T) {
	d := testDesktop()
	d.status, d.link, d.saved = status{}, "offline", false
	view := ui.NewTester(d.view, 796, 550)
	if control, ok := view.Access("Connect Ratash"); !ok || !control.Disabled {
		t.Fatal("connect enabled without a Profile")
	}
	if err := view.Click("Add subscription"); err != nil {
		t.Fatal(err)
	}
	if control, ok := view.Access("Add and connect"); !ok || !control.Disabled {
		t.Fatal("empty subscription enabled")
	}
	view.Type("file:///profile")
	if err := view.Click("Add and connect"); err != nil {
		t.Fatal(err)
	}
	if !view.HasText("Enter a valid HTTP or HTTPS subscription URL.") || d.pending.op != "" {
		t.Fatal("invalid URL left the editor")
	}
	view.Key(0, ui.KeyEscape)
	if d.sheet != nil {
		t.Fatal("editor remained open after Escape")
	}
}

func TestVirtualGridAndOfflineSelection(t *testing.T) {
	d := testDesktop()
	c := &catalog{owner: d.status.key(), group: group{ID: "primary", Name: "Primary", Selectable: true}, nodes: make([]node, 10000)}
	for i := range c.nodes {
		name := fmt.Sprintf("Tokyo %04d", i)
		c.nodes[i] = node{ID: name, Name: name, Member: "node", Availability: "available", Kind: "Trojan"}
	}
	c.selected = &c.nodes[0]
	d.status, d.link = status{}, "stopped"
	d.setCatalog(c)
	view := ui.NewTester(d.view, 980, 748)
	if !view.HasText("Tokyo 0000") || view.HasText("Tokyo 9999") || len(view.Texts()) > 400 {
		t.Fatal("expected only visible nodes at launch")
	}
	view.SetSize(796, 550)
	view.Key(0, ui.KeyEnd)
	if !view.HasText("Tokyo 9999") {
		t.Fatalf("missing last node after End at %d", d.cursor)
	}
	view.Key(0, ui.KeyEnter)
	if d.draft == nil || d.draft.node.ID != "Tokyo 9999" || c.selected.ID != "Tokyo 0000" {
		t.Fatal("keyboard changed the confirmed selection")
	}
	view.Key(0, ui.KeyHome)
	view.SetSize(1120, 660)
	view.Key(0, ui.KeyDown)
	view.Key(0, ui.KeyRight)
	view.Key(0, ui.KeyEnter)
	if d.draft == nil || d.draft.node.ID != "Tokyo 0006" {
		t.Fatal("arrows ignored the resized grid")
	}
	if err := view.Click("Tokyo 0001"); err != nil {
		t.Fatal(err)
	}
	if d.draft == nil || d.draft.node.ID != "Tokyo 0001" || d.draft.scope != c.owner {
		t.Fatal("pointer did not replace the pending selection")
	}
	d.onConnect = d.draft
	d.clearWindow()
	if d.catalog != nil || d.draft != nil || d.onConnect != nil || len(d.indices) != 0 {
		t.Fatal("a closed window retained a draft")
	}
}

func TestFilteredRulePositionAndSource(t *testing.T) {
	d := testDesktop()
	d.tab = rules
	d.rules = make([]rule, 20000)
	for i := range d.rules {
		value := fmt.Sprintf("site-%d.example", i)
		text := "DOMAIN," + value + ",Primary"
		d.rules[i] = rule{Index: i, Text: text, Kind: "DOMAIN", Value: value, Target: "Primary", Validation: "valid", search: strings.ToLower(text)}
	}
	d.filter(true)
	view := ui.NewTester(d.view, 980, 748)
	if err := view.Click("Search rules"); err != nil {
		t.Fatal(err)
	}
	view.Type("SITE-19999")
	if len(d.matches) != 1 || !view.HasText("site-19999.example") {
		t.Fatalf("unexpected matches: %d", len(d.matches))
	}
	if !view.HasText("20000") || !view.HasText("Rules from Work") || view.HasText("Insert rule") {
		t.Fatal(view.Texts())
	}

}

func TestStatusDeltaAndRecovery(t *testing.T) {
	var stream subscription
	var f streamFrame
	f.Item.Kind, f.Item.Sequence, f.Item.Timestamp = "snapshot", 1, 1
	f.Item.Snapshot = json.RawMessage(`{"supervisor":{"lifecycle":"ready","started_at_unix_ms":1},"core":{"lifecycle":"ready"},"tun":{"effective":true},"active_profile":{"id":"p"},"runtime_generation":3,"selected_node":{"id":"n"},"connections":[{"host":"before","destination_ip":"192.0.2.1"}]}`)
	first, err := stream.merge(f)
	if err != nil {
		t.Fatal(err)
	}
	f.Item.Kind, f.Item.Sequence = "event", 2
	f.Item.Event = json.RawMessage(`{"selected_node":null,"connections":[{"host":null,"destination_ip":"192.0.2.2"}]}`)
	next, err := stream.merge(f)
	if err != nil || next.key() != first.key() || next.Node.Value.ID != "" || next.Connections[0].destination != "192.0.2.2" {
		t.Fatal("failed to distinguish omitted and null fields", err)
	}
	if _, err := stream.merge(f); err == nil {
		t.Fatal("replayed a sequence")
	}
	f.Item.Sequence, f.Item.Event = 3, json.RawMessage(`{}`)
	same, err := stream.merge(f)
	if err != nil || len(same.Connections) != 1 || &same.Connections[0] != &next.Connections[0] || first.Connections[0].destination != "before" {
		t.Fatal("omitted list rebuilt or overwrote a displayed connection")
	}
	f.Item.Sequence, f.Item.Event = 4, json.RawMessage(`{"connections":[]}`)
	empty, err := stream.merge(f)
	if err != nil || cap(empty.Connections) != 0 {
		t.Fatal("empty list retained the previous connections")
	}
	d := testDesktop()
	d.receive(update{status: first})
	d.receive(update{err: errContact})
	if d.link != "stale" || !d.status.online() {
		t.Fatal("an interruption cleared the last confirmed view")
	}
	d.onConnect = &choice{scope: first.key(), node: node{ID: "pending"}}
	next.Generation.Value++
	d.receive(update{status: next})
	if d.message == "" || d.onConnect != nil {
		t.Fatal("accepted a draft for the wrong generation")
	}
}

func TestIPv6ConnectionDetails(t *testing.T) {
	d := testDesktop()
	d.status.Core.Lifecycle, d.status.Tun.Effective, d.status.Streams.Connections = "ready", true, "healthy"
	d.tab = connections
	peer := flow{IP: "fd7a:115c:a1e0::9", HostSource: "ip_only", TailscaleName: "nas.team.ts.net", Process: "ssh", Network: "tcp", Port: "22", Rule: "Match"}
	d.flows = []connection{peer.project(), flow{IP: "2001:db8::9", Process: "Safari"}.project()}
	d.status.Count = len(d.flows)
	d.filter(true)
	view := ui.NewTester(d.view, 796, 550)
	if !view.HasText("TCP 22  ·  Match") || !view.HasText("Safari  ·  2001:db8::9") {
		t.Fatal(view.Texts())
	}
	for _, query := range []string{"nas.team", "SSH", peer.IP} {
		if err := view.Click("Search connections"); err != nil {
			t.Fatal(err)
		}
		view.Type(query)
		if len(d.matches) != 1 || !view.HasText(peer.TailscaleName) {
			t.Fatalf("failed to match %s", query)
		}
		if query != peer.IP {
			if err := view.Click("Clear search"); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := view.Click(peer.TailscaleName); err != nil {
		t.Fatal(err)
	}
	view.Advance(time.Second)
	if d.sheet.flow.destination != peer.IP || !view.HasText("[fd7a:115c:a1e0::9]:22") || !view.HasText("Copy IP") {
		t.Fatal(view.Texts())
	}
	d.minimize()
	if d.flows != nil || d.matches != nil || d.sheet.flow.destination != peer.IP {
		t.Fatal("minimize should retain only the open connection detail")
	}
}

type testMeter struct {
	meterView
	samples history
}

func (m *testMeter) show(bool, bool)                        {}
func (m *testMeter) place(int, ui.Rect, ui.Color, ui.Color) {}
func (m *testMeter) post(_ status, _ int64, h *history)     { m.samples = *h }

func TestSidebarReadingsYieldToPollingAndStatusChanges(t *testing.T) {
	d := testDesktop()
	m := &testMeter{}
	d.meter.native = m
	d.elapsedTimer = time.NewTimer(time.Hour)
	defer d.elapsedTimer.Stop()
	d.status.Core.Lifecycle, d.status.Tun.Effective = "ready", true
	d.status.Traffic.State, d.status.Streams.Traffic = "fresh", "healthy"
	d.nextRead = time.Now().Add(time.Minute)
	d.prepareMeter()
	s := d.status
	for i := 1; i <= 50; i++ {
		s.at++
		s.Count, s.Traffic.Down = i*25, uint64(i)
		if !d.meter.publish(t.Context(), s, nil) {
			t.Fatal("ordinary tick requested a full window frame")
		}
	}
	if m.samples[0].Down != 6 || m.samples[44].Down != 50 {
		t.Fatal("meter lost or reordered the last 45 samples")
	}
	changed := s
	changed.Generation.Value++
	if d.meter.publish(t.Context(), changed, nil) {
		t.Fatal("new generation bypassed the foreground")
	}
	d.nextRead = time.Now().Add(-time.Second)
	d.prepareMeter()
	if d.status.Count != 1250 || d.history != m.samples || d.meter.publish(t.Context(), s, nil) {
		t.Fatal("the next catalog poll did not see the latest reading")
	}
	d.nextRead = time.Now().Add(time.Minute)
	d.prepareMeter()
	d.clearWindow()
	if d.meter.publish(t.Context(), s, nil) || d.history != (history{}) {
		t.Fatal("a closed window kept its meter")
	}
}

func TestProxyPageReuseChecksCorrelationAndLatency(t *testing.T) {
	frame := func(id, delay int) []byte {
		return fmt.Appendf(nil, `{"protocol_version":1,"request_id":%d,"data":{"output":"proxy_page","data":{"snapshot_id":7,"group":{"id":"primary"},"nodes":[{"delay_ms":%d}]}}}`, id, delay)
	}
	old, err := decodeProxyPage(frame(9, 23), header{1, 9}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	same, err := decodeProxyPage(frame(10, 23), header{1, 10}, old, nil)
	if err != nil || same != old {
		t.Fatal("unchanged page was decoded again")
	}
	if _, err := decodeProxyPage(frame(9, 23), header{1, 11}, old, nil); err != errReply {
		t.Fatal("uncorrelated page accepted")
	}
	rows := make([]node, 129)
	next, err := decodeProxyPage(frame(12, 45), header{1, 12}, old, pageSpace(rows, 128))
	if err != nil || next == old || rows[128].Delay == nil || *rows[128].Delay != 45 || *old.Nodes[0].Delay != 23 {
		t.Fatal("snapshot reuse lost a latency update")
	}
}

func TestReconnectCanBeCancelled(t *testing.T) {
	d := testDesktop()
	d.receive(update{err: errContact, stopped: true, desired: true})
	view := ui.NewTester(d.view, 796, 550)
	if sw, ok := view.Access("Disconnect Ratash"); !ok || sw.Disabled || !view.HasText("Reconnecting…") {
		t.Fatal("retry must offer Disconnect")
	}
	d.receive(update{err: errContact, stopped: true})
	if d.reconnecting() || d.label() != "Disconnected" {
		t.Fatal("stop left retry enabled")
	}
}

func TestGroupMenuSeparatesSourcesAndResolvesNestedSelections(t *testing.T) {
	d := testDesktop()
	a := "67e55044-10b1-426f-9247-bb680e5fe0c8::"
	b := "7c9e6679-7425-40de-944b-e07fc1f90ae7::"
	groups := []group{
		{ID: "a", Name: a + "Manual", Source: "First", Current: a + "Auto"},
		{ID: "auto", Name: a + "Auto", Source: "First", Current: a + "Tokyo"},
		{ID: "b", Name: b + "Manual", Source: "Second", Current: b + "Paris"},
	}
	d.setCatalog(&catalog{owner: d.status.key(), group: groups[0], groups: groups})
	view := ui.NewTester(d.view, 980, 748)
	if err := view.Click("Manual"); err != nil {
		t.Fatal(err)
	}
	view.Advance(250 * time.Millisecond)
	if got := view.Menu(); strings.Join(got, "/") != "First/Manual/Auto/-/Second/Manual" || !view.HasText("Tokyo") || !view.HasText("Paris") {
		t.Fatal(got, view.Texts())
	}
}
