package main

import (
	"cmp"
	"slices"
)

// Entries replace all volatile fields, including a null failed measurement.
// The catalog and each pushed batch are scoped to the same Supervisor session.
type nodeReading struct {
	ID        string
	Delay     *int  `json:"delay_ms"`
	Tested    int64 `json:"sampled_at_unix_ms"`
	Freshness string
	Probe     string `json:"probe_status"`
}

type proxyUpdate struct {
	Snapshot   uint64 `json:"snapshot_id"`
	Generation uint64 `json:"probe_generation"`
	Nodes      []nodeReading
}

func (p *proxyUpdate) valid() bool {
	if p == nil {
		return true
	}
	if p.Generation == 0 || p.Nodes == nil || len(p.Nodes) > 10000 {
		return false
	}
	for _, r := range p.Nodes {
		if r.ID == "" || r.Tested < 0 || r.Delay != nil && *r.Delay < 0 {
			return false
		}
		switch r.Probe {
		case "not_sampled", "queued", "in_flight", "succeeded", "failed":
		default:
			return false
		}
		switch r.Freshness {
		case "not_sampled", "fresh", "stale", "unavailable":
		default:
			return false
		}
	}
	return true
}

// Keep at most one reading per active Node while the baseline is in flight.
// Register the subscription before the first page so even a fast probe that
// completes between two page reads is included.
type pendingReadings struct {
	snapshot, generation uint64
	byID                 map[string]nodeReading
}

func (p *pendingReadings) add(batch *proxyUpdate) bool {
	if p.generation != 0 && (p.snapshot != batch.Snapshot || p.generation != batch.Generation) {
		// Never mix pages from opposite sides of a catalog change.
		return false
	}
	p.snapshot, p.generation = batch.Snapshot, batch.Generation
	if len(batch.Nodes) > 0 && p.byID == nil {
		p.byID = make(map[string]nodeReading, len(batch.Nodes))
	}
	for _, r := range batch.Nodes {
		p.byID[r.ID] = r
		if len(p.byID) > 10000 {
			return false
		}
	}
	return true
}

func (p pendingReadings) matches(c *catalog) bool {
	return p.generation == 0 || p.snapshot == c.snapshot &&
		(c.probeGeneration == 0 || c.probeGeneration == p.generation)
}

func (p pendingReadings) apply(c *catalog) bool {
	if p.generation == 0 {
		return false
	}
	c.probeGeneration = p.generation
	if len(p.byID) == 0 {
		return false
	}
	changed := false
	// Index only groups that actually receive readings. The 10,000-row
	// catalog limit keeps this at two bytes per row, including duplicates.
	if c.rowsByID == nil {
		c.rowsByID = make([]uint16, 0, len(c.nodes))
		for i := range c.nodes {
			if c.nodes[i].readingID() != "" {
				c.rowsByID = append(c.rowsByID, uint16(i))
			}
		}
		slices.SortFunc(c.rowsByID, func(i, j uint16) int {
			return cmp.Compare(c.nodes[i].readingID(), c.nodes[j].readingID())
		})
	}
	for id, r := range p.byID {
		start, _ := slices.BinarySearchFunc(c.rowsByID, id, func(i uint16, key string) int {
			return cmp.Compare(c.nodes[i].readingID(), key)
		})
		for _, i := range c.rowsByID[start:] {
			n := &c.nodes[i]
			if n.readingID() != id {
				break
			}
			sameDelay := n.Delay == r.Delay || n.Delay != nil && r.Delay != nil && *n.Delay == *r.Delay
			if !sameDelay || n.Tested != r.Tested || n.Freshness != r.Freshness || n.Probe != r.Probe {
				n.Delay, n.Tested, n.Freshness, n.Probe = r.Delay, r.Tested, r.Freshness, r.Probe
				changed = true
			}
		}
	}
	return changed
}

func (d *desktop) updateNodes(batch *proxyUpdate) {
	if !d.pendingNodes.add(batch) {
		d.reload()
		return
	}
	if d.read != nil {
		return
	}
	p := d.pendingNodes
	d.pendingNodes = pendingReadings{}
	if d.catalog == nil || d.catalog.owner != d.status.key() || !p.matches(d.catalog) {
		d.reload()
		return
	}
	if !p.apply(d.catalog) {
		return
	}
	if d.order == "Latency" {
		// Preserve keyboard focus by row identity as the rows move.
		focused := -1
		if d.cursor >= 0 && d.cursor < len(d.indices) {
			focused = d.indices[d.cursor]
		}
		d.sortNodes(false)
		d.cursor = slices.Index(d.indices, focused)
	}
	d.redraw()
}
