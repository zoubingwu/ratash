package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestDesktopUpdateRequiresWritableBundle(t *testing.T) {
	if elevated() {
		t.Skip("requires an unprivileged desktop user")
	}
	parent := t.TempDir()
	app := filepath.Join(parent, "Ratash.app")
	if err := os.MkdirAll(filepath.Join(app, "Contents", "MacOS"), 0755); err != nil {
		t.Fatal(err)
	}
	original := desktopPath
	desktopPath = filepath.Join(app, "Contents", "MacOS", "Ratash")
	t.Cleanup(func() { desktopPath = original })

	if canReplaceDesktop() {
		t.Fatal("offered a desktop update without the bundled CLI")
	}
	helpers := filepath.Join(app, "Contents", "Helpers")
	if err := os.Mkdir(helpers, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(helpers, "ratash"), nil, 0755); err != nil {
		t.Fatal(err)
	}

	// A writable parent passes MyGo's probe even when its helper cannot move the bundle.
	if err := os.Chmod(app, 0555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(app, 0755) })
	if canReplaceDesktop() {
		t.Fatal("offered a desktop update for a protected bundle")
	}
	if err := os.Chmod(app, 0755); err != nil {
		t.Fatal(err)
	}
	if !canReplaceDesktop() {
		t.Fatal("expected a desktop update for a writable bundle")
	}
}
