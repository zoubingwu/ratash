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
	if installed, err := configureSkill(source, target, false); err != nil || installed {
		t.Fatalf("unexpected initial state: %v, %v", installed, err)
	}
	if _, err := os.Stat(filepath.Dir(target)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("checking the skill created a directory")
	}
	if installed, err := configureSkill(source, target, true); err != nil || !installed {
		t.Fatalf("install: %v, %v", installed, err)
	}
	if installed, err := configureSkill(source, target, false); err != nil || !installed {
		t.Fatalf("recheck: %v, %v", installed, err)
	}

	// A manual copy only counts as installed while both files still match.
	copyDir := filepath.Join(t.TempDir(), "ratash")
	if err := os.CopyFS(copyDir, os.DirFS(source)); err != nil {
		t.Fatal(err)
	}
	if installed, err := configureSkill(source, copyDir, false); err != nil || !installed {
		t.Fatalf("manual copy: %v, %v", installed, err)
	}
	metadata := filepath.Join(copyDir, "agents/openai.yaml")
	if err := os.WriteFile(metadata, []byte("custom"), 0o600); err != nil {
		t.Fatal(err)
	}
	if installed, err := configureSkill(source, copyDir, true); err == nil || installed {
		t.Fatal("accepted a conflicting skill")
	}
	if got, err := os.ReadFile(metadata); err != nil || string(got) != "custom" {
		t.Fatal("overwrote user metadata")
	}
}
