// Command sign-update signs MyGo payloads and the exact desktop.json bytes
// in the main-only release environment.
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/zoubingwu/ratash/mygo/internal/manifest"
)

func main() {
	if len(os.Args) != 2 {
		fatal("Usage: sign-update <desktop.json|--check>")
	}
	path := os.Args[1]
	body := []byte("key check")
	if path != "--check" {
		data, err := os.ReadFile(path)
		if err != nil || len(data) == 0 || len(data) > 1<<20 {
			fatal("Invalid desktop manifest.")
		}
		body = data
	}
	seed, err := base64.StdEncoding.DecodeString(strings.TrimSpace(os.Getenv("RATASH_UPDATE_KEY")))
	if err != nil || len(seed) != ed25519.SeedSize {
		fatal("Invalid desktop signing key.")
	}
	key := ed25519.NewKeyFromSeed(seed)
	if !manifest.Verify(body, ed25519.Sign(key, manifest.Message(body))) {
		fatal("The signing key does not match the desktop public key.")
	}
	if path == "--check" {
		return
	}
	var release manifest.Release
	if json.Unmarshal(body, &release) != nil || len(release.MacRuntime) != 64 || len(release.Runtime) != 64 || len(release.Updates) != 4 {
		fatal("Incomplete MyGo release.")
	}
	dir := filepath.Dir(path)
	for _, platform := range []string{"darwin-arm64", "windows-amd64", "linux-amd64", "linux-arm64"} {
		feed := release.Updates[platform]
		if feed.Version == "" || feed.Version != release.Version {
			fatal("Invalid MyGo feed version.")
		}
		sign(dir, key, &feed.Asset)
		for i := range feed.Deltas {
			sign(dir, key, &feed.Deltas[i])
		}
		release.Updates[platform] = feed
		writeJSON(filepath.Join(dir, "update-"+platform+".json"), feed)
	}
	body = writeJSON(path, release)
	sig := ed25519.Sign(key, manifest.Message(body))
	if os.WriteFile(path+".sig", sig, 0644) != nil {
		fatal("Could not save the desktop manifest signature.")
	}
}

func sign(dir string, key ed25519.PrivateKey, a *manifest.Asset) {
	name := filepath.Base(a.URL)
	if !strings.HasPrefix(name, "ratash-desktop-") {
		fatal("Unexpected MyGo asset name.")
	}
	data, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil || a.Size <= 0 || int64(len(data)) != a.Size {
		fatal("Missing or invalid MyGo asset.")
	}
	sum := sha256.Sum256(data)
	a.Signature = base64.StdEncoding.EncodeToString(ed25519.Sign(key, sum[:]))
}

func writeJSON(path string, value any) []byte {
	data, err := json.MarshalIndent(value, "", "  ")
	data = append(data, '\n')
	if err != nil || len(data) > 1<<20 || os.WriteFile(path, data, 0644) != nil {
		fatal("Could not save release metadata.")
	}
	return data
}

func fatal(s string) {
	fmt.Fprintln(os.Stderr, s)
	os.Exit(1)
}
