package main

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

func TestLifecycleFailure(t *testing.T) {
	const message = "The Ratash state directory is unavailable"
	data := []byte(`{"schema_version":1,"error":{"code":"internal","message":"` + message + `"}}`)
	exit := &exec.ExitError{Stderr: data}
	if err := lifecycleResult("start", nil, exit); err == nil || err.Error() != message {
		t.Fatalf("lost CLI failure: %v", err)
	}
	exit.Stderr = []byte("unstructured diagnostic")
	if err := lifecycleResult("start", nil, exit); err == nil || err.Error() != "Could not start Ratash." {
		t.Fatalf("unexpected fallback: %v", err)
	}
	if err := lifecycleResult("start", nil, os.ErrNotExist); err == nil || !strings.Contains(err.Error(), "CLI") {
		t.Fatalf("missing installation hint: %v", err)
	}
}
