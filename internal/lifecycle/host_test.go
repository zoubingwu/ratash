package lifecycle

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/zoubingwu/ratash/internal/state"
)

func TestOfflineStopOverridesResume(t *testing.T) {
	root := t.TempDir()
	if err := os.Chmod(root, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RATASH_STATE_DIR", root)
	if err := os.Mkdir(filepath.Join(root, "state"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := state.Atomic(filepath.Join(root, "state", "manifest.json"), []byte("{}")); err != nil {
		t.Fatal(err)
	}
	if connectionRequested(root) {
		t.Fatal("a saved profile is not consent")
	}
	if err := state.Atomic(filepath.Join(root, "connection"), []byte("connect")); err != nil {
		t.Fatal(err)
	}
	if !connectionRequested(root) {
		t.Fatal("lost saved intent")
	}
	if !Pause(t.Context()) || !connectionRequested(root) {
		t.Fatal("maintenance changed the saved connection intent")
	}
	if result := lifecycle(t.Context(), root, "stop"); result["error"] != nil {
		t.Fatal(result)
	}
	if connectionRequested(root) || !Resume(t.Context()) {
		t.Fatal("late resume did not honor stop")
	}
}
