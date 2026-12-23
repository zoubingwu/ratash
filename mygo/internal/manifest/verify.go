// Package manifest authenticates the tag-pinned release and its desktop feeds.
package manifest

import (
	"crypto/ed25519"
	_ "embed"
	"encoding/base64"
	"strings"
)

// The public key already pinned by the V1 desktop. The prefix separates
// installer manifests from all earlier messages signed with this key.
//
//go:embed public.key
var publicKey string

// Release keeps the V1 full installers alongside the native update feeds.
type Release struct {
	Version    string          `json:"version"`
	Native     string          `json:"native"`
	Runtime    string          `json:"runtime,omitempty"`
	MacRuntime string          `json:"mac_runtime,omitempty"`
	Installers []Installer     `json:"installers"`
	Updates    map[string]Feed `json:"updates,omitempty"`
}

func (r Release) RuntimeFor(platform string) string {
	if platform == "darwin-arm64" {
		return r.MacRuntime
	}
	return r.Runtime
}

type Installer struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Feed is the MyGo update manifest inside the signed desktop.json envelope.
type Feed struct {
	Version string `json:"version"`
	Asset
	Deltas []Asset `json:"deltas,omitempty"`
}

type Asset struct {
	From      string `json:"from,omitempty"`
	URL       string `json:"url"`
	Size      int64  `json:"size"`
	Signature string `json:"signature"`
}

func Message(body []byte) []byte {
	return append([]byte("Ratash desktop.json v1\x00"), body...)
}

func Verify(body, signature []byte) bool {
	return verify(Message(body), signature)
}

func VerifyAsset(digest []byte, signature string) bool {
	sig, err := base64.StdEncoding.DecodeString(signature)
	return err == nil && len(digest) == 32 && verify(digest, sig)
}

func verify(message, signature []byte) bool {
	pub, err := base64.StdEncoding.DecodeString(strings.TrimSpace(publicKey))
	return err == nil && len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, message, signature)
}
