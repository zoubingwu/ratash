package state

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// The fixture is an unmodified two-Profile store written by the V1 implementation.
func TestUpgradeAndInterruptedCommit(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile("testdata/v1.json")
	if err != nil {
		t.Fatal(err)
	}
	var files map[string]string
	if err = json.Unmarshal(b, &files); err != nil {
		t.Fatal(err)
	}
	for path, body := range files {
		if err = os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, path), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old, err := s.Load()
	if err != nil || old.Generation != 8 || len(old.Rules) != 2 || len(old.Profiles) != 2 || old.Active().Name != "Primary" || old.Profiles[1].LastError.Stage != "download" || len(old.Active().Selections) != 1 {
		t.Fatalf("invalid upgrade: %v", err)
	}
	next := old.Clone()
	next.Generation++
	next.Rules = next.Rules[1:]
	next.Active().Name = "Changed"
	local := Selection{Group: "local::Work", ID: old.Active().Selections[0].ID}
	next.Choose(local.Group, local.ID)
	if _, err = s.Prepare(next); err != nil {
		t.Fatal(err)
	}
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	before, err := s.Load()
	if err != nil || before.Active().Name != "Primary" || before.Generation != 8 {
		t.Fatalf("prepared state exposed: %v", err)
	}
	if err = s.Clear(); err != nil {
		t.Fatal(err)
	}
	id, err := s.Prepare(next)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Commit(id); err != nil {
		t.Fatal(err)
	}
	after, err := s.Load()
	if err != nil || after.Generation != 9 || len(after.Rules) != 1 || after.Active().Name != "Changed" || after.Active().Selections[0] != old.Active().Selections[0] {
		t.Fatalf("lost committed state: %v", err)
	}
	switched := after.Clone()
	switched.ActiveID = switched.Profiles[1].ID
	if !slices.Contains(switched.Selections(), local) {
		t.Fatal("lost local selection after switching the base")
	}
	for _, p := range after.Profiles {
		raw, err := s.Snapshot(&p)
		if err != nil || string(raw) != files["objects/"+p.Snapshot] {
			t.Fatal("lost original subscription", err)
		}
	}
	for _, name := range []string{"transactions", "objects"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Fatal("retained legacy history", name, err)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "subscriptions", after.Active().ID+".yaml"), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Load(); err == nil {
		t.Fatal("accepted an invalid snapshot digest")
	}
}

func TestSubscriptionRefreshRecovery(t *testing.T) {
	dir := t.TempDir()
	reopen := func() (*Store, *State) {
		t.Helper()
		s, err := Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		st, err := s.Load()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.Recover(st.Generation); err != nil {
			t.Fatal(err)
		}
		return s, st
	}
	s, st := reopen()
	const id = "67e55044-10b1-426f-9247-bb680e5fe0c8"
	st.ActiveID = id
	st.ActiveRevision, st.RulesRevision = 1, 1
	st.Profiles = []Profile{{ID: id, Name: "One", URL: "https://example.test/profile"}}
	name := id + ".yaml"
	file := filepath.Join(dir, "subscriptions", name)
	check := func(want string) {
		t.Helper()
		b, err := os.ReadFile(file)
		if err != nil || string(b) != want {
			t.Fatal("wrong subscription bytes", err)
		}
		entries, err := os.ReadDir(filepath.Dir(file))
		if err != nil || len(entries) != 1 || entries[0].Name() != name {
			t.Fatal("unexpected subscription history", entries, err)
		}
	}
	prepare := func(raw string) string {
		t.Helper()
		next := st.Clone()
		next.Generation++
		next.Active().Revision++
		next.Config = []byte("compiled " + raw)
		if err := next.Active().SetSnapshot([]byte(raw)); err != nil {
			t.Fatal(err)
		}
		tx, err := s.Prepare(next)
		if err != nil {
			t.Fatal(err)
		}
		return tx
	}
	if err := s.Commit(prepare("one")); err != nil {
		t.Fatal(err)
	}
	s, st = reopen()
	check("one")
	prepare("aborted")
	s, st = reopen()
	check("one")
	tx := prepare("two")
	check("one")
	if err := s.Commit(tx); err != nil {
		t.Fatal(err)
	}
	// Simulate an interruption after just the subscription rename.
	if err := os.Rename(filepath.Join(s.staging(), name), file); err != nil {
		t.Fatal(err)
	}
	s, st = reopen()
	check("two")
	if string(st.Config) != "compiled two" {
		t.Fatal("stale runtime")
	}
	if err := s.Commit(prepare("three")); err != nil {
		t.Fatal(err)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	check("three")
	if b, err := os.ReadFile(filepath.Join(dir, "runtime", "previous.yaml")); err != nil || string(b) != "compiled two" {
		t.Fatal("missing previous runtime", err)
	}
}
