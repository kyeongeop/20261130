// Package security provides non-reversible fingerprints for key material so
// that full secrets never need to be stored or rendered by the console.
package security

import (
	"crypto/sha256"
	"encoding/hex"
)

const shortFingerprintLength = 12

// Fingerprint returns a short, non-reversible fingerprint of the supplied key
// material. Only the fingerprint is retained; callers must discard the secret
// immediately after calling this function.
func Fingerprint(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return "SHA256:" + hex.EncodeToString(sum[:])[:shortFingerprintLength]
}

// StableID derives a deterministic identifier for a key entry so that
// re-importing the same service configuration upserts instead of duplicating.
func StableID(parts ...string) string {
	sum := sha256.Sum256([]byte(join(parts)))
	return hex.EncodeToString(sum[:])[:16]
}

func join(parts []string) string {
	out := ""
	for i, part := range parts {
		if i > 0 {
			out += "|"
		}
		out += part
	}
	return out
}
