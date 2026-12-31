// Package control owns the Supervisor, application operations and live views.
package control

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/conninfo"
	"github.com/zoubingwu/ratash/internal/loghistory"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

// Runtime is the only port allowed to change the Managed Core.
type Runtime interface {
	Endpoint() config.Endpoint
	Validate(context.Context, *config.Config, string) error
	CheckRoutes(context.Context, *config.Config, []state.Selection, string, string) ([]mihomo.Check, error)
	Apply(context.Context, *config.Config, string, uint64) error
	Stop(context.Context) error
	Close() error
	Status(context.Context) (uint64, error)
	PID() int
	Restart() (bool, int, int64)
}

var ErrPermission = errors.New("TUN capability is unavailable for the Managed Core")
var ErrUnsupported = errors.New("TUN is unsupported on this platform")

type InstanceIdentity struct {
	Started              int64
	PID                  int
	Profile              *string
	Endpoint             string
	Generation, Instance uint64
}

func (s *Supervisor) Identity() InstanceIdentity {
	s.mu.Lock()
	defer s.mu.Unlock()
	id := InstanceIdentity{Started: s.started.UnixMilli(), PID: s.pid, Endpoint: s.controller, Generation: s.st.Generation, Instance: s.instance}
	if p := s.st.Active(); p != nil {
		id.Profile = &p.ID
	}
	return id
}

func (s *Supervisor) IdentityChanged() <-chan struct{} { return s.identityChanged }

type Supervisor struct {
	activating         bool
	nextActivation     chan bool
	diagnostics        []Diagnostic
	diagnosticSequence uint64
	controller         string
	identityChanged    chan struct{}
	ctx                context.Context
	cancel             context.CancelFunc
	workers            sync.WaitGroup
	maintenance        sync.Once
	startupErr         error
	started            time.Time
	root               string
	store              *state.Store
	open               func(context.Context) (Runtime, error)

	// tx serializes candidate producers. Network and disk work never hold mu.
	tx              sync.Mutex
	transferred     bool
	pending         *pendingChange
	generationFloor uint64
	runtime         Runtime
	core            *mihomo.Client
	applied         *config.Config
	stopWorkers     context.CancelFunc

	mu              sync.Mutex
	st              *state.State
	profileVersion  uint64
	refreshes       map[string]bool
	refreshWake     chan struct{}
	apply           object
	health          map[string]bool
	pid             int
	instance        uint64
	restart         object
	restore         int
	view            *mihomo.Catalog
	probes          probeQueue
	probeGeneration uint64
	subscribers     map[*subscription]bool
	telemetry       telemetry
	tailnet         conninfo.Directory
	logs            logBuffer
}

func Open(parent context.Context, root string, open func(context.Context) (Runtime, error)) (*Supervisor, error) {
	store, e := state.Open(filepath.Join(root, "state"))
	if e != nil {
		return nil, e
	}
	st, e := store.Load()
	if e != nil {
		return nil, e
	}
	return startSupervisor(parent, root, open, store, st, nil)
}

func startSupervisor(parent context.Context, root string, open func(context.Context) (Runtime, error), store *state.Store, st *state.State, adopt *Adoption) (*Supervisor, error) {
	ctx, cancel := context.WithCancel(parent)
	s := &Supervisor{ctx: ctx, cancel: cancel, started: time.Now(), root: root, store: store, open: open, st: st, profileVersion: 1, refreshes: map[string]bool{}, refreshWake: make(chan struct{}, 1), health: map[string]bool{}, subscribers: map[*subscription]bool{}}

	s.identityChanged = make(chan struct{}, 1)
	var e error
	s.generationFloor, e = store.Recover(st.Generation)
	if e != nil {
		cancel()
		return nil, e
	}
	s.logs.history = loghistory.Open(root)
	s.event("info", "Supervisor started")
	if adopt != nil {
		s.runtime, s.applied = adopt.runtime, adopt.compiled
		ep := s.runtime.Endpoint()
		s.core = mihomo.New(ep.Path, ep.Secret)
		s.setInstance(adopt.instance)
		// Keep live selections, including automatic group choices.
		s.startWorkers(true, selectionAttempts)
	} else if p := st.Active(); p != nil {
		raw, err := store.Snapshot(p)
		if err != nil || !config.MatchesState(st, store.Snapshot, raw) {
			cancel()
			s.logs.history.Close()
			return nil, state.ErrCorrupt
		}
		if st.Overrides == nil && st.LocalID == "" {
			st.MigrateRules(config.InferEdits(raw, st.Rules))
		}
		if s.startupErr = s.restoreRuntime(ctx); s.startupErr != nil {
			// Keep IPC available so a failed connection can still be disconnected.
			s.mu.Lock()
			s.setHealth("runtime_recovery", true)
			s.mu.Unlock()
			s.maintenance.Do(func() { s.workers.Go(s.maintain) })
		}
	}
	s.workers.Go(s.refreshLoop)
	return s, nil
}

// StartupError reports the initial attempt to the requesting CLI while the
// Supervisor continues to reconcile the saved connection request.
func (s *Supervisor) StartupError() error { return s.startupErr }

// Called at startup or under tx. A replacement service session has a new
// controller and secret. Never replay a candidate built for the old session.
func (s *Supervisor) restoreRuntime(ctx context.Context) error {
	if s.pending != nil {
		s.pending.timer.Stop()
		s.pending = nil
	}
	if s.runtime != nil {
		s.pause()
		s.core.Close()
		s.runtime.Close()
		s.runtime, s.core, s.applied = nil, nil, nil
	}
	st := s.current()
	// A failed rollback can leave a prepared generation behind.
	floor, err := s.store.Recover(st.Generation)
	if err != nil {
		return err
	}
	s.generationFloor = max(s.generationFloor, floor)
	next := st.Clone()
	c, err := s.compile(ctx, next)
	if err != nil {
		return err
	}
	if _, failure := s.transact(ctx, next, c); failure != nil {
		return failure
	}
	return nil
}

func (s *Supervisor) Close() error {
	s.cancel()
	s.workers.Wait()
	defer func() {
		s.event("info", "Supervisor stopping")
		s.logs.history.Close()
	}()
	s.tx.Lock()
	defer s.tx.Unlock()
	if s.pending != nil {
		s.pending.timer.Stop()
		s.pending = nil
	}
	if s.runtime == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var err error
	if s.transferred {
		s.event("info", "Core ownership transferred")
	} else if err = s.runtime.Stop(ctx); err != nil {
		s.event("error", "Core stop failed")
	} else {
		s.event("info", "Core stopped")
	}
	s.drainLogs()
	s.core.Close()
	return errors.Join(err, s.runtime.Close())
}

func (s *Supervisor) connect(ctx context.Context) error {
	if s.runtime != nil {
		return nil
	}
	r, e := s.open(ctx)
	if e != nil {
		return e
	}
	ep := r.Endpoint()
	s.runtime = r
	s.core = mihomo.New(ep.Path, ep.Secret)
	return nil
}

func (s *Supervisor) workspace() string {
	return filepath.Join(s.root, "runtime", "profiles")
}

func (s *Supervisor) compile(ctx context.Context, next *state.State) (*config.Config, error) {
	if err := s.connect(ctx); err != nil {
		return nil, err
	}
	c, e := config.Compose(next, s.store.Snapshot, s.runtime.Endpoint())
	if e != nil {
		return nil, e
	}
	if !slices.Equal(next.Rules, c.Rules) || next.RulesRevision == 0 {
		if next.RulesRevision == ^uint64(0) {
			return nil, state.ErrCorrupt
		}
		next.RulesRevision++
		next.Rules = c.Rules
	}
	home := s.workspace()
	if e = os.MkdirAll(home, 0700); e != nil {
		return nil, e
	}
	for dir := home; dir != s.root; dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || dir == filepath.Dir(dir) {
			return nil, config.ErrPath
		}
	}
	if e = s.runtime.Validate(ctx, c, home); e != nil {
		return nil, e
	}
	return c, nil
}

func (s *Supervisor) launch(ctx context.Context, c *config.Config, st *state.State) error {
	s.core.Close()
	if e := s.runtime.Apply(ctx, c, s.workspace(), st.Generation); e != nil {
		return e
	}
	id, e := s.runtime.Status(ctx)
	if e != nil || id == 0 {
		return mihomo.ErrUnavailable
	}
	if e = s.core.Ready(ctx); e != nil {
		return e
	}
	s.setInstance(id)
	return nil
}

func (s *Supervisor) setInstance(id uint64) {
	pending, attempts, ms := s.runtime.Restart()
	pid := s.runtime.PID()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.controller = s.runtime.Endpoint().Path
	if s.instance != id || s.pid != pid {
		if id != 0 {
			s.event("info", fmt.Sprintf("Core ready instance=%d", id))
		}
		wake(s.identityChanged)
	}
	s.pid, s.instance = pid, id
	s.restart = restartStatus(pending, attempts, ms)
}

// The pointer has moved. Do not roll back an already committed runtime
// if file promotion is interrupted. The journal stays live until it succeeds.
func (s *Supervisor) finishCommit() {
	err := s.store.Clear()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.setHealth("configuration_storage", err != nil)
}

func (s *Supervisor) persist(next *state.State) error {
	id, e := s.store.Prepare(next)
	if e != nil {
		return e
	}
	e = s.store.Commit(id)
	s.finishCommit()
	return e
}

func (s *Supervisor) metadata(next *state.State) *failure {
	if s.persist(next) != nil {
		return internalError()
	}
	s.mu.Lock()
	s.st = next
	s.profileVersion++
	s.mu.Unlock()
	return nil
}

func (s *Supervisor) current() *state.State { s.mu.Lock(); defer s.mu.Unlock(); return s.st }

func recovery(status string, generation uint64) object {
	return object{"status": status, "restored_generation": optional(generation), "message": nil}
}

func applyResult(status string, candidate, committed uint64, r object) object {
	return object{"status": status, "candidate_generation": optional(candidate), "committed_generation": optional(committed), "recovery": r}
}

func (s *Supervisor) phase(phase string, candidate, committed uint64, r object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if phase == "succeeded" || phase == "failed" {
		wake(s.identityChanged)
	}
	level := "info"
	if phase == "failed" || phase == "recovering" {
		level = "error"
	}
	s.event(level, fmt.Sprintf("Runtime Apply %s candidate=%d committed=%d", phase, candidate, committed))
	s.apply = object{"phase": phase, "candidate_generation": optional(candidate), "committed_generation": optional(committed), "recovery": r}
	s.notify()
}

// transact has one durable decision point. An interruption on either side
// of the rename is resolved exclusively by the committed pointer on Open.
func (s *Supervisor) transact(ctx context.Context, next *state.State, c *config.Config) (object, *failure) {
	old := s.current()
	last := max(old.Generation, s.generationFloor)
	if last == ^uint64(0) {
		return nil, internalError()
	}
	next.Config = c.YAML
	next.Mode = c.Mode
	next.Generation = last + 1
	none := recovery("not_required", 0)
	id, e := s.store.Prepare(next)
	if e != nil {
		return nil, internalError()
	}
	s.phase("applying", next.Generation, old.Generation, none)
	s.pause()
	stage := "apply"
	e = s.launch(ctx, c, next)
	if e == nil {
		stage = "commit"
		e = s.store.Commit(id)
	}
	if e != nil {
		s.phase("recovering", next.Generation, old.Generation, recovery("pending", 0))
		restore, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		var err error
		if s.applied != nil {
			err = s.launch(restore, s.applied, old)
		} else {
			err = s.runtime.Stop(restore)
			s.setInstance(0)
		}
		r := recovery("succeeded", old.Generation)
		if err == nil {
			_ = s.store.Clear()
			if s.applied != nil {
				s.resume(true)
			}
		} else {
			r = recovery("failed", 0)
			s.mu.Lock()
			s.instance = 0
			s.setHealth("runtime_recovery", true)
			s.mu.Unlock()
		}
		s.phase("failed", next.Generation, old.Generation, r)
		code, message, retry := "external_operation_failed", "Could not apply the Effective Configuration", true
		switch {
		case errors.Is(e, ErrPermission):
			code, message, retry = "tun_permission_denied", ErrPermission.Error(), false
		case errors.Is(e, ErrUnsupported):
			code, message, retry = "tun_unsupported", ErrUnsupported.Error(), false
		}
		return nil, &failure{code, message, retry, object{"stage": stage, "candidate_generation": next.Generation, "committed_generation": optional(old.Generation), "recovery": r}}
	}
	s.finishCommit()
	s.mu.Lock()
	s.st = next
	s.profileVersion++
	s.setHealth("runtime_recovery", false)
	s.mu.Unlock()
	s.applied = c
	changed := s.probeGeneration == 0 || next.LocalID != old.LocalID || !slices.EqualFunc(old.Profiles, next.Profiles, func(a, b state.Profile) bool { return a.ID == b.ID && a.Snapshot == b.Snapshot })
	s.resume(changed)
	s.phase("succeeded", next.Generation, next.Generation, none)
	return applyResult("applied", next.Generation, next.Generation, none), nil
}

func (s *Supervisor) pause() {
	if s.stopWorkers != nil {
		s.stopWorkers()
		s.stopWorkers = nil
	}
	s.mu.Lock()
	s.instance = 0
	s.pid = 0
	s.telemetry = telemetry{}
	s.view = nil
	s.mu.Unlock()
}

func (s *Supervisor) resume(newProfile bool) {
	s.startWorkers(newProfile, 0)
}

func (s *Supervisor) startWorkers(newProfile bool, restoreAttempt int) {
	ctx, cancel := context.WithCancel(s.ctx)
	s.stopWorkers = cancel
	s.mu.Lock()
	s.restore = restoreAttempt
	if newProfile {
		s.probeGeneration++
		s.probes = probeQueue{}
	} else {
		// An interrupted HTTP request cannot complete in the replacement Core.
		// Requeue only those probes, preserving the last finished samples.
		s.probes.requeue()
	}
	s.probes.wake = make(chan struct{}, 1)
	s.mu.Unlock()
	s.refreshCatalog(ctx)
	s.maintenance.Do(func() { s.workers.Go(s.maintain) })
	core := s.core
	for _, kind := range []string{"connections", "traffic", "logs"} {
		s.workers.Go(func() { s.observe(ctx, core, kind) })
	}
	s.workers.Go(func() { s.probeLoop(ctx, core) })
}

func (s *Supervisor) maintain() {
	tick := time.NewTicker(5 * time.Second)
	defer tick.Stop()
	var retry runtimeRetry
	for {
		select {
		case <-s.ctx.Done():
			return
		case now := <-tick.C:
			if s.tx.TryLock() {
				if !s.transferred {
					s.reconcile(now, &retry)
				}
				s.tx.Unlock()
			}
		}
	}
}

type runtimeRetry struct {
	next  time.Time
	delay time.Duration
}

// Under tx, let short service restarts finish before replacing an owner
// session. A new session must compile from the committed Profile Snapshot.
func (s *Supervisor) reconcile(now time.Time, retry *runtimeRetry) {
	s.mu.Lock()
	pending := s.health["configuration_storage"]
	s.mu.Unlock()
	if pending {
		s.finishCommit()
	}
	if s.runtime != nil && s.applied != nil {
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
		latest, err := s.runtime.Status(ctx)
		s.drainLogs()
		if err != nil || latest != 0 && s.core.Ready(ctx) != nil {
			latest = 0
		}
		s.mu.Lock()
		changed := latest != s.instance
		s.mu.Unlock()
		if changed {
			s.event("warn", "Core instance interrupted")
			s.pause()
		}
		s.setInstance(latest)
		if latest != 0 {
			*retry = runtimeRetry{}
			if changed {
				s.resume(true)
			} else {
				s.refreshCatalog(ctx)
			}
			cancel()
			return
		}
		cancel()
	}
	if retry.next.IsZero() {
		retry.delay = 5 * time.Second
		retry.next = now.Add(retry.delay)
		return
	}
	if now.Before(retry.next) || s.ctx.Err() != nil {
		return
	}
	ctx, cancel := context.WithTimeout(s.ctx, 90*time.Second)
	defer cancel()
	if err := s.restoreRuntime(ctx); err == nil {
		*retry = runtimeRetry{}
	} else {
		retry.delay = min(2*retry.delay, time.Minute)
		retry.next = time.Now().Add(retry.delay)
	}
}

const selectionAttempts = 10

func (s *Supervisor) refreshCatalog(ctx context.Context) {
	st := s.current()
	s.mu.Lock()
	prior := s.view
	s.mu.Unlock()
	view, e := s.core.Catalog(ctx, s.applied.Order, st.Generation, prior)
	if e != nil {
		return
	}
	s.mu.Lock()
	attempt := s.restore
	s.mu.Unlock()
	if prior == view {
		if attempt >= selectionAttempts {
			return
		}
		view = view.Clone()
	}
	if g := view.Group("GLOBAL"); g != nil && (st.Mode == "global" || view.Primary == nil && len(view.Groups) == 1) {
		view.Primary = g
	}
	sources := make(map[string]string, len(st.Profiles))
	for _, p := range st.Profiles {
		sources[p.ID] = p.Name
	}
	sources["local"] = "Local"
	for i := range view.Groups {
		g := &view.Groups[i]
		if id, _, ok := strings.Cut(g.Name, "::"); ok {
			g.Source = sources[id]
		}
	}
	pending := false
	if attempt < selectionAttempts {
		for _, sel := range st.Selections() {
			g, n := view.Saved(sel.Group, sel.ID)
			if g == nil || !g.Selectable {
				pending = true
				continue
			}
			if g.Selected != nil && n.ID != nil && g.Selected.ID == *n.ID {
				continue
			}
			if n.ID == nil || n.Availability != "available" || s.core.Select(ctx, g.Name, n.Name) != nil {
				pending = true
				continue
			}
			view.SetSelected(g, n)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if pending {
		s.restore++
	} else {
		s.restore = selectionAttempts
	}
	if pending && s.restore >= selectionAttempts {
		s.setHealth("selection_restoration", true)
	} else if attempt < selectionAttempts {
		s.setHealth("selection_restoration", false)
	}
	s.catalog(view)
}

func (s *Supervisor) catalog(v *mihomo.Catalog) {
	if s.view != nil && s.view.Snapshot == v.Snapshot {
		return
	}
	s.view = v
	s.resetProbes()
	for x := range s.subscribers {
		if x.changes != nil {
			clear(x.changes)
			x.changed = true
		}
	}
	s.notify()
}
