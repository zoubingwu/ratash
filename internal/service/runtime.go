package service

import (
	"context"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
)

type ownerSession struct {
	*server
	ep                config.Endpoint
	current, previous *bundle
	child             *process
	instance          uint64
	attempts          int
	retry             *time.Timer
	logs              logQueue
}

func (s *ownerSession) status() *status {
	st := &status{Attempts: s.attempts, Pending: s.retry != nil}
	if s.child.alive() {
		st.PID = s.child.PID
		st.Instance = s.instance
	} else if s.child != nil {
		st.Pending = true
	}
	if st.Pending {
		st.BackoffMS = 1000 << st.Attempts
	}
	return st
}
func (s *ownerSession) schedule() {
	if s.current != nil && s.attempts < 3 {
		s.retry = time.NewTimer(time.Second << s.attempts)
	}
}

func (s *ownerSession) execute(ctx context.Context, op operation) error {
	var b *bundle
	switch op.Operation {
	case "status":
		return nil
	case "stop":
		return s.stop()
	case "prepare":
		_, e := s.geo.check(ctx, op.Needs, false)
		return e
	case "recover":
		key := runtimeKey{op.Generation, op.Digest}
		for _, candidate := range []*bundle{s.current, s.previous} {
			if candidate != nil && candidate.key == key {
				b = candidate
				break
			}
		}
		if b == nil {
			return errInvalid
		}
		if b == s.current && s.child.alive() && s.child.Start == processStart(s.child.PID) {
			// A candidate rejected before the controlled stop left this
			// generation live. The Supervisor will confirm Core readiness.
			return nil
		}
	case "apply":
		b = op.candidate
		if b == nil {
			return errInvalid
		}
		defer func() {
			if b != s.current && b != s.previous {
				b.remove()
			}
		}()
		if e := b.stage(ctx, s.server); e != nil {
			return e
		}
	default:
		return errInvalid
	}
	if e := b.verify(s.ep); e != nil {
		return e
	}
	if e := preflight(); e != nil {
		return e
	}
	if e := s.stop(); e != nil {
		return e
	}
	if e := s.spawn(ctx, b); e != nil {
		return e
	}
	if b != s.current {
		if s.previous != b {
			s.previous.remove()
		}
		s.previous, s.current = s.current, b
	}
	return nil
}

func (s *ownerSession) start(ctx context.Context, b *bundle) error {
	if b == nil || s.child != nil {
		return ErrUnavailable
	}
	if e := b.verify(s.ep); e != nil {
		return e
	}
	if e := preflight(); e != nil {
		return e
	}
	return s.spawn(ctx, b)
}

func (s *ownerSession) spawn(parent context.Context, b *bundle) error {
	ctx, cancel := context.WithTimeout(parent, 10*time.Second)
	defer cancel()
	instance, e := s.reserve(false)
	if e != nil {
		return e
	}
	p, e := launch(ctx, b, instance, &s.logs)
	if e != nil {
		return e
	}
	s.child = p
	client := mihomo.New(s.ep.Path, s.ep.Secret)
	defer client.Close()
	for ctx.Err() == nil && p.alive() {
		if client.Ready(ctx) == nil {
			if e = grantController(s.ep.Path, s.uid); e != nil {
				break
			}
			if e = s.geo.mark(b.selection); e != nil {
				break
			}
			if !p.alive() || p.Start != processStart(p.PID) {
				break
			}
			s.instance = instance
			s.attempts = 0
			return nil
		}
		select {
		case <-ctx.Done():
		case <-p.done:
		case <-time.After(40 * time.Millisecond):
		}
	}
	if err := s.reap(); err != nil {
		return err
	}
	return ErrUnavailable
}

func (s *ownerSession) reap() error {
	if e := s.child.stop(); e != nil {
		return e
	}
	s.child = nil
	s.instance = 0
	return removeController(s.ep.Path, s.uid)
}

func (s *ownerSession) stop() error {
	if s.retry != nil {
		s.retry.Stop()
		s.retry = nil
	}
	s.attempts = 0
	return s.reap()
}
