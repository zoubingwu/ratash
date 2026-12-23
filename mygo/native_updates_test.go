package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zoubingwu/ratash/mygo/internal/manifest"
)

func TestDesktopUpdateRequiresMatchingInstallation(t *testing.T) {
	_, suffix := releaseTarget()
	const v = "1.2.3"
	feed := manifest.Feed{Version: v, Asset: manifest.Asset{
		URL:  releases + "/download/v" + v + "/ratash-desktop-" + v + "-" + platform + ".tar.gz",
		Size: 100, Signature: "signed",
	}}
	r := manifest.Release{Version: v, Native: "mygo-v1", Runtime: "system", MacRuntime: "mac", Updates: map[string]manifest.Feed{platform: feed},
		Installers: []manifest.Installer{{Name: "ratash-" + v + "-" + suffix, Size: 200, SHA256: strings.Repeat("a", 64)}}}
	matching := "system"
	if platform == "darwin-arm64" {
		matching = "mac"
	}
	for _, installed := range []string{"", "old", "system", "mac"} {
		_, pkg, err := releaseFor(r, suffix, installed)
		if err != nil || (pkg.feed != nil) != (installed == matching) {
			t.Fatalf("wrong update for runtime %q: %v", installed, err)
		}
	}
	// A malformed matching feed must not become a disruptive system update.
	feed.URL = strings.Replace(feed.URL, "/v1.2.3/", "/v1.2.2/", 1)
	r.Updates[platform] = feed
	if _, _, err := releaseFor(r, suffix, matching); err != invalidRelease {
		t.Fatal("accepted an archive from another tag")
	}
}

// The system shortcut always launches the original package first. It must
// preserve a newer per-user desktop until the system package changes.
func TestDesktopLauncherAcrossFullUpgrade(t *testing.T) {
	dir := t.TempDir()
	system := filepath.Join(dir, "system")
	client := filepath.Join(dir, "user", "app", "Ratash")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0700); err != nil {
			t.Fatal(err)
		}
	}
	launch := func(base, want string) {
		t.Helper()
		if err := seedDesktop(system, client, base); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(client); err != nil || string(got) != want {
			t.Fatalf("launcher returned %q: %v", got, err)
		}
	}
	write(system, "original")
	launch("one", "original")
	write(client, "patched")
	launch("one", "patched")
	write(system, "upgraded")
	launch("two", "upgraded")
}
