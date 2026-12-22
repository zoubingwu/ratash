package control

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	ratash "github.com/zoubingwu/ratash"
	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/state"
)

const refreshInterval = 6 * time.Hour

func profile(st *state.State, key string) (*state.Profile, *failure) {
	p, ids := st.Find(key)
	if p != nil {
		return p, nil
	}
	if len(ids) > 0 {
		return nil, &failure{"profile_ambiguous", "The Profile selector is ambiguous", false, candidates("profile", ids, func(id string) string { row, _ := st.Find(id); return row.Name })}
	}
	return nil, fail("profile_not_found", "The Profile was not found")
}

func summary(p *state.Profile, active string) object {
	var last any
	status := "fresh"
	if f := p.LastError; f != nil {
		last = object{"stage": f.Stage, "message": f.Message}
		status = "error"
	}
	out := object{
		"id": p.ID, "name": p.Name, "active": p.ID == active,
		"subscription_url": state.Redact(p.URL), "refresh_state": status,
		"last_success_at_unix_ms": p.Success, "next_refresh_at_unix_ms": p.Next, "last_error": last,
	}
	if u := p.Usage; u != nil {
		if u.Total > 0 {
			out["total_bytes"] = u.Total
		}
		if u.Remaining != nil {
			out["remaining_bytes"] = *u.Remaining
		}
		if u.Expires > 0 {
			out["expires_at_unix_ms"] = u.Expires
		}
	}
	return out
}

func (s *Supervisor) profilePage(in input) object {
	s.mu.Lock()
	st, version := s.st, s.profileVersion
	s.mu.Unlock()
	list := page(st.Profiles, in.offset)
	entries := make([]object, len(list))
	for i, p := range list {
		entries[i] = summary(&p, st.ActiveID)
	}
	return output("profile_page", object{"total": len(st.Profiles), "offset": in.offset, "snapshot_id": version, "profiles": entries})
}

func mutation(action string, p *state.Profile, active string, applied object) object {
	return output("profile_mutation", object{"action": action, "profile": summary(p, active), "runtime_apply": applied})
}

func (s *Supervisor) add(ctx context.Context, in input) (object, *failure) {
	url := in.url
	if !state.ValidURL(url) {
		return nil, fail("invalid_subscription_url", "The Subscription URL is invalid")
	}
	id := uuid.NewString()
	if !s.reserve(id) {
		return nil, refreshBusy()
	}
	defer s.release(id)
	raw, sub, e := state.Download(ctx, url, ratash.Version)
	if e != nil {
		return nil, fail("external_operation_failed", "Profile download failed")
	}
	s.tx.Lock()
	defer s.tx.Unlock()
	st := s.current()
	if in.expected != nil && *in.expected != st.Generation {
		return nil, stale()
	}
	if len(st.Profiles) >= 1000 {
		return nil, fail("external_operation_failed", "The Profile limit was reached")
	}
	if s.connect(ctx) != nil {
		return nil, unavailable("The Core service is unavailable")
	}
	now := time.Now()
	p := state.Profile{
		ID: id, Name: state.Name(url, id, sub.Name), Usage: sub.Usage, URL: url, Revision: 1,
		Success: now.UnixMilli(), Next: now.Add(refreshInterval).UnixMilli(), Selections: []state.Selection{},
	}
	c, e := s.compileRaw(ctx, &p, raw, nil, nil)
	if e != nil {
		s.store.Prune()
		return nil, configError(e)
	}
	next := st.Clone()
	next.Profiles = append(next.Profiles, p)
	var applied object
	var f *failure
	if st.Active() == nil {
		next.ActiveID = id
		next.ActiveRevision = 1
		next.Overrides = &state.RuleOverrides{}
		next.Rules = c.Rules
		next.RulesRevision = 1
	}
	if in.preview {
		return s.profilePreview(ctx, in, "added", next, &next.Profiles[len(next.Profiles)-1], raw, c)
	}
	if next.Profiles[len(next.Profiles)-1].Snapshot, e = s.store.SaveSnapshot(raw); e != nil {
		return nil, internalError()
	}
	if st.Active() == nil {
		applied, f = s.transact(ctx, next, c)
	} else {
		f = s.metadata(next)
	}
	if f != nil {
		return nil, f
	}
	return mutation("added", &p, next.ActiveID, applied), nil
}

func (s *Supervisor) editProfile(ctx context.Context, in input, st *state.State) (object, *failure) {
	p, f := profile(st, in.profile)
	if f != nil {
		return nil, f
	}
	next := st.Clone()
	if in.op == "profile_remove" {
		if p.ID == st.ActiveID {
			return nil, fail("profile_active", "The Active Profile cannot be removed")
		}
		next.Profiles = slices.DeleteFunc(next.Profiles, func(row state.Profile) bool { return row.ID == p.ID })
		if f = s.metadata(next); f != nil {
			return nil, f
		}
		wake(s.refreshWake)
		return mutation("removed", p, next.ActiveID, nil), nil
	}
	if p.ID == st.ActiveID {
		if in.preview {
			return s.preview(ctx, in, nil, object{"action": "activated", "profile": summary(p, p.ID)})
		}
		return mutation("activated", p, p.ID, applyResult("not_required", 0, st.Generation, recovery("not_required", 0))), nil
	}
	next.ActiveID = p.ID
	if next.ActiveRevision == ^uint64(0) {
		return nil, internalError()
	}
	next.ActiveRevision++
	raw, e := s.store.Snapshot(p)
	if e != nil {
		return nil, internalError()
	}
	c, e := s.compileProfile(ctx, next, p, raw)
	if e != nil {
		return nil, configError(e)
	}
	if in.preview {
		return s.profilePreview(ctx, in, "activated", next, next.Active(), nil, c)
	}
	applied, f := s.transact(ctx, next, c)
	if f != nil {
		return nil, f
	}
	return mutation("activated", p, p.ID, applied), nil
}

func wake(ch chan struct{}) {
	select {
	case ch <- struct{}{}:
	default:
	}
}

func refreshBusy() *failure {
	return &failure{"operation_unavailable", "A Profile Refresh is already in progress", true, nil}
}

func (s *Supervisor) reserve(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.refreshes) >= 2 || s.refreshes[id] {
		return false
	}
	s.refreshes[id] = true
	return true
}

func (s *Supervisor) release(id string) {
	s.mu.Lock()
	delete(s.refreshes, id)
	s.mu.Unlock()
	wake(s.refreshWake)
}

func (s *Supervisor) refresh(ctx context.Context, in input) (object, *failure) {
	captured := s.current()
	p, f := profile(captured, in.profile)
	if f != nil {
		return nil, f
	}
	if !s.reserve(p.ID) {
		return nil, refreshBusy()
	}
	defer s.release(p.ID)
	return s.download(ctx, captured, p, in)
}

func (s *Supervisor) download(ctx context.Context, captured *state.State, p *state.Profile, in input) (object, *failure) {
	raw, sub, downloadErr := state.Download(ctx, p.URL, ratash.Version)
	s.tx.Lock()
	defer s.tx.Unlock()
	st := s.current()
	existing, _ := st.Find(p.ID)
	if in.expected != nil && *in.expected != st.Generation || existing == nil || existing.Revision != p.Revision || st.ActiveID == p.ID && captured.ActiveRevision != st.ActiveRevision {
		return nil, stale()
	}
	now := time.Now()
	nextAt := now.Add(refreshInterval).UnixMilli()
	failed := func(stage string, f *failure) (object, *failure) {
		if in.preview {
			return nil, f
		}
		copy := st.Clone()
		old, _ := copy.Find(p.ID)
		old.Next = nextAt
		old.LastError = &state.Failure{Stage: stage, Message: f.Message}
		if e := s.metadata(copy); e != nil {
			return nil, e
		}
		return nil, f
	}
	if downloadErr != nil {
		return failed("download", fail("external_operation_failed", "Profile download failed"))
	}
	next := st.Clone()
	updated, _ := next.Find(p.ID)
	updated.Usage = sub.Usage
	updated.Success = now.UnixMilli()
	updated.Next = nextAt
	updated.LastError = nil
	if updated.Revision == ^uint64(0) {
		return failed("validate", internalError())
	}
	updated.Revision++
	c, e := s.compileProfile(ctx, next, updated, raw)
	if e != nil {
		return failed("validate", configError(e))
	}
	if in.preview {
		return s.profilePreview(ctx, in, "refreshed", next, updated, raw, c)
	}
	if updated.Snapshot, e = s.store.SaveSnapshot(raw); e != nil {
		return failed("validate", internalError())
	}
	if p.ID == st.ActiveID {
		if _, f := s.transact(ctx, next, c); f != nil {
			return failed("apply", f)
		}
	} else if f := s.metadata(next); f != nil {
		return nil, f
	}
	return output("status", s.Status()), nil
}

// Manual and scheduled work reserve the same slots through transaction
// completion. With no Profiles there is no refresh timer.
func (s *Supervisor) refreshLoop() {
	for s.ctx.Err() == nil {
		s.mu.Lock()
		st := s.st
		var due *state.Profile
		if len(s.refreshes) < 2 {
			for i := range st.Profiles {
				p := &st.Profiles[i]
				if !s.refreshes[p.ID] && (due == nil || p.Next < due.Next) {
					due = p
				}
			}
		}
		s.mu.Unlock()
		var timer <-chan time.Time
		if due != nil {
			wait := time.Until(time.UnixMilli(due.Next))
			if wait <= 0 {
				if s.reserve(due.ID) {
					s.workers.Go(func() {
						defer s.release(due.ID)
						_, f := s.download(s.ctx, st, due, input{})
						if f != nil && f.Code == "internal" {
							select {
							case <-time.After(time.Minute):
							case <-s.ctx.Done():
							}
						}
					})
				}
				continue
			}
			timer = time.After(wait)
		}
		select {
		case <-s.ctx.Done():
			return
		case <-s.refreshWake:
		case <-timer:
		}
	}
}

// Only the most recent activation may wait behind an in-progress switch.
func (s *Supervisor) beginActivation() bool {
	s.mu.Lock()
	if !s.activating {
		s.activating = true
		s.mu.Unlock()
		return true
	}
	if s.nextActivation != nil {
		s.nextActivation <- false
	}
	turn := make(chan bool, 1)
	s.nextActivation = turn
	s.mu.Unlock()
	return <-turn
}

func (s *Supervisor) endActivation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.nextActivation != nil {
		s.nextActivation <- true
		s.nextActivation = nil
	} else {
		s.activating = false
	}
}

func (s *Supervisor) compileProfile(ctx context.Context, next *state.State, p *state.Profile, raw []byte) (*config.Config, error) {
	if p.ID != next.ActiveID {
		return s.compileRaw(ctx, p, raw, nil, nil)
	}
	if next.Overrides == nil {
		return s.compileRaw(ctx, p, raw, next.Rules, nil)
	}
	c, err := s.compileRaw(ctx, p, raw, nil, next.Overrides.Edits)
	if err != nil {
		return nil, err
	}
	if !slices.Equal(c.Rules, next.Rules) {
		if next.RulesRevision == ^uint64(0) {
			return nil, state.ErrCorrupt
		}
		next.RulesRevision++
		next.Rules = c.Rules
	}
	return c, nil
}
