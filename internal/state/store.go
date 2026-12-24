// Package state owns private configuration files and the single commit pointer.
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
	pending    []byte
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
	LocalSelections []Selection    `json:"local_selections,omitempty"`
	Mode            string         `json:"routing_mode,omitempty"`
	Overrides       *RuleOverrides `json:"overrides,omitempty"`
	Local           []byte         `json:"-"`
	LocalID         string         `json:"local_configuration,omitempty"`
	Schema          int            `json:"schema_version"`
	ActiveID        string         `json:"active_profile_id"`
	ActiveRevision  uint64         `json:"active_revision"`
	RulesID         string         `json:"local_rule_set"`
	RulesRevision   uint64         `json:"local_rule_set_revision"`
	ConfigID        string         `json:"effective_configuration"`
	Generation      uint64         `json:"runtime_generation"`
	Profiles        []Profile      `json:"profiles"`
	Rules           []string       `json:"rules,omitempty"`
	Config          []byte         `json:"-"`
}

func (s *State) Clone() *State {
	c := *s
	c.LocalSelections = slices.Clone(s.LocalSelections)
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
	Version  int     `json:"version,omitempty"`
	Current  string  `json:"current"`
	Previous *string `json:"previous"`
}
type journal struct {
	Generation uint64  `json:"generation,omitempty"`
	Candidate  string  `json:"candidate"`
	Previous   *string `json:"previous"`
}
type Store struct {
	dir               string
	current           string
	legacy            bool
	configID, localID string
}

func Open(dir string) (*Store, error) {
	for _, d := range []string{dir, filepath.Join(dir, "subscriptions"), filepath.Join(dir, "runtime")} {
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
	dir := filepath.Join(s.dir, kind)
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return nil, ErrCorrupt
	}
	return checked(filepath.Join(dir, id), id, max)
}
func checked(path, id string, limit int64) ([]byte, error) {
	b, err := read(path, limit)
	if err != nil || digest(b) != id {
		return nil, ErrCorrupt
	}
	return b, nil
}

func validProfile(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u.String() == id
}

func (p *Profile) SetSnapshot(raw []byte) error {
	if len(raw) == 0 || len(raw) > 16<<20 {
		return ErrCorrupt
	}
	id := digest(raw)
	if id != p.Snapshot {
		p.Snapshot, p.pending = id, raw
	}
	return nil
}

func (s *Store) Snapshot(p *Profile) ([]byte, error) {
	if !validProfile(p.ID) {
		return nil, ErrCorrupt
	}
	if p.pending != nil {
		return p.pending, nil
	}
	if s.legacy {
		return s.get("objects", p.Snapshot, 16<<20)
	}
	return checked(filepath.Join(s.dir, "subscriptions", p.ID+".yaml"), p.Snapshot, 16<<20)
}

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
func (s *Store) legacyState(id string) (*State, error) {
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
	if err := s.validate(&st); err != nil {
		return nil, err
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

func validSelections(rows []Selection) bool {
	if len(rows) > 10000 {
		return false
	}
	for _, sel := range rows {
		if !strings.HasPrefix(sel.ID, "node_v1_") || !valid(strings.TrimPrefix(sel.ID, "node_v1_")) {
			return false
		}
	}
	return true
}

func (s *Store) validate(st *State) error {
	if !validSelections(st.LocalSelections) {
		return ErrCorrupt
	}
	if st.ActiveRevision == 0 || st.Generation == 0 || st.RulesRevision == 0 || len(st.Profiles) > 1000 || st.Active() == nil || st.Active().ID != st.ActiveID || len(st.Rules) > 20000 || st.Overrides != nil && len(st.Overrides.Edits) > MaxRuleEdits {
		return ErrCorrupt
	}
	ids := make(map[string]bool)
	for i := range st.Profiles {
		p := &st.Profiles[i]
		if !validProfile(p.ID) || ids[p.ID] || !ValidURL(p.URL) || p.Revision == 0 || p.Name == "" || strings.IndexFunc(p.Name, unicode.IsControl) >= 0 || !validSelections(p.Selections) {
			return ErrCorrupt
		}
		p.Name = Name(p.URL, p.ID, p.Name)
		ids[p.ID] = true
		if _, err := s.Snapshot(p); err != nil {
			return ErrCorrupt
		}
	}

	return nil
}

// A V1 store stays intact until the first successful apply of the new layout.
func (s *Store) Load() (*State, error) {
	return s.load(true)
}

// Inspect reads a committed snapshot without creating, promoting or pruning
// files. A handoff candidate does not yet hold the Supervisor lease.
func Inspect(dir string) (*Store, *State, error) {
	for _, path := range []string{dir, filepath.Join(dir, "subscriptions"), filepath.Join(dir, "runtime")} {
		if info, err := os.Lstat(path); err != nil || !info.IsDir() {
			return nil, nil, ErrCorrupt
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, "prepared.json")); !os.IsNotExist(err) {
		return nil, nil, ErrCorrupt
	}
	s := &Store{dir: dir}
	st, err := s.load(false)
	return s, st, err
}

func (s *Store) load(recoverFiles bool) (*State, error) {
	m, err := s.pointer()
	if err != nil {
		return nil, err
	}
	s.current = m.Current
	s.legacy = m.Current != "" && m.Version == 0
	if m.Current == "" {
		return &State{Schema: 1, Profiles: []Profile{}, Rules: []string{}}, nil
	}
	if s.legacy {
		if !recoverFiles {
			return nil, ErrCorrupt
		}
		return s.legacyState(m.Current)
	}
	if m.Version != 2 {
		return nil, ErrCorrupt
	}
	if recoverFiles {
		if err = s.finish(); err != nil {
			return nil, err
		}
	}
	b, err := checked(filepath.Join(s.dir, "state.json"), m.Current, 64<<20)
	var st State
	if err != nil || decode(b, &st) != nil || st.Schema != 1 || s.validate(&st) != nil {
		return nil, ErrCorrupt
	}
	st.Config, err = checked(filepath.Join(s.dir, "effective.yaml"), st.ConfigID, 64<<20)
	if err != nil {
		return nil, err
	}
	st.Local, err = checked(filepath.Join(s.dir, "local.yaml"), st.LocalID, MaxLocal)
	if err != nil {
		return nil, err
	}
	s.configID, s.localID = st.ConfigID, st.LocalID
	if recoverFiles {
		s.prune(&st)
	}
	return &st, nil
}

// Recover accounts for an interrupted generation before replacing the old
// session. A prepared candidate is never implicitly promoted on restart.
func (s *Store) Recover(generation uint64) (uint64, error) {
	b, err := read(filepath.Join(s.dir, "prepared.json"), 1024)
	if os.IsNotExist(err) {
		return generation, os.RemoveAll(s.staging())
	}
	var j journal
	if err != nil || decode(b, &j) != nil || !valid(j.Candidate) {
		return 0, ErrCorrupt
	}
	if s.current != j.Candidate && ((j.Previous == nil && s.current != "") || (j.Previous != nil && *j.Previous != s.current)) {
		return 0, ErrCorrupt
	}
	if j.Generation != 0 {
		return max(generation, j.Generation), s.Clear()
	}
	raw, err := s.get("transactions", j.Candidate, 4096)
	var t bundle
	if err != nil || decode(raw, &t) != nil || t.Schema != 1 {
		return 0, ErrCorrupt
	}
	return max(generation, t.Generation), s.Clear()
}
func (s *Store) Clear() error {
	if err := s.finish(); err != nil {
		return err
	}
	if err := os.RemoveAll(s.staging()); err != nil {
		return err
	}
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

func (s *Store) staging() string { return filepath.Join(s.dir, "runtime", "pending") }

func (s *Store) Prepare(st *State) (string, error) {
	if st.Active() == nil || len(st.Config) == 0 || len(st.Config) > 64<<20 || len(st.Local) > MaxLocal || len(st.Profiles) > 1000 || len(st.Rules) > 20000 {
		return "", ErrCorrupt
	}
	if _, err := os.Lstat(filepath.Join(s.dir, "prepared.json")); !os.IsNotExist(err) {
		return "", ErrCorrupt
	}
	dir := s.staging()
	if err := os.RemoveAll(dir); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		return "", err
	}
	stage := func(name string, b []byte) error { return Atomic(filepath.Join(dir, name), b) }
	for i := range st.Profiles {
		p := &st.Profiles[i]
		if !validProfile(p.ID) {
			return "", ErrCorrupt
		}
		if s.legacy || p.pending != nil {
			raw, err := s.Snapshot(p)
			if err != nil || digest(raw) != p.Snapshot {
				return "", ErrCorrupt
			}
			if err = stage(p.ID+".yaml", raw); err != nil {
				return "", err
			}
			p.pending = nil
		}
	}
	if len(st.Local) == 0 {
		st.Local = []byte("{}")
	}
	st.LocalID = digest(st.Local)
	if st.LocalID != s.localID {
		if err := stage("local.yaml", st.Local); err != nil {
			return "", err
		}
	}
	rules, err := (ruleDocument{st.Rules, st.Overrides}).encode()
	if err != nil {
		return "", err
	}
	st.RulesID = digest(rules)
	st.ConfigID = digest(st.Config)
	if st.ConfigID != s.configID {
		if s.configID != "" {
			previous, err := checked(filepath.Join(s.dir, "effective.yaml"), s.configID, 64<<20)
			if err != nil {
				return "", err
			}
			if err = stage("previous.yaml", previous); err != nil {
				return "", err
			}
		}
		if err := stage("candidate.yaml", st.Config); err != nil {
			return "", err
		}
	}
	b, err := json.Marshal(st)
	if err != nil || len(b) > 64<<20 {
		return "", ErrCorrupt
	}
	if err = stage("state.json", b); err != nil {
		return "", err
	}
	if err = syncDir(filepath.Dir(dir)); err != nil {
		return "", err
	}
	id := digest(b)
	j := journal{Candidate: id, Generation: st.Generation}
	if s.current != "" {
		j.Previous = &s.current
	}
	b, _ = json.Marshal(j)
	return id, Atomic(filepath.Join(s.dir, "prepared.json"), b)
}

func (s *Store) Commit(id string) error {
	var j journal
	b, err := read(filepath.Join(s.dir, "prepared.json"), 1024)
	if err != nil || decode(b, &j) != nil || j.Candidate != id || !valid(id) || j.Generation == 0 {
		return ErrCorrupt
	}
	old, err := s.pointer()
	if err != nil || old.Current != s.current || j.Previous == nil && s.current != "" || j.Previous != nil && *j.Previous != s.current {
		return ErrCorrupt
	}
	b, _ = json.Marshal(manifest{Version: 2, Current: id})
	if err = Atomic(filepath.Join(s.dir, "manifest.json"), b); err != nil {
		if m, e := s.pointer(); e != nil || m.Current != id || m.Version != 2 {
			return err
		}
	}
	s.current, s.legacy = id, false
	// The manifest is the commit point. Clear and Load retry interrupted renames.
	return nil
}

// Only promote files covered by the committed journal. Each rename is
// idempotent on recovery, with state.json always installed last.
func (s *Store) finish() error {
	raw, err := read(filepath.Join(s.dir, "prepared.json"), 1024)
	if os.IsNotExist(err) {
		return nil
	}
	var j journal
	if err != nil || decode(raw, &j) != nil {
		return ErrCorrupt
	}
	if j.Generation == 0 || j.Candidate != s.current {
		return nil
	}
	dir := s.staging()
	if info, err := os.Lstat(dir); os.IsNotExist(err) {
		return nil
	} else if err != nil || !info.IsDir() {
		return ErrCorrupt
	}
	b, err := read(filepath.Join(dir, "state.json"), 64<<20)
	if os.IsNotExist(err) {
		b, err = read(filepath.Join(s.dir, "state.json"), 64<<20)
	}
	var st State
	if err != nil || digest(b) != s.current || decode(b, &st) != nil {
		return ErrCorrupt
	}
	move := func(name, dest, id string, limit int64) error {
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); os.IsNotExist(err) {
			return nil
		}
		if _, err := checked(path, id, limit); err != nil {
			return err
		}
		return os.Rename(path, filepath.Join(s.dir, dest))
	}
	for _, p := range st.Profiles {
		if !validProfile(p.ID) {
			return ErrCorrupt
		}
		name := p.ID + ".yaml"
		if err = move(name, filepath.Join("subscriptions", name), p.Snapshot, 16<<20); err != nil {
			return err
		}
	}
	if err = syncDir(filepath.Join(s.dir, "subscriptions")); err != nil {
		return err
	}
	if err = move("local.yaml", "local.yaml", st.LocalID, MaxLocal); err != nil {
		return err
	}
	prev := filepath.Join(dir, "previous.yaml")
	if _, err = os.Lstat(prev); err == nil {
		if err = os.Rename(prev, filepath.Join(s.dir, "runtime", "previous.yaml")); err != nil {
			return err
		}
	}
	if err = move("candidate.yaml", "effective.yaml", st.ConfigID, 64<<20); err != nil {
		return err
	}
	if err = move("state.json", "state.json", s.current, 64<<20); err != nil {
		return err
	}
	if err = syncDir(filepath.Join(s.dir, "runtime")); err != nil {
		return err
	}
	if err = syncDir(s.dir); err != nil {
		return err
	}
	s.configID, s.localID = st.ConfigID, st.LocalID
	s.prune(&st)
	return nil
}

func (s *Store) prune(st *State) {
	live := map[string]bool{}
	for _, p := range st.Profiles {
		live[p.ID] = true
	}
	for _, name := range []string{"subscriptions", "objects", "transactions"} {
		dir := filepath.Join(s.dir, name)
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			continue
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			file := entry.Name()
			id, sub := strings.CutSuffix(file, ".yaml")
			removed := name == "subscriptions" && sub && validProfile(id) && !live[id]
			legacy := name != "subscriptions" && valid(file)
			if (removed || legacy) && entry.Type().IsRegular() {
				_ = os.Remove(filepath.Join(dir, file))
			}
		}
		if name != "subscriptions" {
			_ = os.Remove(dir)
		}
	}
}

const MaxLocal = 128 << 10

func (s *State) selectionRows(group string) (*[]Selection, string) {
	if strings.HasPrefix(group, "local::") {
		return &s.LocalSelections, "local::"
	}
	p := s.owner(group)
	return &p.Selections, p.ID + "::"
}

func (s *State) HasSelection(choice Selection) bool {
	rows, _ := s.selectionRows(choice.Group)
	return slices.Contains(*rows, choice)
}

func (s *State) Choose(group, id string) {
	rows, prefix := s.selectionRows(group)
	choice := Selection{Group: group, ID: id}
	for i, old := range *rows {
		if old.Group == group || prefix+old.Group == group {
			(*rows)[i] = choice
			return
		}
	}
	*rows = append(*rows, choice)
}

func (s *State) owner(group string) *Profile {
	if id, _, ok := strings.Cut(group, "::"); ok {
		for i := range s.Profiles {
			if s.Profiles[i].ID == id {
				return &s.Profiles[i]
			}
		}
	}
	return s.Active()
}

func (s *State) Selections() []Selection {
	result := slices.Clone(s.LocalSelections)
	for i := range s.Profiles {
		for _, sel := range s.Profiles[i].Selections {
			if !strings.Contains(sel.Group, "::") && sel.Group != "GLOBAL" {
				sel.Group = s.Profiles[i].ID + "::" + sel.Group
			}
			if s.Profiles[i].ID == s.ActiveID || strings.HasPrefix(sel.Group, s.Profiles[i].ID+"::") {
				result = append(result, sel)
			}
		}
	}
	return result
}
