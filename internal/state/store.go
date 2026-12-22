// Package state owns V1 immutable snapshots and the single commit pointer.
// The Supervisor serializes all writes, including refresh completion and selection.
package state

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"unicode"

	"github.com/google/uuid"
	"go.yaml.in/yaml/v3"
)

var ErrCorrupt = errors.New("invalid Ratash state")

type Selection struct {
	Group string `json:"group"`
	ID    string `json:"node_id"`
}
type Failure struct {
	Stage   string `json:"stage"`
	Message string `json:"safe_message"`
}
type Profile struct {
	Usage      *Usage      `json:"usage,omitempty"`
	ID         string      `json:"id"`
	Name       string      `json:"name"`
	URL        string      `json:"subscription_url"`
	Snapshot   string      `json:"snapshot"`
	Revision   uint64      `json:"revision"`
	Success    int64       `json:"last_success_at_unix_ms"`
	LastError  *Failure    `json:"last_error"`
	Next       int64       `json:"next_refresh_at_unix_ms"`
	Selections []Selection `json:"selections"`
}

func (p *Profile) Choose(group, id string) {
	for i, s := range p.Selections {
		if s.Group == group {
			p.Selections[i].ID = id
			return
		}
	}
	p.Selections = append(p.Selections, Selection{group, id})
}

type RuleEdit struct {
	Kind   string
	Target string `yaml:",omitempty"`
	Rule   string `yaml:",omitempty"`
}

const MaxRuleEdits = 40000

// A nil override set denotes a legacy list with no recorded edit history.
type RuleOverrides struct {
	Edits []RuleEdit
}

type ruleDocument struct {
	Rules     []string
	Overrides *RuleOverrides `yaml:",omitempty"`
}

type State struct {
	Overrides      *RuleOverrides `json:"-"`
	Schema         int            `json:"schema_version"`
	ActiveID       string         `json:"active_profile_id"`
	ActiveRevision uint64         `json:"active_revision"`
	RulesID        string         `json:"local_rule_set"`
	RulesRevision  uint64         `json:"local_rule_set_revision"`
	ConfigID       string         `json:"effective_configuration"`
	Generation     uint64         `json:"runtime_generation"`
	Profiles       []Profile      `json:"profiles"`
	Rules          []string       `json:"-"`
	Config         []byte         `json:"-"`
}

func (s *State) Clone() *State {
	c := *s
	c.Profiles = slices.Clone(s.Profiles)
	c.Rules = slices.Clone(s.Rules)
	if s.Overrides != nil {
		c.Overrides = &RuleOverrides{Edits: slices.Clone(s.Overrides.Edits)}
	}
	for i := range c.Profiles {
		c.Profiles[i].Selections = slices.Clone(c.Profiles[i].Selections)
	}
	return &c
}
func (s *State) Find(key string) (*Profile, []string) {
	var found *Profile
	var ids []string
	for i := range s.Profiles {
		p := &s.Profiles[i]
		if p.ID == key {
			return p, nil
		}
		if p.Name == key {
			found = p
			ids = append(ids, p.ID)
		}
	}
	if len(ids) > 1 {
		return nil, ids
	}
	return found, nil
}
func (s *State) Active() *Profile { p, _ := s.Find(s.ActiveID); return p }

type bundle struct {
	Schema        int    `json:"schema_version"`
	State         string `json:"supervisor_state"`
	Snapshot      string `json:"profile_snapshot"`
	Rules         string `json:"local_rule_set"`
	Config        string `json:"effective_configuration"`
	Revision      uint64 `json:"profile_revision"`
	RulesRevision uint64 `json:"local_rule_set_revision"`
	Active        string `json:"active_profile_id"`
	Generation    uint64 `json:"runtime_generation"`
}
type manifest struct {
	Current  string  `json:"current"`
	Previous *string `json:"previous"`
}
type journal struct {
	Candidate string  `json:"candidate"`
	Previous  *string `json:"previous"`
}
type Store struct {
	dir     string
	current string
}

func Open(dir string) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, "objects"), filepath.Join(dir, "transactions")} {
		if e := os.MkdirAll(d, 0700); e != nil {
			return nil, e
		}
		if f, e := os.Lstat(d); e != nil || !f.IsDir() || f.Mode()&os.ModeSymlink != 0 {
			return nil, ErrCorrupt
		}
	}
	return &Store{dir: dir}, nil
}
func valid(id string) bool {
	_, e := hex.DecodeString(id)
	return len(id) == 64 && e == nil && id == strings.ToLower(id)
}
func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func read(path string, limit int64) ([]byte, error) {
	f, e := os.Lstat(path)
	if e != nil {
		return nil, e
	}
	if !f.Mode().IsRegular() || f.Size() > limit {
		return nil, ErrCorrupt
	}
	in, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	defer in.Close()
	actual, e := in.Stat()
	if e != nil || !os.SameFile(f, actual) {
		return nil, ErrCorrupt
	}
	b, e := io.ReadAll(io.LimitReader(in, limit+1))
	if e != nil || int64(len(b)) > limit {
		return nil, ErrCorrupt
	}
	return b, nil
}
func (s *Store) get(kind, id string, max int64) ([]byte, error) {
	if !valid(id) {
		return nil, ErrCorrupt
	}
	b, e := read(filepath.Join(s.dir, kind, id), max)
	if e != nil || digest(b) != id {
		return nil, ErrCorrupt
	}
	return b, nil
}
func (s *Store) Snapshot(p *Profile) ([]byte, error) { return s.get("objects", p.Snapshot, 16<<20) }
func syncDir(d string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, e := os.Open(d)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func Atomic(path string, b []byte) error {
	dir := filepath.Dir(path)
	f, e := os.CreateTemp(dir, ".stage-*")
	if e != nil {
		return e
	}
	defer os.Remove(f.Name())
	if _, e = f.Write(b); e == nil {
		e = f.Sync()
	}
	if err := f.Close(); e == nil {
		e = err
	}
	if e != nil {
		return e
	}
	if e = os.Rename(f.Name(), path); e != nil {
		return e
	}
	return syncDir(dir)
}
func (s *Store) put(kind string, b []byte) (string, error) {
	id := digest(b)
	file := filepath.Join(s.dir, kind, id)
	if _, e := os.Lstat(file); e == nil {
		_, e = s.get(kind, id, int64(len(b)))
		return id, e
	} else if !os.IsNotExist(e) {
		return "", e
	}
	return id, Atomic(file, b)
}
func (s *Store) SaveSnapshot(b []byte) (string, error) {
	if len(b) == 0 || len(b) > 16<<20 {
		return "", ErrCorrupt
	}
	return s.put("objects", b)
}
func decode(b []byte, v any) error {
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(v) != nil || d.Decode(&struct{}{}) != io.EOF {
		return ErrCorrupt
	}
	return nil
}
func (s *Store) pointer() (manifest, error) {
	var m manifest
	b, e := read(filepath.Join(s.dir, "manifest.json"), 1024)
	if os.IsNotExist(e) {
		return m, nil
	}
	if e != nil || decode(b, &m) != nil || !valid(m.Current) || m.Previous != nil && !valid(*m.Previous) {
		return m, ErrCorrupt
	}
	return m, nil
}
func (s *Store) load(id string) (*State, error) {
	b, e := s.get("transactions", id, 4096)
	var t bundle
	if e != nil || decode(b, &t) != nil || t.Schema != 1 {
		return nil, ErrCorrupt
	}
	b, e = s.get("objects", t.State, 16<<20)
	var st State
	if e != nil || decode(b, &st) != nil || st.Schema != 1 || st.ActiveRevision == 0 || st.Generation == 0 || st.RulesRevision == 0 || len(st.Profiles) > 1000 || st.ActiveID != t.Active || st.Generation != t.Generation || st.ConfigID != t.Config || st.RulesID != t.Rules || st.RulesRevision != t.RulesRevision {
		return nil, ErrCorrupt
	}
	ids := make(map[string]bool)
	for i := range st.Profiles {
		p := &st.Profiles[i]
		if _, err := uuid.Parse(p.ID); err != nil || ids[p.ID] || !ValidURL(p.URL) || p.Revision == 0 || p.Name == "" || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 || len(p.Selections) > 10000 {
			return nil, ErrCorrupt
		}
		ids[p.ID] = true
		for _, sel := range p.Selections {
			if !strings.HasPrefix(sel.ID, "node_v1_") || !valid(strings.TrimPrefix(sel.ID, "node_v1_")) {
				return nil, ErrCorrupt
			}
		}
		if _, err := s.Snapshot(p); err != nil {
			return nil, ErrCorrupt
		}
	}
	if p := st.Active(); p == nil || p.ID != st.ActiveID || p.Snapshot != t.Snapshot || p.Revision != t.Revision {
		return nil, ErrCorrupt
	}
	b, e = s.get("objects", t.Rules, 32<<20)
	var doc ruleDocument
	decoder := yaml.NewDecoder(bytes.NewReader(b))
	decoder.KnownFields(true)
	if e != nil || decoder.Decode(&doc) != nil || decoder.Decode(&struct{}{}) != io.EOF || doc.Rules == nil || len(doc.Rules) > 20000 {
		return nil, ErrCorrupt
	}
	if doc.Overrides != nil && len(doc.Overrides.Edits) > MaxRuleEdits {
		return nil, ErrCorrupt
	}
	st.Rules, st.Overrides = doc.Rules, doc.Overrides
	st.Config, e = s.get("objects", t.Config, 64<<20)
	return &st, e
}

// Load follows the committed pointer, even when a candidate was prepared.
func (s *Store) Load() (*State, error) {
	m, e := s.pointer()
	if e != nil {
		return nil, e
	}
	s.current = m.Current
	if s.current == "" {
		return &State{Schema: 1, Profiles: []Profile{}, Rules: []string{}}, nil
	}
	return s.load(s.current)
}

// Recover accounts for an interrupted generation before replacing the old
// session. A prepared candidate is never implicitly promoted on restart.
func (s *Store) Recover(generation uint64) (uint64, error) {
	b, err := read(filepath.Join(s.dir, "prepared.json"), 1024)
	if os.IsNotExist(err) {
		return generation, nil
	}
	var j journal
	if err != nil || decode(b, &j) != nil || !valid(j.Candidate) {
		return 0, ErrCorrupt
	}
	if s.current != j.Candidate && ((j.Previous == nil && s.current != "") || (j.Previous != nil && *j.Previous != s.current)) {
		return 0, ErrCorrupt
	}
	raw, err := s.get("transactions", j.Candidate, 4096)
	var t bundle
	if err != nil || decode(raw, &t) != nil || t.Schema != 1 {
		return 0, ErrCorrupt
	}
	return max(generation, t.Generation), s.Clear()
}
func (s *Store) Clear() error {
	e := os.Remove(filepath.Join(s.dir, "prepared.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	return syncDir(s.dir)
}
func (d ruleDocument) encode() ([]byte, error) {
	if d.Overrides != nil && len(d.Overrides.Edits) > MaxRuleEdits {
		return nil, ErrCorrupt
	}
	data, err := yaml.Marshal(d)
	if err != nil || len(data) > 32<<20 {
		return nil, ErrCorrupt
	}
	return data, nil
}

// Keep a readable legacy document when adding inferred edits would exceed the storage budget.
func (s *State) MigrateRules(overrides *RuleOverrides) {
	if _, err := (ruleDocument{s.Rules, overrides}).encode(); err == nil {
		s.Overrides = overrides
	}
}

func (s *Store) Prepare(st *State) (string, error) {
	p := st.Active()
	if p == nil || len(st.Config) == 0 || len(st.Config) > 64<<20 || len(st.Profiles) > 1000 || len(st.Rules) > 20000 {
		return "", ErrCorrupt
	}
	if _, e := os.Lstat(filepath.Join(s.dir, "prepared.json")); !os.IsNotExist(e) {
		return "", ErrCorrupt
	}
	rules, e := (ruleDocument{st.Rules, st.Overrides}).encode()
	if e != nil {
		return "", ErrCorrupt
	}
	if st.RulesID, e = s.put("objects", rules); e != nil {
		return "", e
	}
	if st.ConfigID, e = s.put("objects", st.Config); e != nil {
		return "", e
	}
	b, e := json.Marshal(st)
	if e != nil || len(b) > 16<<20 {
		return "", ErrCorrupt
	}
	obj, e := s.put("objects", b)
	if e != nil {
		return "", e
	}
	t := bundle{1, obj, p.Snapshot, st.RulesID, st.ConfigID, p.Revision, st.RulesRevision, p.ID, st.Generation}
	b, e = json.Marshal(t)
	if e != nil {
		return "", e
	}
	id, e := s.put("transactions", b)
	if e != nil {
		return "", e
	}
	j := journal{Candidate: id}
	if s.current != "" {
		j.Previous = &s.current
	}
	b, _ = json.Marshal(j)
	return id, Atomic(filepath.Join(s.dir, "prepared.json"), b)
}
func (s *Store) Commit(id string) error {
	var j journal
	b, e := read(filepath.Join(s.dir, "prepared.json"), 1024)
	if e != nil || decode(b, &j) != nil || j.Candidate != id || !valid(id) {
		return ErrCorrupt
	}
	old, e := s.pointer()
	if e != nil || old.Current != s.current || j.Previous == nil && s.current != "" || j.Previous != nil && *j.Previous != s.current {
		return ErrCorrupt
	}
	b, _ = json.Marshal(manifest{id, j.Previous})
	if e = Atomic(filepath.Join(s.dir, "manifest.json"), b); e != nil {
		// Rename can succeed even if the following directory sync fails.
		if m, err := s.pointer(); err != nil || m.Current != id {
			return e
		}
	}
	s.current = id
	return nil
}
func (s *Store) Prune() {
	m, e := s.pointer()
	if e != nil {
		return
	}
	if _, e = os.Lstat(filepath.Join(s.dir, "prepared.json")); !os.IsNotExist(e) {
		return
	}
	keep := map[string]bool{}
	for _, id := range []*string{&m.Current, m.Previous} {
		if id == nil || *id == "" {
			continue
		}
		b, e := s.get("transactions", *id, 4096)
		var t bundle
		if e != nil || decode(b, &t) != nil || t.Schema != 1 {
			return
		}
		b, e = s.get("objects", t.State, 16<<20)
		var st State
		if e != nil || decode(b, &st) != nil || st.Schema != 1 {
			return
		}
		for _, k := range []string{*id, t.State, t.Snapshot, t.Rules, t.Config} {
			keep[k] = true
		}
		for _, p := range st.Profiles {
			keep[p.Snapshot] = true
		}
	}
	budget := 256
	for _, kind := range []string{"transactions", "objects"} {
		dir := filepath.Join(s.dir, kind)
		f, e := os.Open(dir)
		if e != nil {
			return
		}
		entries, _ := f.ReadDir(4096)
		f.Close()
		for _, item := range entries {
			if budget == 0 {
				return
			}
			if id := item.Name(); valid(id) && !keep[id] && item.Type().IsRegular() {
				if os.Remove(filepath.Join(dir, id)) == nil {
					budget--
				}
			}
		}
	}
}
