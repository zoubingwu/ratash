package state

import (
	"encoding/json"
	"os"
	"path/filepath"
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
	if err = os.WriteFile(filepath.Join(dir, "objects", after.Active().Snapshot), []byte("corrupt"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Load(); err == nil {
		t.Fatal("accepted an invalid snapshot digest")
	}
}
