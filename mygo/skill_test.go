package main

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSkillSetupPreservesExistingFiles(t *testing.T) {
	source, err := filepath.Abs("../skills/ratash")
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), skillDir)
	if installed, err := configureSkill(source, target, skillCheck); err != nil || installed {
		t.Fatalf("unexpected initial state: %v, %v", installed, err)
	}
	if _, err := os.Stat(filepath.Dir(target)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("checking the skill created a directory")
	}
	if installed, err := configureSkill(source, target, skillInstall); err != nil || !installed {
		t.Fatalf("install: %v, %v", installed, err)
	}
	if installed, err := configureSkill(source, target, skillCheck); err != nil || !installed {
		t.Fatalf("recheck: %v, %v", installed, err)
	}

	// A manual copy only counts as installed while both files still match.
	copyDir := filepath.Join(t.TempDir(), "ratash")
	if err := os.CopyFS(copyDir, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if installed, err := configureSkill(source, copyDir, skillCheck); err != nil || !installed {
		t.Fatalf("manual copy: %v, %v", installed, err)
	}
	metadata := filepath.Join(copyDir, "agents/openai.yaml")
	if err := os.WriteFile(metadata, []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	if installed, err := configureSkill(source, copyDir, skillInstall); err == nil || installed {
		t.Fatal("accepted a conflicting skill")
	}
	if got, err := os.ReadFile(metadata); err != nil || string(got) != "custom" {
		t.Fatal("overwrote user metadata")
	}
}

func TestWindowsSkillStartupSync(t *testing.T) {
	source := "../skills/ratash"
	bundle, err := readSkill(source)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "ratash")
	sync := func() {
		t.Helper()
		if ok, err := configureSkill(source, target, skillSync); err != nil || !ok {
			t.Fatalf("startup sync: %v, %v", ok, err)
		}
	}
	if ok, err := configureSkill(source, target, skillSync); err != nil || ok {
		t.Fatalf("unexpected install at startup: %v, %v", ok, err)
	}
	old := skillFiles{"old instructions", "old metadata"}
	if err := installSkillCopy(target, old); err != nil {
		t.Fatal(err)
	}
	sync()
	if got, err := readSkill(target); err != nil || got != bundle {
		t.Fatalf("copy did not follow the bundle: %v", err)
	}
	stamp, err := os.Stat(filepath.Join(target, skillStamp))
	if err != nil {
		t.Fatal(err)
	}
	sync()
	if after, err := os.Stat(filepath.Join(target, skillStamp)); err != nil || !os.SameFile(stamp, after) {
		t.Fatal("rewrote an up-to-date installation")
	}

	// Simulate an interrupted sync and a concurrent edit to the second file.
	next := skillFiles{"new instructions", "new metadata"}
	metadata := filepath.Join(target, skillNames[1])
	if err := os.WriteFile(metadata, []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := syncSkillCopy(target, next); err == nil || ok {
		t.Fatal("accepted a local change")
	}
	if got, err := readSkill(target); err != nil || got != (skillFiles{bundle[0], "custom"}) {
		t.Fatal("changed files despite a local edit")
	}
	if err := os.WriteFile(metadata, []byte(next[1]), 0o600); err != nil {
		t.Fatal(err)
	}
	if ok, err := syncSkillCopy(target, next); err != nil || !ok {
		t.Fatalf("could not resume partial sync: %v", err)
	}
	if got, err := readSkill(target); err != nil || got != next {
		t.Fatal("partial sync left stale instructions")
	}
	if err := os.Remove(filepath.Join(target, skillStamp)); err != nil {
		t.Fatal(err)
	}
	if ok, err := configureSkill(source, target, skillSync); err != nil || ok {
		t.Fatal("claimed an unmanaged copy")
	}
	if got, err := readSkill(target); err != nil || got != next {
		t.Fatal("overwrote an unmanaged copy")
	}
}
