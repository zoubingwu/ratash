package service

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/zoubingwu/ratash/internal/config"
)

type bundle struct {
	key       runtimeKey
	dir       string
	selection selection
	assets    []asset
}

func safeProvider(name string) bool {
	if !config.ValidPath(name) || len(name) > 4096 {
		return false
	}
	for part := range strings.SplitSeq(name, "/") {
		if part == "" || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
		base, _, _ := strings.Cut(part, ".")
		base = strings.ToUpper(strings.TrimSpace(base))
		switch base {
		case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$":
			return false
		}
		if len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) {
			return false
		}
	}
	return true
}

func writeNew(dir, name string, data []byte) error {
	path := filepath.Join(dir, filepath.FromSlash(name))
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return e
	}
	f, e := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(data)
	if e == nil {
		e = f.Sync()
	}
	if closeErr := f.Close(); e == nil {
		e = closeErr
	}
	return e
}

func (m *manifest) valid(binary string) bool {
	if m == nil || !validDigest(m.Config) || m.Binary != binary || m.GeoID != "" && !validID(m.GeoID) {
		return false
	}
	var total int64
	for i, a := range m.Files {
		if !safeProvider(a.Name) || !validDigest(a.SHA) || a.Size <= 0 || a.Size > maxProvider || i > 0 && a.Name <= m.Files[i-1].Name {
			return false
		}
		total += a.Size
		if total > maxConfig {
			return false
		}
	}
	return true
}

// No path is opened on the user's behalf. The privileged receiver derives
// every provider destination independently from the authoritative YAML and
// receives only length-delimited file contents from the authenticated owner.
func receive(r io.Reader, root string, ep config.Endpoint, binary asset, req request) (*bundle, error) {
	m := req.Manifest
	if req.Generation == 0 || !m.valid(binary.SHA) || req.Digest != m.Config {
		return nil, errInvalid
	}
	data, e := readFrame(r, maxConfig)
	if e != nil || hexDigest(data) != m.Config {
		return nil, errInvalid
	}
	cfg, e := config.Verify(data, ep)
	if e != nil || len(cfg.Files) != len(m.Files) {
		return nil, errInvalid
	}
	dir, e := os.MkdirTemp(root, ".staging-")
	if e != nil {
		return nil, e
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(dir)
		}
	}()
	b := &bundle{
		key: runtimeKey{req.Generation, m.Config}, dir: dir,
		selection: selection{Needs: required(cfg.Needs)},
		assets:    []asset{{"config.yaml", int64(len(data)), m.Config}},
	}
	if m.GeoID != "" {
		b.selection.ID = &m.GeoID
	}
	if e = writeNew(dir, "config.yaml", data); e != nil {
		return nil, e
	}
	for i, a := range m.Files {
		if a.Name != cfg.Files[i] {
			return nil, errInvalid
		}
		body, e := readFrame(r, a.Size)
		if e != nil || int64(len(body)) != a.Size || hexDigest(body) != a.SHA {
			return nil, errInvalid
		}
		if e = writeNew(dir, a.Name, body); e != nil {
			return nil, e
		}
		b.assets = append(b.assets, a)
	}
	ok = true
	return b, nil
}

func (b *bundle) stage(ctx context.Context, s *server) error {
	id := ""
	if b.selection.ID != nil {
		id = *b.selection.ID
	}
	geo, e := s.geo.stage(b.dir, id, b.selection.Needs)
	if e != nil {
		return e
	}
	if e = stageAsset(filepath.Dir(corePath), b.dir, s.binary, 0500); e != nil {
		return e
	}
	b.assets = append(append(b.assets, geo...), s.binary)
	if e = validateCommand(ctx, filepath.Join(b.dir, coreName), b.dir); e != nil {
		return ErrValidation
	}
	if e = syncDir(b.dir); e != nil {
		return e
	}
	target := filepath.Join(filepath.Dir(b.dir), "generation-"+filepath.Base(b.dir)[len(".staging-"):])
	if e = os.Rename(b.dir, target); e != nil {
		return e
	}
	b.dir = target
	return syncDir(filepath.Dir(target))
}

// Recheck every immutable input before retries and rollback. A live Core may
// create its own cache or refresh a remote provider in this working directory.
func (b *bundle) verify(ep config.Endpoint) error {
	if requireDirectory(b.dir) != nil {
		return errInvalid
	}
	data, e := readAsset(filepath.Join(b.dir, "config.yaml"), maxConfig)
	if e != nil || hexDigest(data) != b.key.digest {
		return errInvalid
	}
	c, e := config.Verify(data, ep)
	if e != nil || required(c.Needs) != b.selection.Needs {
		return errInvalid
	}
	for _, name := range c.Files {
		if !slices.ContainsFunc(b.assets, func(a asset) bool { return a.Name == name }) {
			return errInvalid
		}
	}
	for _, a := range b.assets[1:] {
		if e := verifyFile(b.dir, a); e != nil {
			return e
		}
	}
	return nil
}

func (b *bundle) remove() {
	if b != nil {
		os.RemoveAll(b.dir)
	}
}
