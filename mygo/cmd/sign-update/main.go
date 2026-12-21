// Command sign-update signs the exact desktop.json bytes in the main-only
// release environment. It never writes the key to disk or command arguments.
package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"fmt"
	"os"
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
	sig := ed25519.Sign(ed25519.NewKeyFromSeed(seed), manifest.Message(body))
	if !manifest.Verify(body, sig) {
		fatal("The signing key does not match the desktop public key.")
	}
	if path != "--check" && os.WriteFile(path+".sig", sig, 0644) != nil {
		fatal("Could not save the desktop manifest signature.")
	}
}

func fatal(s string) {
	fmt.Fprintln(os.Stderr, s)
	os.Exit(1)
}
