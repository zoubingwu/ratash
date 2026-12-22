package control

import (
	"slices"
	"time"
)

// Diagnostic holds only trusted transition categories and generation counters.
// Core output is handled separately by the byte-bounded log buffer.
type Diagnostic struct {
	Sequence             uint64
	At                   int64
	Cause                string
	Active               bool
	Generation, Instance uint64
}

func (s *Supervisor) setHealth(cause string, active bool) {
	if s.health[cause] == active {
		return
	}
	if active {
		s.health[cause] = true
	} else {
		delete(s.health, cause)
	}
	if active {
		s.event("warn", cause+" failed")
	} else {
		s.event("info", cause+" recovered")
	}
	s.diagnosticSequence++
	d := Diagnostic{s.diagnosticSequence, time.Now().UnixMilli(), cause, active, s.st.Generation, s.instance}
	if len(s.diagnostics) == 256 {
		s.diagnostics = s.diagnostics[1:]
	}
	s.diagnostics = append(s.diagnostics, d)
	s.notify()
}

func (s *Supervisor) Diagnostics(after uint64) (records []Diagnostic, gap bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	start := 0
	for start < len(s.diagnostics) && s.diagnostics[start].Sequence <= after {
		start++
	}
	return slices.Clone(s.diagnostics[start:]), s.diagnosticSequence > after && s.diagnosticSequence-after > uint64(len(s.diagnostics)-start)
}
