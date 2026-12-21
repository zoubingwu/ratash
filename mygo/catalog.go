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

type node struct {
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

func (n node) testing() bool { return n.Probe == "queued" || n.Probe == "in_flight" }

func (n node) canTest() bool { return n.ID != "" && n.Probe != "not_sampled" }

func (n node) opensGroup() bool { return n.ID == "" && n.Member == "group" }

type catalog struct {
	owner    scope
	group    group
	groups   []group
	nodes    []node
	selected *node
	pages    []nodePage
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

func getPage[T any](ctx context.Context, cl *client, kind string, params fields, buf *[]byte) (*T, error) {
	r, err := call[output[T]](ctx, cl, kind+"_list_page", params, 15*time.Second, buf)
	if err != nil {
		return nil, err
	}
	if r.Output != kind+"_page" || r.Data == nil {
		return nil, errReply
	}
	return r.Data, nil
}

// Snapshot IDs cover membership but omit live probe results. Check every
// page, including its observations. Only reuse a validated page when the
// current request header matches and the entire remaining frame is identical.
func (cl *client) proxyPage(ctx context.Context, params fields, buf *[]byte, old *nodePage) (*nodePage, error) {
	p, err := cl.open(ctx, "proxy_list_page", params, 15*time.Second)
	if err != nil {
		return nil, err
	}
	defer p.close()
	frame, err := p.frame(buf)
	if err != nil {
		return nil, err
	}
	return decodeProxyPage(frame, p.header, old)
}

func decodeProxyPage(frame []byte, want header, old *nodePage) (*nodePage, error) {
	var digest [sha256.Size]byte
	prefix := strconv.AppendUint([]byte(`{"protocol_version":1,"request_id":`), want.ID, 10)
	if body, ok := bytes.CutPrefix(frame, append(prefix, ',')); ok {
		digest = sha256.Sum256(body)
		if old != nil && old.digest == digest {
			return old, nil
		}
	}
	var r response[output[nodePage]]
	if json.Unmarshal(frame, &r) != nil || r.header != want {
		return nil, errReply
	}
	if r.Error != nil {
		return nil, r.Error
	}
	if r.Data.Output != "proxy_page" || r.Data.Data == nil {
		return nil, errReply
	}
	r.Data.Data.digest = digest
	return r.Data.Data, nil
}

func (cl *client) nodes(ctx context.Context, key scope, id string) (*catalog, error) {
	return cl.refreshNodes(ctx, key, id, nil)
}

func (cl *client) refreshNodes(ctx context.Context, key scope, id string, previous *catalog) (*catalog, error) {
	var buf []byte
	var pages []nodePage
	reuse := previous != nil && previous.owner == key && previous.group.ID == id
	unchanged := reuse
	for g, n := 0, 0; ; {
		i := len(pages)
		var old *nodePage
		if reuse && i < len(previous.pages) {
			old = &previous.pages[i]
		}
		p, err := cl.proxyPage(ctx, fields{"group": id, "groups_offset": g, "nodes_offset": n}, &buf, old)
		if err != nil {
			return nil, err
		}
		if p.Group.ID == "" || p.GroupsOffset != g || p.NodesOffset != n ||
			!validPage(g, p.GroupsTotal, len(p.Groups), 10000) || !validPage(n, p.NodesTotal, len(p.Nodes), 10000) {
			return nil, errReply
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
		owner: key, group: first.Group, pages: pages,
		groups: make([]group, 0, first.GroupsTotal), nodes: make([]node, first.NodesTotal),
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
	for i := range c.nodes {
		if c.nodes[i].Selected {
			c.selected = &c.nodes[i]
			break
		}
	}
	return c, nil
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
		p, err := getPage[page](ctx, cl, kind, fields{"offset": offset}, &buf)
		if err != nil {
			return nil, err
		}
		if p.Offset != offset {
			return nil, errReply
		}
		if kind == "profile" {
			if !validPage(offset, p.Total, len(p.Profiles), 1000) {
				return nil, errReply
			}
		} else {
			if !validPage(offset, p.Total, len(p.Rules), 20000) || p.Initialized != (p.Revision != nil) || !p.Initialized && p.Total != 0 {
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
