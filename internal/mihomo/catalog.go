// Package mihomo isolates the private controller and its API projections.
package mihomo

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
)

type Identity struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type Source struct {
	Kind     string `json:"kind"`
	Provider string `json:"provider_name,omitempty"`
}

type Reading struct {
	Delay     *uint64 `json:"delay_ms"`
	Time      *int64  `json:"sampled_at_unix_ms"`
	Freshness string  `json:"freshness"`
	Status    string  `json:"probe_status"`
}

type URLTestTarget struct {
	Identity
	Reading
}

type Node struct {
	Target       *URLTestTarget `json:"url_test_target,omitempty"`
	ID           *string        `json:"id"`
	Name         string         `json:"name"`
	Kind         string         `json:"member_kind"`
	Source       *Source        `json:"source"`
	Candidates   []string       `json:"candidate_ids"`
	Type         *string        `json:"proxy_type"`
	Availability string         `json:"availability"`
	Selected     bool           `json:"selected"`
	Reading
}

type Group struct {
	Source  string `json:"source_name,omitempty"`
	Current string `json:"current_member,omitempty"`
	Identity
	Type       string    `json:"proxy_type"`
	Selectable bool      `json:"selectable"`
	Selected   *Identity `json:"selected_node"`
	Members    []Node    `json:"-"`
}

type Catalog struct {
	Snapshot uint64
	URLTests map[string]Identity
	Groups   []Group
	Nodes    map[string]Node
	Primary  *Group
}

func (v *Catalog) Group(selector string) *Group {
	if v == nil {
		return nil
	}
	if selector == "" && v.Primary != nil {
		return v.Primary
	}
	for i := range v.Groups {
		g := &v.Groups[i]
		if selector == g.ID || selector == g.Name || selector == "" && !Builtin(g.Name) {
			return g
		}
	}
	return nil
}

func (g *Group) Resolve(selector string) (Node, []string) {
	var match Node
	if g == nil {
		return match, nil
	}
	for _, n := range g.Members {
		if n.ID != nil && *n.ID == selector {
			return n, nil
		}
		if n.Name != selector {
			continue
		}
		if len(n.Candidates) > 0 {
			return Node{}, n.Candidates
		}
		if n.ID != nil {
			match = n
		}
	}
	return match, nil
}

func Builtin(name string) bool {
	switch name {
	case "GLOBAL", "DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE":
		return true
	}
	return false
}

func NodeID(source string, parts ...string) string {
	buf := []byte("ratash-node-v1\x00" + source + "\x00")
	for _, p := range parts {
		buf = binary.BigEndian.AppendUint64(buf, uint64(len(p)))
		buf = append(buf, p...)
	}
	return fmt.Sprintf("node_v1_%x", sha256.Sum256(buf))
}

func GroupID(name string) string {
	return fmt.Sprintf("group_v1_%x", sha256.Sum256([]byte("ratash-proxy-group-v1\x00"+name)))
}

type proxy struct {
	Name, Type, Now, Provider string
	All                       []string
	Alive                     bool
}

type proxies struct{ Proxies map[string]proxy }
type providers struct {
	Providers map[string]struct {
		VehicleType string
		Proxies     []proxy
	}
}

func project(raw proxies, prov providers, order []string, generation uint64, previous *Catalog) (*Catalog, error) {
	if raw.Proxies == nil {
		return nil, errInvalid
	}
	// Hash structural data only. Probe readings never invalidate a catalog.
	h := sha256.New()
	enc := json.NewEncoder(h)
	_ = enc.Encode(generation)
	_ = enc.Encode(order)
	_ = enc.Encode(raw)
	_ = enc.Encode(prov)
	snapshot := binary.BigEndian.Uint64(h.Sum(nil))
	if previous != nil && snapshot == previous.Snapshot {
		return previous, nil
	}
	v := &Catalog{Snapshot: snapshot, URLTests: make(map[string]Identity), Nodes: make(map[string]Node), Groups: []Group{}}
	core := map[string]string{}
	external := map[string][]string{}
	var extra []string
	add := func(name, provider string, p proxy) {
		id := NodeID("core", name)
		src := Source{Kind: "core"}
		if provider != "" {
			id = NodeID("provider", provider, name)
			src = Source{"provider", provider}
			if _, ok := v.Nodes[id]; ok {
				return
			}
			external[name] = append(external[name], id)
		} else {
			core[name] = id
		}
		v.Nodes[id] = Node{ID: &id, Name: name, Kind: "node", Source: &src, Candidates: []string{}, Type: &p.Type, Availability: availability(p.Alive)}
	}
	for _, name := range slices.Sorted(maps.Keys(prov.Providers)) {
		provider := prov.Providers[name]
		// Mihomo's Compatible providers reference existing Core proxies and groups.
		if provider.VehicleType == "Compatible" {
			continue
		}
		for _, p := range provider.Proxies {
			if p.Type == "" || p.Name == "" {
				return nil, errInvalid
			}
			add(p.Name, name, p)
		}
	}
	for name, p := range raw.Proxies {
		if p.Type == "" {
			return nil, errInvalid
		}
		if p.All != nil {
			extra = append(extra, name)
		} else {
			add(name, p.Provider, p)
		}
	}
	slices.Sort(extra)
	seen := map[string]bool{}
	for _, name := range slices.Concat(order, extra) {
		p := raw.Proxies[name]
		if seen[name] || p.All == nil {
			continue
		}
		seen[name] = true
		g := Group{Current: p.Now, Identity: Identity{GroupID(name), name}, Type: p.Type, Selectable: strings.EqualFold(p.Type, "Selector"), Members: make([]Node, 0, len(p.All))}
		for _, m := range p.All {
			n := Node{Name: m, Kind: "missing", Availability: "unavailable", Candidates: []string{}}
			nested := raw.Proxies[m]
			switch {
			case nested.All != nil:
				n.Type = &nested.Type
				n.Kind = "group"
				n.Availability = availability(nested.Alive)
				if strings.EqualFold(nested.Type, "URLTest") {
					id := NodeID("url-test", m)
					n.ID = &id
				}
			case core[m] != "":
				n = v.Nodes[core[m]]
			case prov.Providers == nil:
				n.Kind = "provider_unavailable"
			case len(external[m]) == 1:
				n = v.Nodes[external[m][0]]
			case len(external[m]) > 1:
				n.Kind = "ambiguous"
				n.Candidates = external[m]
				slices.Sort(n.Candidates)
			}
			n.Selected = p.Now == m
			n.Reading = Reading{Status: "not_sampled", Freshness: "not_sampled"}
			if n.Selected && n.ID != nil && g.Selectable {
				g.Selected = &Identity{*n.ID, m}
			} else if n.Selected && strings.EqualFold(g.Type, "URLTest") {
				target := Identity{Name: m}
				if n.Kind == "node" && n.ID != nil {
					target.ID = *n.ID
				}
				v.URLTests[g.Name] = target
			}
			g.Members = append(g.Members, n)
		}
		v.Groups = append(v.Groups, g)
	}
	for i := range v.Groups {
		g := &v.Groups[i]
		if g.Selectable && g.Name != "GLOBAL" {
			v.Primary = g
			break
		}
	}
	return v, nil
}

func availability(alive bool) string {
	if alive {
		return "available"
	}
	return "unavailable"
}

// SetSelected updates a private projection after a successful controller PUT.
func (v *Catalog) SetSelected(g *Group, n Node) {
	g.Current = n.Name
	g.Selected = &Identity{*n.ID, n.Name}
	for i := range g.Members {
		m := &g.Members[i]
		m.Selected = m.ID != nil && *m.ID == *n.ID
	}
	v.Snapshot++
}

// Selected returns a copy with only the affected member list replaced.
func (v *Catalog) Selected(group string, n Node) *Catalog {
	next := *v
	next.Groups = slices.Clone(v.Groups)
	if v.Primary != nil {
		next.Primary = next.Group(v.Primary.ID)
	}
	g := next.Group(group)
	g.Members = slices.Clone(g.Members)
	next.SetSelected(g, n)
	return &next
}

// Clone detaches all mutable selection flags before a restoration retry.
func (v *Catalog) Clone() *Catalog {
	next := *v
	next.Groups = slices.Clone(v.Groups)
	for i := range next.Groups {
		next.Groups[i].Members = slices.Clone(next.Groups[i].Members)
	}
	if v.Primary != nil {
		next.Primary = next.Group(v.Primary.ID)
	}
	return &next
}

// Saved resolves V1 selections against the same source after namespacing.
// Never fall back to another subscription with an identically named member.
func (v *Catalog) Saved(group, id string) (*Group, Node) {
	g := v.Group(group)
	source, short, qualified := strings.Cut(group, "::")
	if g == nil && qualified {
		g = v.Group(short)
	}
	node, _ := g.Resolve(id)
	if node.ID != nil || g == nil || !qualified {
		return g, node
	}
	prefix := source + "::"
	for _, member := range g.Members {
		if member.ID == nil || !strings.HasPrefix(member.Name, prefix) {
			continue
		}
		name := strings.TrimPrefix(member.Name, prefix)
		previous := NodeID("core", name)
		if member.Kind == "group" {
			previous = NodeID("url-test", name)
		} else if member.Source != nil && member.Source.Provider != "" {
			previous = NodeID("provider", strings.TrimPrefix(member.Source.Provider, prefix), name)
		}
		if previous == id {
			return g, member
		}
	}
	return g, Node{}
}
