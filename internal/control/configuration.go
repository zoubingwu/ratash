package control

import (
	"bytes"
	"context"
	"maps"
	"path/filepath"

	"github.com/zoubingwu/ratash/internal/config"
	"github.com/zoubingwu/ratash/internal/mihomo"
	"github.com/zoubingwu/ratash/internal/state"
)

func (s *Supervisor) configuration() (object, *failure) {
	st := s.current()
	if st.Active() == nil {
		return nil, unavailable("Add a Profile before inspecting the configuration")
	}
	sections, err := config.Describe(st.Config)
	if err != nil {
		return nil, internalError()
	}
	return output("configuration", object{
		"runtime_generation": st.Generation,
		"base":               mihomo.Identity{ID: st.ActiveID, Name: st.Active().Name},
		"local_path":         filepath.Join(s.root, "state", "local.yaml"),
		"sections":           sections,
	}), nil
}

func (s *Supervisor) importConfig(ctx context.Context, in input, st *state.State) (object, *failure) {
	if st.Active() == nil {
		return nil, unavailable("Add a Profile before importing local settings")
	}
	if !in.preview || in.expected == nil {
		return nil, stale()
	}
	next := st.Clone()
	next.Local = []byte(in.local)
	cfg, err := s.compile(ctx, next)
	if err != nil {
		return nil, configError(err)
	}
	sections, err := config.Describe(cfg.YAML)
	if err != nil {
		return nil, configError(err)
	}
	result := object{"action": "configured", "sections": sections}
	if bytes.Equal(next.Local, st.Local) {
		return s.preview(ctx, in, nil, result)
	}
	return s.preview(ctx, in, &pendingChange{next: next, config: cfg, result: result}, maps.Clone(result))
}
