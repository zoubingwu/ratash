package control

import (
	"context"
	"maps"
	"time"

	"github.com/google/uuid"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

// A preview belongs to one Supervisor and one immutable state snapshot. tx
// protects the single pending change, including expiry and one-shot consumption.
type pendingChange struct {
	checkHost  string
	selection  *input
	snapshot   uint64
	id         string
	expires    time.Time
	timer      *time.Timer
	base, next *state.State
	config     *config.Config
	result     object
	profile    *state.Profile
	raw        []byte
}

func (s *Supervisor) profilePreview(ctx context.Context, in input, action string, next *state.State, p *state.Profile, raw []byte, cfg *config.Config) (object, *failure) {
	result := object{"action": action, "profile": summary(p, next.ActiveID)}
	c := &pendingChange{next: next, profile: p, raw: raw, config: cfg, result: result}
	return s.preview(ctx, in, c, maps.Clone(result))
}

func (c *pendingChange) active() bool {
	return c.profile == nil || c.profile.ID == c.next.ActiveID
}

func (s *Supervisor) preview(ctx context.Context, in input, change *pendingChange, details object) (object, *failure) {
	details["operation"] = in.op
	details["runtime_generation"] = s.current().Generation
	details["restart_core"] = change != nil && change.selection == nil && change.active() && s.applied != nil
	details["start_core"] = change != nil && change.selection == nil && change.active() && s.applied == nil
	details["changed"] = change != nil
	if change != nil && change.active() {
		change.checkHost = in.checkHost
		if change.selection != nil {
			if err := s.runtime.Validate(ctx, change.config, s.workspace(change.next.Active())); err != nil {
				return nil, configError(err)
			}
		}
		rows, f := s.checkRoutes(ctx, change)
		if f != nil {
			return nil, f
		}
		details["checks"] = rows
	}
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
	p := c.next.Active()
	if c.profile != nil {
		p = c.profile
	}
	if c.raw != nil {
		if !s.reserve(p.ID) {
			return nil, refreshBusy()
		}
		defer s.release(p.ID)
	}
	if err := s.runtime.Validate(ctx, c.config, s.workspace(p)); err != nil {
		return nil, configError(err)
	}
	if c.active() {
		if _, f := s.checkRoutes(ctx, c); f != nil {
			return nil, f
		}
	}
	if ctx.Err() != nil || time.Now().After(c.expires) {
		return nil, fail("preflight_invalid", "Preflight expired or was canceled before apply")
	}
	if c.selection != nil {
		s.mu.Lock()
		valid := s.view != nil && s.view.Snapshot == c.snapshot
		s.mu.Unlock()
		if !valid {
			return nil, fail("preflight_invalid", "The Proxy Group changed. Preview the Node again.")
		}
		return s.selectNode(ctx, *c.selection, c.base)
	}
	if c.raw != nil {
		snapshot, err := s.store.SaveSnapshot(c.raw)
		if err != nil {
			return nil, internalError()
		}
		p.Snapshot = snapshot
	}
	if !c.active() {
		if f := s.metadata(c.next); f != nil {
			return nil, f
		}
		return output("profile_mutation", c.result), nil
	}
	applied, f := s.transact(ctx, c.next, c.config)
	if f != nil {
		return nil, f
	}
	c.result["runtime_apply"] = applied
	if c.profile != nil {
		return output("profile_mutation", c.result), nil
	}
	return output("rule_mutation", c.result), nil
}

func (s *Supervisor) checkRoutes(ctx context.Context, c *pendingChange) ([]mihomo.Check, *failure) {
	probe, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var requiredGroup string
	if c.selection != nil {
		requiredGroup = c.selection.group
	}
	rows, err := s.runtime.CheckRoutes(probe, c.config, c.next.Active().Selections, requiredGroup, c.checkHost)
	hosts := mihomo.CheckHosts(c.checkHost)
	if err != nil || probe.Err() != nil || len(rows) != len(hosts) {
		return nil, &failure{Code: "connectivity_failed", Message: "The temporary Core could not complete the network checks. No change was applied.", Details: object{"stage": "connectivity", "failure_category": "trial_incomplete", "checks": rows}}
	}
	ok := true
	for i, row := range rows {
		ok = ok && row.Host == hosts[i] && row.Passed
	}
	if !ok {
		return nil, &failure{Code: "connectivity_failed", Message: "The candidate did not pass the network checks. No change was applied.", Details: object{"stage": "connectivity", "checks": rows}}
	}
	return rows, nil
}
