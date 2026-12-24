package control

import (
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
)

// Keep one menu opening consistent without streaming the rule set or retaining
// a proxy subscription after the window closes.
func (s *Supervisor) traySnapshot() (object, *failure) {
	st := s.current()
	targets := make(map[string]bool)
	if st.Mode == "rule" {
		for i, text := range st.Rules {
			r, err := config.ParseRule(i, text)
			if err != nil {
				return nil, internalError()
			}
			if r.Kind != "SUB-RULE" {
				targets[r.Target] = true
			}
		}
	}
	type member struct {
		ID    *string `json:"id"`
		Name  string  `json:"name"`
		Delay *uint64 `json:"delay_ms,omitempty"`
	}
	type row struct {
		mihomo.Group
		Active bool     `json:"active"`
		Nodes  []member `json:"nodes"`
		More   bool     `json:"more"`
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.view
	if v == nil {
		return nil, unavailable("The Proxy View is not ready")
	}
	if s.st.Generation != st.Generation {
		return nil, stale()
	}
	const maxGroups = 128
	remaining := 2048
	groups := v.Groups
	switch st.Mode {
	case "global":
		groups = nil
		if g := v.Group("GLOBAL"); g != nil {
			groups = []mihomo.Group{*g}
		}
	case "direct":
		groups = nil
	}
	limit := min(maxGroups, len(groups))
	rows := make([]row, 0, limit)
	for _, g := range groups[:limit] {
		count := min(remaining, len(g.Members), 256)
		remaining -= count
		r := row{Group: g, Active: targets[g.Name], More: count < len(g.Members), Nodes: make([]member, 0, count)}
		for _, n := range g.Members[:count] {
			m := member{Name: n.Name}
			if n.Availability == "available" && n.ID != nil {
				m.ID = n.ID
				if p := s.probes.nodes[*n.ID]; p != nil && p.reading.Freshness == "fresh" {
					m.Delay = p.reading.Delay
				}
			}
			r.Nodes = append(r.Nodes, m)
		}
		rows = append(rows, r)
	}
	profiles := make([]object, len(st.Profiles))
	for i, p := range st.Profiles {
		profiles[i] = object{"id": p.ID, "name": p.Name}
	}
	return output("tray_snapshot", object{
		"profiles":           profiles,
		"runtime_generation": st.Generation, "mode": st.Mode,
		"groups": rows, "more": len(rows) < len(groups),
	}), nil
}
