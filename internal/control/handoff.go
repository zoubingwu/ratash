package control

import (
	"bytes"
	"context"
	"path/filepath"
	"time"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

type transferable interface {
	Handoff(context.Context, string, uint64, uint64) bool
}

// Serialize the transfer with every configuration producer. Queued mutations
// must fail after commit, even while the old IPC listener is draining.
func (s *Supervisor) Handoff(ctx context.Context, ticket string, instance uint64) bool {
	// Allow a short in-flight write to finish within the service offer window.
	deadline := time.Now().Add(2 * time.Second)
	for !s.tx.TryLock() {
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(25 * time.Millisecond):
		}
	}
	defer s.tx.Unlock()
	r, ok := s.runtime.(transferable)
	id := s.Identity()
	if !ok || s.ctx.Err() != nil || s.transferred || instance == 0 || id.Instance != instance || s.applied == nil ||
		!r.Handoff(ctx, ticket, id.Generation, instance) {
		return false
	}
	s.transferred = true
	s.cancel()
	return true
}

// Adoption is prepared read-only while the incumbent holds its transaction
// lock. Only start workers after the lifecycle layer acquires the singleton.
type Adoption struct {
	store    *state.Store
	st       *state.State
	compiled *config.Config
	runtime  Runtime
	instance uint64
}

func InspectRuntime(ctx context.Context, root string, ep config.Endpoint, generation uint64, digest string) (*Adoption, error) {
	store, st, err := state.Inspect(filepath.Join(root, "state"))
	if err != nil || st.Active() == nil || st.Generation != generation || st.ConfigID != digest {
		return nil, state.ErrCorrupt
	}
	cfg, err := config.Compose(st, store.Snapshot, ep)
	if err != nil || !bytes.Equal(cfg.YAML, st.Config) {
		return nil, state.ErrCorrupt
	}
	core := mihomo.New(ep.Path, ep.Secret)
	defer core.Close()
	if err := core.Ready(ctx); err != nil {
		return nil, err
	}
	return &Adoption{store: store, st: st, compiled: cfg}, nil
}

func (a *Adoption) Start(ctx context.Context, root string, open func(context.Context) (Runtime, error), r Runtime) (*Supervisor, error) {
	instance, err := r.Status(ctx)
	if err != nil || instance == 0 {
		return nil, mihomo.ErrUnavailable
	}
	a.instance, a.runtime = instance, r
	return startSupervisor(ctx, root, open, a.store, a.st, a)
}
