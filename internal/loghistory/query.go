package loghistory

import (
	"bufio"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"time"
)

const stamp = "2006-01-02 15:04:05.000-07:00"

type Query struct {
	Since  int64  `json:"since"`
	Until  int64  `json:"until"`
	Level  string `json:"level"`
	Filter string `json:"filter"`
	Limit  int    `json:"limit"`
	Offset int    `json:"offset"`
}

func (q Query) Valid() bool {
	return q.Since >= 0 && q.Until > q.Since && q.Until <= 253402300799999 && (q.Level == "" || priority(q.Level) >= 0) && len(q.Filter) <= 1024 && q.Limit > 0 && q.Limit <= 2000 && q.Offset >= 0
}

type Result struct {
	Policy
	losses
	Directory string    `json:"directory,omitempty"`
	Bytes     int64     `json:"bytes"`
	Offset    int       `json:"offset"`
	Since     int64     `json:"since_unix_ms,omitempty"`
	Until     int64     `json:"until_unix_ms,omitempty"`
	Earliest  int64     `json:"earliest_unix_ms,omitempty"`
	Latest    int64     `json:"latest_unix_ms,omitempty"`
	Gap       bool      `json:"gap"`
	Reasons   []string  `json:"gap_reasons"`
	Truncated bool      `json:"truncated"`
	Next      *int      `json:"next_offset,omitempty"`
	Records   *[]Record `json:"records,omitempty"`
	Stats     *Stats    `json:"stats,omitempty"`
}

func (r *Result) gap(reason string) {
	r.Gap = true
	if !slices.Contains(r.Reasons, reason) {
		r.Reasons = append(r.Reasons, reason)
	}
}

type snapshot struct {
	logFile
	file *os.File
}

// Pin the inodes and byte lengths, then release the writer while scanning.
func (s *Store) snapshot(q Query, status bool, r *Result) []snapshot {
	s.disk.Lock()
	defer s.disk.Unlock()
	s.flush(time.Now())
	r.Policy, r.losses = s.policy, s.loss
	if s.invalid {
		r.gap("invalid_settings")
	}
	if !r.Enabled {
		r.gap("disabled")
	}
	if !status && r.Changed >= q.Since && r.Changed != 0 {
		r.gap("policy_changed")
	}
	if r.Last >= q.Since && r.Last != 0 && (status || r.First < q.Until) {
		r.gap("record_loss")
	}
	if !status && (q.Level != "" && priority(q.Level) < priority(r.Minimum) || q.Level == "" && priority(r.Minimum) > 1) {
		r.gap("level_excluded")
	}
	files, err := s.files()
	if err != nil {
		r.gap("storage_unavailable")
		return nil
	}
	first, last := time.UnixMilli(q.Since).Format(time.DateOnly), time.UnixMilli(q.Until-1).Format(time.DateOnly)
	var result []snapshot
	for i, f := range files {
		r.Bytes += f.size
		if !status && (f.day < first || f.day > last) {
			continue
		}
		if i > 0 && f.day == files[i-1].day {
			r.gap("duplicate_day")
			continue
		}
		if len(result) >= 92 {
			r.gap("file_limit")
			break
		}
		handle, err := os.Open(f.path)
		if err != nil {
			r.gap("read_error")
			continue
		}
		result = append(result, snapshot{f, handle})
	}
	return result
}

func (f snapshot) scan(ctx context.Context, visit func(Record)) error {
	var reader io.Reader = io.LimitReader(f.file, f.size)
	if f.compressed {
		gz, err := gzip.NewReader(reader)
		if err != nil {
			return err
		}
		defer gz.Close()
		reader = gz
	}
	scan := bufio.NewScanner(reader)
	scan.Buffer(make([]byte, 64<<10), 256<<10)
	var invalid bool
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		r, ok := parse(scan.Text())
		if !ok {
			invalid = true
			continue
		}
		visit(r)
	}
	if invalid {
		return os.ErrInvalid
	}
	return scan.Err()
}

func parse(line string) (Record, bool) {
	if len(line) <= len(stamp) {
		return Record{}, false
	}
	t, err := time.Parse(stamp, line[:len(stamp)])
	if err != nil || !strings.HasPrefix(line[len(stamp):], " [") {
		return Record{}, false
	}
	level, tail, ok := strings.Cut(line[len(stamp)+2:], "] [")
	level = strings.ToLower(level)
	if !ok || priority(level) < 0 {
		return Record{}, false
	}
	source, msg, ok := strings.Cut(tail, "] ")
	switch source {
	case "core_api", "stdout", "stderr", "supervisor":
	default:
		return Record{}, false
	}
	return Record{t.UnixMilli(), level, source, msg}, ok
}

var ErrBusy = errors.New("history query limit reached")

func (s *Store) Read(ctx context.Context, kind string, q Query) (Result, error) {
	select {
	case s.readers <- struct{}{}:
		defer func() { <-s.readers }()
	default:
		return Result{}, ErrBusy
	}
	status := kind == "log_status"
	r := Result{Reasons: []string{}}
	var rows []Record
	switch kind {
	case "log_status":
		r.Directory = s.dir
		q = Query{}
	case "log_stats":
		r.Stats = newStats()
	default:
		rows = []Record{}
		r.Records = &rows
	}
	if !status {
		r.Since, r.Until, r.Offset = q.Since, q.Until, q.Offset
	}
	files := s.snapshot(q, status, &r)
	defer func() {
		for _, f := range files {
			f.file.Close()
		}
	}()
	count, budget := 0, 4<<20
	var previous string
	var stopped, interrupted bool
	var first, last int64
	for _, f := range files {
		day, _ := time.Parse(time.DateOnly, f.day)
		if previous != "" && day.AddDate(0, 0, -1).Format(time.DateOnly) != previous {
			r.gap("missing_day")
		}
		previous = f.day
		err := f.scan(ctx, func(row Record) {
			if first == 0 || row.Time < first {
				first = row.Time
			}
			last = max(last, row.Time)
			if !status && row.Time >= q.Until {
				return
			}
			if !status && row.Source == "supervisor" {
				switch row.Message {
				case "Supervisor started", "Supervisor stopping":
					if row.Time >= q.Since {
						r.gap("supervisor_transition")
					}
					stopped = row.Message == "Supervisor stopping"
				case "Core log stream disconnected", "Core log stream connected", "Core instance interrupted":
					interrupted = row.Message != "Core log stream connected"
					if row.Time >= q.Since {
						r.gap("stream_interrupted")
					}
				case "Log policy changed":
					if row.Time >= q.Since {
						r.gap("policy_changed")
					}
				}
			}
			if row.Time < q.Since {
				return
			}
			if r.Earliest == 0 || row.Time < r.Earliest {
				r.Earliest = row.Time
			}
			r.Latest = max(row.Time, r.Latest)
			if status || r.Truncated || q.Level != "" && row.Level != q.Level || q.Filter != "" && !strings.Contains(strings.ToLower(row.Message), q.Filter) {
				return
			}
			if r.Stats != nil {
				r.Stats.add(row)
				return
			}
			count++
			if count <= q.Offset {
				return
			}
			budget -= 256 + 6*len(row.Message)
			if len(rows) >= q.Limit || budget < 0 {
				r.Truncated = true
				next := q.Offset + len(rows)
				r.Next = &next
				return
			}
			rows = append(rows, row)
		})
		if err != nil {
			if ctx.Err() != nil {
				return Result{}, ctx.Err()
			}
			r.gap("read_error")
		}
	}
	if r.Earliest == 0 {
		r.gap("empty")
	}
	if !status {
		if stopped {
			r.gap("supervisor_offline")
		}
		if interrupted {
			r.gap("stream_interrupted")
		}
		if last != 0 && q.Since > last {
			r.gap("after_last_record")
		}
		if first != 0 && q.Since < first {
			r.gap("before_first_record")
		}
		if q.Until > time.Now().UnixMilli()+1 {
			r.gap("future")
		}
		if previous != "" && previous < time.UnixMilli(q.Until-1).Format(time.DateOnly) {
			r.gap("missing_day")
		}
	}
	if r.Stats != nil {
		r.Stats.finish()
	}
	return r, nil
}
