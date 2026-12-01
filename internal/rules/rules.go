// Package rules loads and validates log desensitization rule sets.
package rules

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
)

// Rule is a single regex-based replacement rule.
type Rule struct {
	ID          string `json:"id"`
	Pattern     string `json:"pattern"`
	Replacement string `json:"replacement"`

	compiled *regexp.Regexp
}

// Set is a versioned collection of desensitization rules.
type Set struct {
	Version     string `json:"version"`
	Description string `json:"description"`
	// SkipPattern marks lines matching it as skipped instead of sanitized.
	SkipPattern string `json:"skip_pattern,omitempty"`
	Rules       []Rule `json:"rules"`

	skip       *regexp.Regexp
	sourceHash string
}

// Load reads, parses and validates a rule set from path.
func Load(path string) (*Set, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read rules %q: %w", path, err)
	}
	var set Set
	if err := json.Unmarshal(raw, &set); err != nil {
		return nil, fmt.Errorf("parse rules %q: %w", path, err)
	}
	if err := set.compile(); err != nil {
		return nil, err
	}
	sum := sha256.Sum256(raw)
	set.sourceHash = hex.EncodeToString(sum[:])
	return &set, nil
}

func (s *Set) compile() error {
	if s.Version == "" {
		return fmt.Errorf("rule set is missing a version")
	}
	if len(s.Rules) == 0 {
		return fmt.Errorf("rule set %q contains no rules", s.Version)
	}
	seen := make(map[string]bool, len(s.Rules))
	for i := range s.Rules {
		rule := &s.Rules[i]
		if rule.ID == "" {
			return fmt.Errorf("rule at index %d is missing an id", i)
		}
		if seen[rule.ID] {
			return fmt.Errorf("duplicate rule id %q", rule.ID)
		}
		seen[rule.ID] = true
		compiled, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return fmt.Errorf("compile rule %q: %w", rule.ID, err)
		}
		rule.compiled = compiled
	}
	if s.SkipPattern != "" {
		compiled, err := regexp.Compile(s.SkipPattern)
		if err != nil {
			return fmt.Errorf("compile skip pattern: %w", err)
		}
		s.skip = compiled
	}
	return nil
}

// Apply runs every rule on line in declaration order.
func (s *Set) Apply(line string) string {
	for i := range s.Rules {
		line = s.Rules[i].compiled.ReplaceAllString(line, s.Rules[i].Replacement)
	}
	return line
}

// ShouldSkip reports whether line must be skipped (blank or matching skip pattern).
func (s *Set) ShouldSkip(line string) bool {
	if line == "" {
		return true
	}
	return s.skip != nil && s.skip.MatchString(line)
}

// RuleIDs returns the ordered list of rule identifiers.
func (s *Set) RuleIDs() []string {
	ids := make([]string, len(s.Rules))
	for i := range s.Rules {
		ids[i] = s.Rules[i].ID
	}
	return ids
}

// SourceHash is the SHA-256 hex digest of the rule file bytes.
func (s *Set) SourceHash() string { return s.sourceHash }
