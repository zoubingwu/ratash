package control

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/state"
)

// A preview belongs to one Supervisor and one immutable state snapshot. tx
// protects the single pending change, including expiry and one-shot consumption.
type pendingChange struct {
	id         string
	expires    time.Time
	timer      *time.Timer
	base, next *state.State
	config     *config.Config
	result     object
}

func (s *Supervisor) preview(in input, change *pendingChange, details object) (object, *failure) {
	details["operation"] = in.op
	details["runtime_generation"] = s.current().Generation
	details["restart_core"] = change != nil && s.applied != nil
	details["changed"] = change != nil
	if change != nil && !in.dryRun {
		if s.pending != nil {
			s.pending.timer.Stop()
		}
		id := uuid.NewString()
		change.id, change.base = id, s.current()
		change.expires = time.Now().Add(5 * time.Minute)
		change.timer = time.AfterFunc(time.Until(change.expires), func() {
			s.tx.Lock()
			defer s.tx.Unlock()
			if s.pending != nil && s.pending.id == id {
				s.pending = nil
			}
		})
		s.pending = change
		details["preflight_id"] = id
		details["expires_at_unix_ms"] = change.expires.UnixMilli()
	}
	return output("preflight", details), nil
}

func (s *Supervisor) applyChange(ctx context.Context, id string) (object, *failure) {
	c := s.pending
	if c == nil || c.id != id {
		return nil, fail("preflight_invalid", "Run a new preflight. This ID is invalid, expired or consumed.")
	}
	s.pending = nil
	c.timer.Stop()
	if time.Now().After(c.expires) || s.current() != c.base {
		return nil, fail("preflight_invalid", "State changed or the preflight expired. Inspect the current state before previewing again.")
	}
	// A different operation may have replaced the service validation cache.
	// Revalidate the exact reviewed candidate before preparing the transaction.
	if err := s.runtime.Validate(ctx, c.config, s.workspace(c.next.Active())); err != nil {
		return nil, configError(err)
	}
	if ctx.Err() != nil || time.Now().After(c.expires) {
		return nil, fail("preflight_invalid", "Preflight expired or was canceled before apply")
	}
	applied, f := s.transact(ctx, c.next, c.config)
	if f != nil {
		return nil, f
	}
	c.result["runtime_apply"] = applied
	return output("rule_mutation", c.result), nil
}
