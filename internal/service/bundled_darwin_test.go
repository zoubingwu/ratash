//go:build !local_unsigned

package service

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCorePromotion(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, coreName)
	if err := os.WriteFile(path, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	prefix := corePrefix + strings.Repeat("a", 64) + "."
	installed := prefix + "0.3.9"
	if signedCoreID(path) != "" {
		t.Fatal("accepted unsigned Core")
	}
	for _, tc := range []struct {
		id   string
		size int64
	}{
		{"", 3}, {"ratash", 3}, {installed, 3}, {prefix + "0.3.8", 3}, {prefix + "0.3.10-dev", 3},
		{corePrefix + strings.Repeat("b", 64) + ".0.3.10", 3}, {prefix + "0.3.10", 4}, {prefix + "0.3.10", maxBinary + 1},
		{prefix + "0.3.10", 3},
	} {
		check := func(name string) string {
			if name == path {
				return installed
			}
			data, err := os.ReadFile(name)
			if err != nil || string(data) != "new" {
				t.Fatal("checked incomplete candidate")
			}
			return tc.id
		}
		a, err := promoteCore(path, strings.NewReader("new"), tc.size, check)
		want := "old"
		if tc.id == prefix+"0.3.10" && tc.size == 3 {
			want = "new"
			if err != nil || a != (asset{coreName, 3, hexDigest([]byte(want))}) {
				t.Fatalf("promotion: %v %v", a, err)
			}
		} else if err == nil {
			t.Fatalf("accepted %+v", tc)
		}
		data, err := os.ReadFile(path)
		entries, readErr := os.ReadDir(dir)
		if err != nil || string(data) != want || readErr != nil || len(entries) != 1 {
			t.Fatalf("bad installation after %+v", tc)
		}
	}
}
