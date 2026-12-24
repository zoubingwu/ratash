package control

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zoubingwu/ratash/internal/loghistory"
)

type logRecord struct {
	Sequence uint64 `json:"sequence"`
	Time     int64  `json:"timestamp_unix_ms"`
	Level    string `json:"level"`
	Source   string `json:"source"`
	Message  string `json:"message"`
}

func (s *Supervisor) event(level, msg string) {
	s.logs.append(logRecord{Time: time.Now().UnixMilli(), Level: level, Source: "supervisor", Message: msg})
}

type logBuffer struct {
	history          *loghistory.Store
	mu               sync.Mutex
	records          []logRecord
	bytes            int
	horizon, dropped uint64
	changed          chan struct{}
}

func (b *logBuffer) notify() {
	if b.changed != nil {
		close(b.changed)
		b.changed = nil
	}
}

func (b *logBuffer) skip(n uint64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.history != nil {
		b.history.Drop(n)
	}
	b.horizon += n
	b.dropped += n
	b.notify()
}

func (b *logBuffer) append(r logRecord) {
	if len(r.Message) > 64<<10 {
		b.skip(1)
		return
	}
	r.Message = loghistory.Redact(r.Message)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.horizon++
	r.Sequence = b.horizon
	if b.history != nil {
		// Use Supervisor receipt time for both delayed process output and API
		// events so midnight rotation never reopens a compressed day.
		b.history.Append(loghistory.Record{Time: time.Now().UnixMilli(), Level: r.Level, Source: r.Source, Message: r.Message})
	}
	b.records = append(b.records, r)
	b.bytes += len(r.Message)
	for len(b.records) > 10000 || b.bytes > 32<<20 {
		b.bytes -= len(b.records[0].Message)
		b.records[0] = logRecord{}
		b.records = b.records[1:]
		b.dropped++
	}
	b.notify()
}

func (b *logBuffer) tail(after *uint64) object {
	b.mu.Lock()
	horizon, dropped := b.horizon, b.dropped
	n := len(b.records)
	var first, last uint64
	if n > 0 {
		first = b.records[0].Sequence
		last = b.records[n-1].Sequence
	}
	rows := append([]logRecord{}, b.records[max(0, n-256):]...)
	b.mu.Unlock()
	budget := 4<<20 - 512
	expected := horizon
	i := len(rows)
	gap := after != nil && *after > horizon
	for i > 0 {
		r := rows[i-1]
		if after != nil && r.Sequence <= *after {
			break
		}
		cost := 6*(len(r.Message)+len(r.Level)) + 256
		if cost > budget {
			encoded, _ := json.Marshal(r)
			cost = len(encoded) + 1
		}
		if cost > budget {
			gap = true
			break
		}
		budget -= cost
		if r.Sequence != expected {
			gap = true
		}
		expected = r.Sequence - 1
		i--
	}
	rows = rows[i:]
	if after != nil {
		gap = gap || expected != *after
	} else {
		gap = gap || expected != 0
	}
	if len(rows) > 0 && (gap || len(rows) < n && after == nil) {
		first = rows[0].Sequence
	}
	return object{"records": rows, "earliest_sequence": optional(first), "latest_sequence": optional(last), "sequence_horizon": optional(horizon), "dropped_total": dropped, "gap": gap}
}

// A runtime adapter can supply process output independently of the Core API.
type logSource interface {
	ProcessLogs(func(uint64, string, string, int64), func(uint64))
}

func (s *Supervisor) drainLogs() {
	r, ok := s.runtime.(logSource)
	if !ok {
		return
	}
	s.mu.Lock()
	id := s.instance
	s.mu.Unlock()
	r.ProcessLogs(func(instance uint64, source, msg string, at int64) {
		if id != instance {
			return
		}
		level := "info"
		if source == "stderr" {
			level = "error"
		}
		// Mihomo process output also carries logrus levels.
		if _, rest, ok := strings.Cut(msg, "level="); ok {
			switch name, _, _ := strings.Cut(rest, " "); name {
			case "debug", "info", "error":
				level = name
			case "warn", "warning":
				level = "warn"
			case "fatal", "panic":
				level = "error"
			}
		}
		s.logs.append(logRecord{Time: at, Source: source, Level: level, Message: msg})
	}, s.logs.skip)
}

func (s *Supervisor) follow(ctx context.Context, after *uint64, reply func(object) error) {
	b := &s.logs
	b.mu.Lock()
	cursor := b.horizon
	if after != nil {
		cursor = *after
	}
	b.mu.Unlock()
	beat := time.NewTicker(10 * time.Second)
	defer beat.Stop()
	for {
		b.mu.Lock()
		if b.changed == nil {
			b.changed = make(chan struct{})
		}
		signal := b.changed
		end := b.horizon
		start, _ := slices.BinarySearchFunc(b.records, cursor+1, func(r logRecord, n uint64) int {
			if r.Sequence < n {
				return -1
			}
			if r.Sequence > n {
				return 1
			}
			return 0
		})
		rows := slices.Clone(b.records[max(start, len(b.records)-256):])
		b.mu.Unlock()
		gap := end < cursor
		previous := cursor
		budget := 4 << 20
		for _, r := range rows {
			budget -= len(r.Message) + 128
			if previous+1 != r.Sequence || budget < 0 {
				gap = true
				break
			}
			previous = r.Sequence
		}
		if gap || previous != end {
			_ = reply(object{"stream": "logs", "item": object{"kind": "gap", "after_sequence": cursor, "latest_sequence": end}})
			return
		}
		for _, r := range rows {
			if reply(object{"stream": "logs", "item": object{"kind": "record", "record": r}}) != nil {
				return
			}
			cursor = r.Sequence
		}
		select {
		case <-ctx.Done():
			return
		case <-s.ctx.Done():
			return
		case <-signal:
		case <-beat.C:
			if reply(object{"stream": "heartbeat"}) != nil {
				return
			}
		}
	}
}
