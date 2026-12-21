// Package manifest authenticates a tag-pinned desktop release before the
// installer names, sizes and hashes become trusted input.
package manifest

import (
	"crypto/ed25519"
	"encoding/base64"
)

// The public key already pinned by the V1 desktop. The prefix separates
// installer manifests from all earlier messages signed with this key.
const publicKey = "Ad0EromkoWxZ5hKqT0dlTGJzHwOssIbhTRdkvUcTkic="

func Message(body []byte) []byte {
	return append([]byte("Ratash desktop.json v1\x00"), body...)
}

func Verify(body, signature []byte) bool {
	pub, err := base64.StdEncoding.DecodeString(publicKey)
	return err == nil && len(pub) == ed25519.PublicKeySize && ed25519.Verify(pub, Message(body), signature)
}
