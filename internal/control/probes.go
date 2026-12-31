package control

import (
	"container/heap"
	"context"
	"maps"
	"slices"
	"time"

	"github.com/zoubingwu/ratash/internal/mihomo"
)

const (
	probeWorkers  = 32
	probeInterval = 5 * time.Minute
	freshness     = 10 * time.Minute
)

type probe struct {
	id       string
	index    int
	due      time.Time
	reading  mihomo.Reading
	priority bool
}

type deadlines []*probe

func (h deadlines) Len() int { return len(h) }
func (h deadlines) Less(i, j int) bool {
	a, b := h[i], h[j]
	if a.priority != b.priority {
		return a.priority
	}
	if a.due.Equal(b.due) {
		return a.id < b.id
	}
	return a.due.Before(b.due)
}

func (h deadlines) Swap(i, j int) { h[i], h[j] = h[j], h[i]; h[i].index = i; h[j].index = j }
func (h *deadlines) Push(v any)   { p := v.(*probe); p.index = len(*h); *h = append(*h, p) }
func (h *deadlines) Pop() any {
	a := *h
	i := len(a) - 1
	p := a[i]
	a[i] = nil
	*h = a[:i]
	p.index = -1
	return p
}

type probeQueue struct {
	nodes    map[string]*probe
	due      deadlines
	wake     chan struct{}
	priority int
}

func (q *probeQueue) requeue() {
	for _, p := range q.nodes {
		if p.index < 0 {
			p.reading.Status = "queued"
			heap.Push(&q.due, p)
		}
	}
}

func (s *Supervisor) resetProbes() {
	q := &s.probes
	if q.wake == nil {
		q.wake = make(chan struct{}, 1)
	}
	now := time.Now()
	eligible := 0
	for _, n := range s.view.Nodes {
		if !mihomo.Builtin(n.Name) {
			eligible++
		}
	}
	s.setHealth("probe_scheduler", eligible > 10000)
	if eligible > 10000 {
		*q = probeQueue{wake: q.wake}
		wake(q.wake)
		return
	}
	for id, p := range q.nodes {
		if _, ok := s.view.Nodes[id]; !ok {
			if p.index >= 0 {
				heap.Remove(&q.due, p.index)
			}
			if p.priority {
				q.priority--
			}
			delete(q.nodes, id)
		}
	}
	if q.nodes == nil {
		q.nodes = make(map[string]*probe, len(s.view.Nodes))
	}
	for id, n := range s.view.Nodes {
		if mihomo.Builtin(n.Name) || q.nodes[id] != nil {
			continue
		}
		p := &probe{id: id, due: now, reading: mihomo.Reading{Status: "queued", Freshness: "not_sampled"}}
		q.nodes[id] = p
		heap.Push(&q.due, p)
	}
	wake(q.wake)
}

func (s *Supervisor) changed(p *probe) {
	for sub := range s.subscribers {
		if sub.changes != nil {
			sub.changes[p.id] = p.reading
			sub.changed = true
		}
	}
}

func (s *Supervisor) probeLoop(ctx context.Context, core *mihomo.Client) {
	for ctx.Err() == nil {
		s.mu.Lock()
		q := &s.probes
		var timer <-chan time.Time
		for ctx.Err() == nil && s.view != nil && len(q.due) > 0 && len(q.nodes)-len(q.due) < probeWorkers {
			if wait := time.Until(q.due[0].due); wait > 0 {
				timer = time.After(wait)
				break
			}
			p := heap.Pop(&q.due).(*probe)
			if p.priority {
				p.priority = false
				q.priority--
			}
			p.reading.Status = "in_flight"
			s.changed(p)
			n := s.view.Nodes[p.id]
			s.workers.Go(func() { s.measure(ctx, core, p, n) })
		}
		signal := q.wake
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return
		case <-signal:
		case <-timer:
		}
	}
}

func (s *Supervisor) measure(ctx context.Context, core *mihomo.Client, p *probe, n mihomo.Node) {
	job, cancel := context.WithTimeout(ctx, 5*time.Second)
	delay, e := core.Probe(job, n)
	timedOut := job.Err() == context.DeadlineExceeded
	cancel()
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	q := &s.probes
	if ctx.Err() != nil || q.nodes[p.id] != p {
		return
	}
	at := now.UnixMilli()
	if e == nil {
		p.reading = mihomo.Reading{Delay: &delay, Time: &at, Status: "succeeded", Freshness: "fresh"}
	} else {
		reason := "Delay Probe failed using "
		if timedOut {
			reason = "Delay Probe timeout using "
		}
		s.event("warn", reason+n.Name)
		p.reading = mihomo.Reading{Time: &at, Status: "failed", Freshness: "unavailable"}
	}
	p.due = now.Add(probeInterval)
	heap.Push(&q.due, p)
	s.changed(p)
	wake(q.wake)
}

func (s *Supervisor) metrics(now time.Time) object {
	q := &s.probes
	count := len(q.nodes)
	stale := count
	for _, p := range q.nodes {
		if p.reading.Freshness != "fresh" {
			continue
		}
		if now.UnixMilli()-*p.reading.Time > freshness.Milliseconds() {
			p.reading.Freshness = "stale"
			s.changed(p)
		} else {
			stale--
		}
	}
	var age *int64
	if len(q.due) != 0 {
		value := max(int64(0), now.Sub(q.due[0].due).Milliseconds())
		age = &value
	}
	estimate := int64((count+probeWorkers-1)/probeWorkers) * 5000
	return object{"active_node_count": count, "queue_depth": len(q.due), "in_flight_count": count - len(q.due), "oldest_due_age_ms": age, "estimated_full_pass_duration_ms": estimate, "stale_node_count": stale, "overloaded": estimate > freshness.Milliseconds() || age != nil && *age > freshness.Milliseconds()}
}

func (s *Supervisor) resolveNode(key string) (*probe, *failure) {
	q := &s.probes
	if p := q.nodes[key]; p != nil {
		return p, nil
	}
	var ids []string
	for id := range q.nodes {
		if s.view.Nodes[id].Name == key {
			ids = append(ids, id)
		}
	}
	if len(ids) == 1 {
		return q.nodes[ids[0]], nil
	}
	if len(ids) > 1 {
		slices.Sort(ids)
		return nil, &failure{"node_ambiguous", "The Node selector is ambiguous", false, candidates("node", ids, func(string) string { return key })}
	}
	return nil, fail("node_not_found", "The Node was not found")
}

func (s *Supervisor) latency(in input) (object, *failure) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.latencyLocked(in)
}

func (s *Supervisor) latencyLocked(in input) (object, *failure) {
	if in.expected != nil && s.st.Generation != *in.expected {
		return nil, stale()
	}
	if s.view == nil {
		return nil, unavailable("The Proxy View is not ready")
	}
	q := &s.probes
	var one *probe
	if in.node != "" || in.op == "latency_show" {
		p, f := s.resolveNode(in.node)
		if f != nil {
			return nil, f
		}
		one = p
	}
	if in.op == "delay_probe" {
		if len(q.nodes) == 0 {
			return nil, unavailable("No eligible Nodes are available to test")
		}
		now := time.Now()
		for _, p := range q.nodes {
			if one != nil && one != p || p.index < 0 {
				continue
			}
			if one != nil && !p.priority && q.priority < probeWorkers {
				p.priority = true
				q.priority++
			}
			if p.due.After(now) {
				p.due = now
			}
			p.reading.Status = "queued"
			heap.Fix(&q.due, p.index)
			s.changed(p)
		}
		wake(q.wake)
		return output("status", s.status(legacyConnectionLimit, now)), nil
	}
	if one != nil {
		return output("latency", object{"sample": s.sample(one)}), nil
	}
	rows := make([]object, 0, len(q.nodes))
	for _, id := range slices.Sorted(maps.Keys(q.nodes)) {
		rows = append(rows, s.sample(q.nodes[id]))
	}
	return output("latencies", object{"samples": rows}), nil
}

func (s *Supervisor) sample(p *probe) object {
	r := p.reading
	return object{"node_id": p.id, "node_name": s.view.Nodes[p.id].Name, "delay_ms": r.Delay, "sampled_at_unix_ms": r.Time, "freshness": r.Freshness, "probe_status": r.Status, "probe_generation": s.probeGeneration}
}

// A manual probe keeps the previous reading until its replacement arrives.
// Capture the sample identities under the same lock that advances deadlines.
func (s *Supervisor) manualProbe(ctx context.Context, in input) (object, *failure) {
	s.mu.Lock()
	in.op = "delay_probe"
	if _, f := s.latencyLocked(in); f != nil {
		s.mu.Unlock()
		return nil, f
	}
	generation := s.probeGeneration
	pending := map[*probe]*int64{}
	if in.node != "" {
		p, _ := s.resolveNode(in.node)
		pending[p] = p.reading.Time
	} else {
		for _, p := range s.probes.nodes {
			pending[p] = p.reading.Time
		}
	}
	s.mu.Unlock()
	requested := len(pending)
	failed := 0
	result := object{"runtime_generation": *in.expected, "probe_generation": generation, "requested": requested, "completed": 0, "failed": 0, "timed_out": false}
	if !in.wait {
		return output("probe", result), nil
	}
	deadline := time.NewTimer(30 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for len(pending) > 0 {
		select {
		case <-ctx.Done():
			return nil, unavailable("The probe wait was interrupted")
		case <-deadline.C:
			result["timed_out"] = true
		case <-tick.C:
		}
		s.mu.Lock()
		if s.st.Generation != *in.expected || s.probeGeneration != generation || s.view == nil {
			s.mu.Unlock()
			return nil, stale()
		}
		for p, last := range pending {
			if s.probes.nodes[p.id] != p {
				s.mu.Unlock()
				return nil, stale()
			}
			if p.reading.Time == last {
				continue
			}
			// A subsequent request can already be queued or running. The
			// timestamp and delay still belong to the completed measurement.
			status := "succeeded"
			if p.reading.Delay == nil {
				failed++
				status = "failed"
			}
			if in.node != "" {
				sample := s.sample(p)
				sample["probe_status"] = status
				result["sample"] = sample
			}
			delete(pending, p)
		}
		s.mu.Unlock()
		if result["timed_out"] == true {
			break
		}
	}
	result["completed"], result["failed"] = requested-len(pending), failed
	result["timed_out"] = len(pending) > 0
	return output("probe", result), nil
}
