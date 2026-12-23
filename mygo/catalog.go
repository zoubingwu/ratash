package main

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"
)

type group struct {
	ID, Name   string
	Kind       string `json:"proxy_type"`
	Selectable bool
	Selected   *identity `json:"selected_node"`
}

type urlTestTarget struct {
	nodeReading
	Name string
}

type node struct {
	Target   *urlTestTarget `json:"url_test_target"`
	ID, Name string
	Member   string `json:"member_kind"`
	Source   struct {
		Provider string `json:"provider_name"`
	}
	Kind         string `json:"proxy_type"`
	Availability string
	Selected     bool
	Delay        *int  `json:"delay_ms"`
	Tested       int64 `json:"sampled_at_unix_ms"`
	Freshness    string
	Probe        string `json:"probe_status"`
}

func (n node) issue() string {
	switch n.Member {
	case "missing":
		return "Missing node"
	case "ambiguous":
		return "Ambiguous name"
	case "provider_unavailable":
		return "Provider unavailable"
	}
	if n.Availability != "available" {
		return "Unavailable"
	}
	return ""
}

func (n node) kind() string {
	if n.Kind != "" {
		return n.Kind
	}
	if n.Member == "group" {
		return "Group"
	}
	return "Unknown"
}

func (n *node) needsTarget() bool {
	return n.Target == nil && n.Member == "group" && strings.EqualFold(n.Kind, "URLTest")
}

// Display and sort by the target reading, but keep the group ID for selection.
func (n *node) useTarget(t *urlTestTarget) {
	n.Target = t
	n.Delay, n.Tested, n.Freshness, n.Probe = t.Delay, t.Tested, t.Freshness, t.Probe
}

func (n *node) readingID() string {
	if n.Target != nil {
		return n.Target.ID
	}
	if n.Member == "node" {
		return n.ID
	}
	return ""
}

func (n node) testing() bool { return n.Probe == "queued" || n.Probe == "in_flight" }

func (n node) canTest() bool { return n.Target == nil && n.ID != "" && n.Probe != "not_sampled" }

func (n node) opensGroup() bool { return n.ID == "" && n.Member == "group" }

type catalog struct {
	owner                     scope
	snapshot, probeGeneration uint64
	group                     group
	groups                    []group
	nodes                     []node
	rowsByID                  []uint16
	selected                  *node
	pages                     []nodePage
}

type nodePage struct {
	digest       [sha256.Size]byte
	Snapshot     uint64 `json:"snapshot_id"`
	Group        group
	GroupsTotal  int `json:"groups_total"`
	GroupsOffset int `json:"groups_offset"`
	NodesTotal   int `json:"nodes_total"`
	NodesOffset  int `json:"nodes_offset"`
	Groups       []group
	Nodes        []node
}

type profile struct {
	Total     uint64  `json:"total_bytes"`
	Remaining *uint64 `json:"remaining_bytes"`
	Expires   int64   `json:"expires_at_unix_ms"`
	ID, Name  string
	Active    bool
	URL       string   `json:"subscription_url"` // Redacted by the Supervisor.
	Updated   int64    `json:"last_success_at_unix_ms"`
	Next      int64    `json:"next_refresh_at_unix_ms"`
	LastError *failure `json:"last_error"`
}

type rule struct {
	Index      int
	Text       string `json:"rule_string"`
	Kind       string `json:"rule_type"`
	Value      string `json:"payload"`
	Target     string `json:"policy_target"`
	Validation string `json:"policy_target_validation"`
	search     string
}

type page struct {
	Snapshot      uint64 `json:"snapshot_id"`
	Offset, Total int
	Revision      *uint64
	Initialized   bool
	Profiles      []profile
	Rules         []rule
}

func validPage(offset, total, received, limit int) bool {
	return offset >= 0 && offset <= total && total <= limit && received == min(total-offset, 128)
}

// Limit the decoder to this page. Only the first page needs scratch space
// before the server supplies the total size of the catalog.
func pageSpace[T any](rows []T, offset int) []T {
	if offset >= cap(rows) {
		return nil
	}
	return rows[offset:offset:min(cap(rows), offset+128)]
}

type nodeOffsets struct {
	Group  string `json:"group"`
	Groups int    `json:"groups_offset"`
	Nodes  int    `json:"nodes_offset"`
}

// Snapshot IDs cover membership but omit live probe results. Check every
// page, including its observations. Only reuse a validated page when the
// current request header matches and the entire remaining frame is identical.
func decodeProxyPage(frame []byte, want header, old *nodePage, dest []node) (*nodePage, error) {
	var digest [sha256.Size]byte
	prefix := strconv.AppendUint([]byte(`{"protocol_version":1,"request_id":`), want.ID, 10)
	if body, ok := bytes.CutPrefix(frame, append(prefix, ',')); ok {
		digest = sha256.Sum256(body)
		if old != nil && old.digest == digest {
			return old, nil
		}
	}
	var r response[output[nodePage]]
	r.Data.Data = &nodePage{Nodes: dest}
	if json.Unmarshal(frame, &r) != nil || r.header != want {
		return nil, errReply
	}
	if r.Error != nil {
		return nil, r.Error
	}
	if r.Data.Output != "proxy_page" || r.Data.Data == nil || r.Data.Data.Group.ID == "" {
		return nil, errReply
	}
	// A legacy parent page omits the target reading. Its digest cannot
	// tell us whether the selected member's delay has changed.
	for i := range r.Data.Data.Nodes {
		n := &r.Data.Data.Nodes[i]
		if n.Target != nil {
			n.useTarget(n.Target)
		} else if n.needsTarget() {
			digest = [sha256.Size]byte{}
		}
	}
	r.Data.Data.digest = digest
	return r.Data.Data, nil
}

func (cl *client) proxyPage(ctx context.Context, offsets nodeOffsets, buf *[]byte, old *nodePage, dest []node) (*nodePage, error) {
	h, frame, err := cl.readPage(ctx, "proxy_list_page", offsets, buf)
	if err != nil {
		return nil, err
	}
	p, err := decodeProxyPage(frame, h, old, dest)
	if err != nil {
		return nil, err
	}
	if p.GroupsOffset != offsets.Groups || p.NodesOffset != offsets.Nodes ||
		!validPage(offsets.Groups, p.GroupsTotal, len(p.Groups), 10000) || !validPage(offsets.Nodes, p.NodesTotal, len(p.Nodes), 10000) {
		return nil, errReply
	}
	return p, nil
}

func (cl *client) nodes(ctx context.Context, key scope, id string) (*catalog, error) {
	return cl.refreshNodes(ctx, key, id, nil)
}

func (cl *client) refreshNodes(ctx context.Context, key scope, id string, previous *catalog) (*catalog, error) {
	var buf []byte
	var pages []nodePage
	var nodes []node
	reuse := previous != nil && previous.owner == key && previous.group.ID == id
	unchanged := reuse
	for g, n := 0, 0; ; {
		i := len(pages)
		var old *nodePage
		if reuse && i < len(previous.pages) {
			old = &previous.pages[i]
		}
		p, err := cl.proxyPage(ctx, nodeOffsets{id, g, n}, &buf, old, pageSpace(nodes, n))
		if err != nil {
			return nil, err
		}
		if i == 0 {
			pages = make([]nodePage, 0, (max(p.GroupsTotal, p.NodesTotal)+127)/128)
		} else {
			first := &pages[0]
			if first.Snapshot != p.Snapshot || first.NodesTotal != p.NodesTotal || first.GroupsTotal != p.GroupsTotal || !sameGroup(first.Group, p.Group) {
				return nil, errReply
			}
		}
		unchanged = unchanged && p == old
		if !unchanged && nodes == nil {
			nodes = make([]node, p.NodesTotal)
		}
		pages = append(pages, *p)
		g += len(p.Groups)
		n += len(p.Nodes)
		if g == p.GroupsTotal && n == p.NodesTotal {
			break
		}
	}
	if unchanged {
		return previous, nil
	}
	first := &pages[0]
	c := &catalog{
		owner: key, snapshot: first.Snapshot, group: first.Group, pages: pages,
		groups: make([]group, 0, first.GroupsTotal), nodes: nodes,
	}
	for i := range pages {
		p := &pages[i]
		for _, g := range p.Groups {
			if g.Name != "GLOBAL" {
				c.groups = append(c.groups, g)
			}
		}
		copy(c.nodes[p.NodesOffset:], p.Nodes)
		p.Nodes = c.nodes[p.NodesOffset : p.NodesOffset+len(p.Nodes)]
	}
	var missing []*node
	for i := range c.nodes {
		n := &c.nodes[i]
		if n.Selected && c.selected == nil {
			c.selected = n
		}
		if n.needsTarget() {
			missing = append(missing, n)
			if n == c.selected {
				missing[0], missing[len(missing)-1] = n, missing[0]
			}
		}
	}
	if len(missing) > 0 {
		cl.legacyTargets(ctx, c.snapshot, missing, &buf)
	}
	return c, nil
}

// A desktop update leaves the previous Supervisor running. Look up missing
// selections in the same snapshot, without probing or following nested groups.
// Limit extra reads to one catalog's worth of pages, starting with the banner.
func (cl *client) legacyTargets(ctx context.Context, snapshot uint64, missing []*node, buf *[]byte) {
	ctx, cancel := context.WithTimeout(ctx, time.Second)
	defer cancel()
	remaining := (10000 + 127) / 128
	for _, n := range missing {
		for offset := 0; ; {
			if remaining == 0 || ctx.Err() != nil {
				return
			}
			remaining--
			page, err := cl.proxyPage(ctx, nodeOffsets{Group: n.Name, Nodes: offset}, buf, nil, nil)
			if err != nil || page.Snapshot != snapshot {
				return
			}
			if page.Group.Name != n.Name || !strings.EqualFold(page.Group.Kind, "URLTest") {
				break
			}
			j := slices.IndexFunc(page.Nodes, func(m node) bool { return m.Selected })
			if j >= 0 {
				m := &page.Nodes[j]
				if m.Member == "node" && m.ID != "" {
					n.useTarget(&urlTestTarget{Name: m.Name, nodeReading: nodeReading{
						ID: m.ID, Delay: m.Delay, Tested: m.Tested, Freshness: m.Freshness, Probe: m.Probe,
					}})
				}
				break
			}
			offset += len(page.Nodes)
			if offset == page.NodesTotal {
				break
			}
		}
	}
}

func sameGroup(a, b group) bool {
	x, y := a.Selected, b.Selected
	a.Selected, b.Selected = nil, nil
	return a == b && (x == y || x != nil && y != nil && *x == *y)
}

func (cl *client) list(ctx context.Context, kind string) (*page, error) {
	var buf []byte
	var all *page
	for offset := 0; ; {
		params := struct {
			Offset int `json:"offset"`
		}{offset}
		h, frame, err := cl.readPage(ctx, kind+"_list_page", params, &buf)
		if err != nil {
			return nil, err
		}
		var r response[output[page]]
		if all != nil {
			r.Data.Data = &page{Offset: -1, Rules: pageSpace(all.Rules, offset), Profiles: pageSpace(all.Profiles, offset)}
		}
		if json.Unmarshal(frame, &r) != nil || r.header != h {
			return nil, errReply
		}
		if r.Error != nil {
			return nil, r.Error
		}
		p := r.Data.Data
		if r.Data.Output != kind+"_page" || p == nil || p.Offset != offset {
			return nil, errReply
		}
		if kind == "profile" {
			if len(p.Rules) != 0 || !validPage(offset, p.Total, len(p.Profiles), 1000) {
				return nil, errReply
			}
		} else {
			if len(p.Profiles) != 0 || !validPage(offset, p.Total, len(p.Rules), 20000) || p.Initialized != (p.Revision != nil) || !p.Initialized && p.Total != 0 {
				return nil, errReply
			}
			for i := range p.Rules {
				r := &p.Rules[i]
				if r.Index != i+offset {
					return nil, errReply
				}
				r.search = strings.ToLower(r.Text)
			}
		}
		if all == nil {
			all = p
			if kind == "profile" {
				all.Profiles = slices.Grow(all.Profiles, p.Total-len(p.Profiles))
			} else {
				all.Rules = slices.Grow(all.Rules, p.Total-len(p.Rules))
			}
		} else {
			if p.Total != all.Total || p.Snapshot != all.Snapshot || p.Initialized != all.Initialized || p.Initialized && *p.Revision != *all.Revision {
				return nil, errReply
			}
			all.Profiles = append(all.Profiles, p.Profiles...)
			all.Rules = append(all.Rules, p.Rules...)
		}
		offset += 128
		if offset >= p.Total {
			return all, nil
		}
	}
}

type logLine struct {
	Time                   int64 `json:"timestamp_unix_ms"`
	Level, Source, Message string
}

type tail struct {
	Records []logLine
	Dropped uint64 `json:"dropped_total"`
	Gap     bool
	Latest  *uint64 `json:"latest_sequence"`
	Horizon *uint64 `json:"sequence_horizon"`
}

func (cl *client) logs(ctx context.Context, cursor *uint64) (*tail, error) {
	var buf []byte
	t, err := call[*tail](ctx, cl, "log_tail", fields{"after_sequence": cursor}, 15*time.Second, &buf)
	if err == nil && t == nil {
		err = errReply
	}
	return t, err
}

// Sorting moves indices, preserving the identity and original order of ties.
func (c *catalog) order(dst []int, order string, favorites map[string]bool) []int {
	dst = slices.Grow(dst[:0], len(c.nodes))
	for i := range c.nodes {
		if favorites == nil || favorites[c.nodes[i].ID] {
			dst = append(dst, i)
		}
	}
	switch order {
	case "Latency":
		slices.SortFunc(dst, func(i, j int) int {
			a, b := &c.nodes[i], &c.nodes[j]
			if k := cmp.Compare(rank(a), rank(b)); k != 0 {
				return k
			}
			if a.Delay != nil && b.Delay != nil {
				if k := cmp.Compare(*a.Delay, *b.Delay); k != 0 {
					return k
				}
			}
			return i - j
		})
	case "Name":
		keys := make([]string, len(c.nodes))
		for _, i := range dst {
			keys[i] = strings.ToLower(title(c.nodes[i].Name))
		}
		slices.SortFunc(dst, func(i, j int) int {
			if k := cmp.Compare(keys[i], keys[j]); k != 0 {
				return k
			}
			return i - j
		})
	}
	return dst
}

func rank(n *node) int {
	k := 0
	if n.issue() != "" {
		k = 4
	}
	if n.Delay == nil {
		k += 2
	}
	if n.Freshness == "stale" {
		k++
	}
	return k
}
