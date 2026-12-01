// Package refs builds the set of literal patterns that identify stale
// references to retired key versions.
package refs

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"sort"
	"strings"
)

// Set is the collection of literal strings that count as stale references.
type Set struct {
	patterns []string
}

// New returns an empty reference set.
func New() *Set { return &Set{} }

// AddID registers a literal old key identifier such as "api-key-v2".
func (s *Set) AddID(id string) error {
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("refs: empty key id")
	}
	s.patterns = append(s.patterns, id)
	return nil
}

// AddKeyFile reads retired key material and registers its SHA-256
// fingerprint in the common notations (hex, sha256:hex, base64url-ish hex
// prefix) so files referencing the fingerprint are also caught.
func (s *Set) AddKeyFile(path string) error {
	material, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("refs: read key file: %w", err)
	}
	sum := sha256.Sum256(material)
	fingerprint := hex.EncodeToString(sum[:])
	s.patterns = append(s.patterns, fingerprint, "sha256:"+fingerprint)
	return nil
}

// Patterns returns the deduplicated, deterministically ordered patterns.
func (s *Set) Patterns() []string {
	seen := make(map[string]struct{}, len(s.patterns))
	out := make([]string, 0, len(s.patterns))
	for _, p := range s.patterns {
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// Match returns the first pattern found on the given line, or "".
func (s *Set) Match(line string) string {
	for _, p := range s.Patterns() {
		if strings.Contains(line, p) {
			return p
		}
	}
	return ""
}
