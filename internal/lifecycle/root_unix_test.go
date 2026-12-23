//go:build linux || darwin

package lifecycle

import (
	"os"
	"testing"
)

func TestStateRootPermissions(t *testing.T) {
	root := t.TempDir()
	for mode, allowed := range map[os.FileMode]bool{0700: true, 0750: true, 0755: true, 0775: false, 0702: false, 0500: false} {
		if err := os.Chmod(root, mode); err != nil {
			t.Fatal(err)
		}
		if err := ensure(root); (err == nil) != allowed {
			t.Fatalf("ensure(%#o) returned %v", mode, err)
		}
	}
	if err := os.Chmod(root, 0755); err != nil {
		t.Fatal(err)
	}
	lease, err := acquire(root, "lifecycle")
	if err != nil {
		t.Fatal(err)
	}
	lease.Close()
	if err := os.Chmod(lease.Name(), 0644); err != nil {
		t.Fatal(err)
	}
	if f, err := acquire(root, "lifecycle"); err == nil {
		f.Close()
		t.Fatal("accepted a non-private lease")
	}
}
