// Package loghistory keeps the Supervisor's local, redacted event archive.
package loghistory

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/zoubingwu/ratash/internal/state"
)

type Policy struct {
	Enabled bool   `json:"enabled"`
	Days    int    `json:"days"`
	MaxMB   int    `json:"max_mb"`
	Minimum string `json:"minimum"`
}

func (p Policy) Valid() bool {
	return p.Days >= 1 && p.Days <= 90 && p.MaxMB >= 1 && p.MaxMB <= 10240 && priority(p.Minimum) >= 0
}

func priority(level string) int {
	switch level {
	case "debug":
		return 0
	case "info":
		return 1
	case "warn":
		return 2
	case "error":
		return 3
	}
	return -1
}

type Record struct {
	Time    int64  `json:"timestamp_unix_ms"`
	Level   string `json:"level"`
	Source  string `json:"source"`
	Message string `json:"message"`
}

type losses struct {
	Dropped uint64 `json:"dropped_total"`
	Errors  uint64 `json:"write_errors"`
	Changed int64  `json:"policy_changed_unix_ms,omitempty"`
	First   int64  `json:"first_loss_unix_ms,omitempty"`
	Last    int64  `json:"last_loss_unix_ms,omitempty"`
}

type Store struct {
	dir, policyPath, lossPath string
	stop, done                chan struct{}
	wake                      chan struct{}
	readers                   chan struct{}

	// Only producers and the batch swap take mu. Disk work never holds it.
	mu      sync.Mutex
	policy  Policy
	pending []Record
	bytes   int
	lost    uint64
	lostAt  int64

	// Serialize file replacement, configuration, flush and snapshot creation.
	disk        sync.Mutex
	loss, saved losses
	invalid     bool
	day         string
}

func Open(root string) *Store {
	s := &Store{
		dir:        filepath.Join(root, "logs"),
		policyPath: filepath.Join(root, "log-policy.json"),
		lossPath:   filepath.Join(root, "log-loss.json"),
		stop:       make(chan struct{}),
		done:       make(chan struct{}),
		wake:       make(chan struct{}, 1),
		readers:    make(chan struct{}, 2),
		policy:     Policy{false, 7, 500, "info"},
	}
	if err := load(s.policyPath, &s.policy); errors.Is(err, os.ErrNotExist) {
		s.policy.Enabled = true
	} else if err != nil || !s.policy.Valid() {
		// Never silently re-enable a user's disabled archive on a settings error.
		s.policy = Policy{false, 7, 500, "info"}
		s.invalid = true
	}
	if err := load(s.lossPath, &s.loss); err != nil && !errors.Is(err, os.ErrNotExist) {
		s.failure(0)
	}
	s.saved = s.loss
	go s.run()
	return s
}

func load(path string, v any) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > 4096 {
		return os.ErrInvalid
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func save(path string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return state.Atomic(path, b)
}

func (s *Store) Close() {
	close(s.stop)
	<-s.done
}

func (s *Store) Drop(n uint64) {
	s.mu.Lock()
	if s.policy.Enabled && n > 0 {
		if s.lost == 0 {
			s.lostAt = time.Now().UnixMilli()
		}
		s.lost += n
	}
	s.mu.Unlock()
}

func (s *Store) Append(r Record) {
	s.mu.Lock()
	defer s.mu.Unlock()
	rank := priority(r.Level)
	if !s.policy.Enabled || rank < priority(s.policy.Minimum) {
		return
	}
	// Reserve increasingly large portions of both budgets for higher levels.
	count := len(s.pending)
	size := s.bytes + len(r.Message)
	if len(r.Message) > 64<<10 || count >= [...]int{512, 1536, 1920, 2048}[rank] || size > [...]int{1, 3, 5, 6}[rank]<<20 {
		if s.lost == 0 {
			s.lostAt = r.Time
		}
		s.lost++
		return
	}
	s.pending = append(s.pending, r)
	s.bytes = size
	if count >= 255 || size >= 256<<10 {
		select {
		case s.wake <- struct{}{}:
		default:
		}
	}
}

func (s *Store) run() {
	defer close(s.done)
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		s.disk.Lock()
		s.flush(time.Now())
		s.disk.Unlock()
		select {
		case <-s.stop:
			s.disk.Lock()
			s.flush(time.Now())
			s.disk.Unlock()
			return
		case <-tick.C:
		case <-s.wake:
		}
	}
}

func (s *Store) failure(n int) {
	s.loss.Errors++
	s.loss.Dropped += uint64(n)
	s.loss.Last = time.Now().UnixMilli()
}

func (s *Store) flush(now time.Time) {
	s.mu.Lock()
	rows, lost, lostAt := s.pending, s.lost, s.lostAt
	s.pending, s.bytes, s.lost = nil, 0, 0
	s.mu.Unlock()
	if lost > 0 {
		if s.loss.First == 0 {
			s.loss.First = lostAt
		}
		s.loss.Dropped += lost
		s.loss.Last = now.UnixMilli()
	}
	day := now.Format(time.DateOnly)
	if len(rows) > 0 || day != s.day {
		if err := s.ensure(); err != nil {
			s.failure(len(rows))
		} else {
			for len(rows) > 0 {
				date := time.UnixMilli(rows[0].Time).Format(time.DateOnly)
				n := 1
				for n < len(rows) && time.UnixMilli(rows[n].Time).Format(time.DateOnly) == date {
					n++
				}
				if err := s.write(date, rows[:n]); err != nil {
					s.failure(n)
				}
				rows = rows[n:]
			}
			if err := s.maintain(now); err != nil {
				s.failure(0)
			} else {
				s.day = day
			}
		}
	}
	if s.loss.First == 0 {
		s.loss.First = s.loss.Last
	}
	if s.loss != s.saved {
		if save(s.lossPath, s.loss) == nil {
			s.saved = s.loss
		} else {
			s.failure(0)
		}
	}
}

func (s *Store) ensure() error {
	if err := os.Mkdir(s.dir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return err
	}
	info, err := os.Lstat(s.dir)
	if err != nil || !info.IsDir() {
		return os.ErrPermission
	}
	if info.Mode().Perm() != 0700 {
		return os.Chmod(s.dir, 0700)
	}
	return nil
}

func (s *Store) Configure(changes map[string]any) (Policy, error) {
	s.disk.Lock()
	defer s.disk.Unlock()
	p := s.policy
	raw, err := json.Marshal(changes)
	if err != nil || json.Unmarshal(raw, &p) != nil || !p.Valid() {
		return Policy{}, os.ErrInvalid
	}
	if err := save(s.policyPath, p); err != nil {
		return Policy{}, err
	}
	if p.Enabled != s.policy.Enabled || p.Minimum != s.policy.Minimum {
		s.loss.Changed = time.Now().UnixMilli()
	}
	s.mu.Lock()
	s.policy = p
	s.mu.Unlock()
	s.invalid = false
	s.day = ""
	s.flush(time.Now())
	return p, nil
}

func (s *Store) Clear() error {
	s.disk.Lock()
	defer s.disk.Unlock()
	if err := s.ensure(); err != nil {
		return err
	}
	s.mu.Lock()
	s.pending, s.bytes, s.lost = nil, 0, 0
	s.mu.Unlock()
	if err := s.removeStage(); err != nil {
		return err
	}
	files, err := s.files()
	if err != nil {
		return err
	}
	for _, f := range files {
		if err := os.Remove(f.path); err != nil {
			return err
		}
	}
	if err := os.Remove(s.lossPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.loss, s.saved = losses{}, losses{}
	return nil
}

func (s *Store) write(day string, rows []Record) error {
	path := filepath.Join(s.dir, day+".log")
	// A clock change may revisit a day that is already sealed.
	if _, err := os.Lstat(path + ".gz"); !errors.Is(err, os.ErrNotExist) {
		return os.ErrExist
	}
	if info, err := os.Lstat(path); err == nil {
		if !info.Mode().IsRegular() {
			return os.ErrPermission
		}
		if info.Mode().Perm()&0077 != 0 {
			if err := os.Chmod(path, 0600); err != nil {
				return err
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	var b strings.Builder
	for _, r := range rows {
		b.WriteString(time.UnixMilli(r.Time).Format(stamp))
		b.WriteString(" [" + strings.ToUpper(r.Level) + "] [" + r.Source + "] ")
		b.WriteString(redact(r.Message))
		b.WriteByte('\n')
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(b.String())
	return errors.Join(err, f.Close())
}
