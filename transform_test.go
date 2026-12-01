package desensitize

import (
	"strings"
	"testing"
)

func mustCompilePolicy(t *testing.T, policy Policy) *compiledPolicy {
	t.Helper()
	compiled, err := compilePolicy(policy)
	if err != nil {
		t.Fatal(err)
	}
	return compiled
}

func TestFieldReplacementAndTokenMask(t *testing.T) {
	policy := Policy{
		FieldReplacements: []FieldReplacement{
			{ID: "email", Path: "user.email", Replacement: "[EMAIL]"},
			{ID: "ip", Paths: []string{"net.src", "net.dst"}, Replacement: "[IP]"},
		},
		TokenMasks: []TokenMask{
			{ID: "auth", Path: "auth.token", KeepPrefix: 3, KeepSuffix: 2},
			{ID: "message", Path: "message", Pattern: `(?i)token=([a-z0-9-]{6,})`, KeepPrefix: 2, KeepSuffix: 1},
		},
	}
	data := map[string]any{
		"user":    map[string]any{"email": "alice@corp.example"},
		"net":     map[string]any{"src": "203.0.113.1", "dst": "10.0.0.2"},
		"auth":    map[string]any{"token": "tok_live_abcdef"},
		"message": "login token=abcdef123 endpoint",
	}
	result, err := sanitizeData(mustCompilePolicy(t, policy), data)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"user":    map[string]any{"email": "[EMAIL]"},
		"net":     map[string]any{"src": "[IP]", "dst": "[IP]"},
		"auth":    map[string]any{"token": "tok" + strings.Repeat("*", 10) + "ef"},
		"message": "login token=ab" + strings.Repeat("*", 6) + "3 endpoint",
	}
	if !equalJSON(result.Data, want) {
		t.Fatalf("unexpected sanitized data:\n got %#v\nwant %#v", result.Data, want)
	}
	if actionCount(result.Replacements) != 3 {
		t.Fatalf("expected 3 replacements, got %#v", result.Replacements)
	}
	if actionCount(result.Masks) != 2 {
		t.Fatalf("expected 2 masks, got %#v", result.Masks)
	}
	if !equalJSON(data["auth"].(map[string]any)["token"], "tok_live_abcdef") {
		t.Fatal("input sample was mutated")
	}
}

func TestDefaultTokenPatternsMaskBearerAndJWT(t *testing.T) {
	policy := Policy{
		TokenMasks: []TokenMask{{ID: "defaults"}},
	}
	data := map[string]any{
		"message": "Authorization: Bearer abcdefghijklmnop and eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefghijklmnop",
	}
	result, err := sanitizeData(mustCompilePolicy(t, policy), data)
	if err != nil {
		t.Fatal(err)
	}
	message := result.Data.(map[string]any)["message"].(string)
	if message == data["message"].(string) {
		t.Fatalf("default patterns did not mask anything: %q", message)
	}
	if actionCount(result.Masks) < 2 {
		t.Fatalf("expected bearer and JWT masks, got %#v", result.Masks)
	}
	if strings.Contains(message, "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxMjM0NTY3ODkwIn0.abcdefghijklmnop") {
		t.Fatalf("JWT was left intact: %q", message)
	}
}

func TestContextExceptionProtectsWholeField(t *testing.T) {
	policy := Policy{
		FieldReplacements: []FieldReplacement{
			{ID: "email", Path: "actor.email", Replacement: "[EMAIL]"},
		},
		ContextExceptions: []ContextException{
			{
				ID:      "docs-domain",
				Path:    "actor.email",
				Pattern: `@example\.(com|test)$`,
				Reason:  "documentation address",
			},
		},
	}
	data := map[string]any{
		"actor": map[string]any{"email": "analyst@example.com"},
	}
	result, err := sanitizeData(mustCompilePolicy(t, policy), data)
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Data.(map[string]any)["actor"].(map[string]any)["email"]; got != "analyst@example.com" {
		t.Fatalf("exception was not applied, got %#v", got)
	}
	if len(result.Replacements) != 0 {
		t.Fatalf("protected field should not be replaced: %#v", result.Replacements)
	}
	if len(result.Exceptions) != 1 || result.Exceptions[0].Count != 1 {
		t.Fatalf("unexpected exception report: %#v", result.Exceptions)
	}
}

func TestContextExceptionMatchScopeWithCondition(t *testing.T) {
	policy := Policy{
		TokenMasks: []TokenMask{
			{ID: "message-token", Path: "event.message", Pattern: `token=([a-z0-9-]{6,})`},
		},
		ContextExceptions: []ContextException{
			{
				ID:      "fixture-token",
				Path:    "event.message",
				Scope:   "match",
				Pattern: `token=test-[a-z0-9]+`,
				When: []Condition{
					{Path: "event.env", Op: "equals", Value: "test"},
				},
				Reason: "fixture data",
			},
		},
	}
	policyData := map[string]any{
		"event": map[string]any{
			"env":     "test",
			"message": "token=test-abcdef123 token=prod-abcdef123",
		},
	}
	result, err := sanitizeData(mustCompilePolicy(t, policy), policyData)
	if err != nil {
		t.Fatal(err)
	}
	message := result.Data.(map[string]any)["event"].(map[string]any)["message"].(string)
	if message != "token=test-abcdef123 token="+strings.Repeat("*", 14) {
		t.Fatalf("unexpected match-scope result: %q", message)
	}
	if len(result.Exceptions) != 1 || result.Exceptions[0].Count != 1 {
		t.Fatalf("unexpected exception report: %#v", result.Exceptions)
	}
}

func TestContextConditionFalseDoesNotProtect(t *testing.T) {
	policy := Policy{
		TokenMasks: []TokenMask{{ID: "token", Path: "message"}},
		ContextExceptions: []ContextException{
			{
				ID:      "only-test",
				Path:    "message",
				Scope:   "match",
				Pattern: `token=[a-z]+`,
				When:    []Condition{{Path: "env", Equals: "test"}},
			},
		},
	}
	data := map[string]any{"env": "prod", "message": "token=abcdef"}
	result, err := sanitizeData(mustCompilePolicy(t, policy), data)
	if err != nil {
		t.Fatal(err)
	}
	if result.Data.(map[string]any)["message"] != strings.Repeat("*", 12) {
		t.Fatalf("mask should still apply: %#v", result.Data)
	}
	if len(result.Exceptions) != 0 {
		t.Fatalf("exception should not be reported: %#v", result.Exceptions)
	}
}

func TestRootReplacementAndRootMask(t *testing.T) {
	policy := Policy{
		FieldReplacements: []FieldReplacement{
			{ID: "root", Path: "$", Replacement: "[REPLACED]"},
		},
	}
	result, err := sanitizeData(mustCompilePolicy(t, policy), "secret")
	if err != nil {
		t.Fatal(err)
	}
	if result.Data != "[REPLACED]" {
		t.Fatalf("root replacement not applied: %#v", result.Data)
	}

	maskPolicy := Policy{
		TokenMasks: []TokenMask{{ID: "root-mask", Path: "$", KeepPrefix: 2, KeepSuffix: 2}},
	}
	result, err = sanitizeData(mustCompilePolicy(t, maskPolicy), "abcdefgh")
	if err != nil {
		t.Fatal(err)
	}
	if result.Data != "ab****gh" {
		t.Fatalf("root mask not applied: %#v", result.Data)
	}
}

func TestWholeFieldMaskKeepsOnlyExceptionSpan(t *testing.T) {
	policy := Policy{
		TokenMasks: []TokenMask{{ID: "whole", Path: "message"}},
		ContextExceptions: []ContextException{
			{
				ID:      "fixture",
				Path:    "message",
				Scope:   "match",
				Pattern: `token=test-[a-z0-9]+`,
				Reason:  "fixture token",
			},
		},
	}
	data := map[string]any{"message": "token=test-abc token=prod-xyz"}
	result, err := sanitizeData(mustCompilePolicy(t, policy), data)
	if err != nil {
		t.Fatal(err)
	}
	message := result.Data.(map[string]any)["message"].(string)
	if !strings.HasPrefix(message, "token=test-abc") || strings.Contains(message, "prod-xyz") {
		t.Fatalf("unexpected partial exception result: %q", message)
	}
}

func TestBroadReplacementDoesNotDestroyProtectedChild(t *testing.T) {
	policy := Policy{
		FieldReplacements: []FieldReplacement{
			{ID: "whole-user", Path: "user", Replacement: "[USER]"},
		},
		ContextExceptions: []ContextException{
			{ID: "docs", Path: "user.email", Pattern: "@example.com$"},
		},
	}
	data := map[string]any{
		"user": map[string]any{"email": "analyst@example.com", "name": "analyst"},
	}
	result, err := sanitizeData(mustCompilePolicy(t, policy), data)
	if err != nil {
		t.Fatal(err)
	}
	user := result.Data.(map[string]any)["user"].(map[string]any)
	if user["email"] != "analyst@example.com" {
		t.Fatalf("protected child was destroyed: %#v", user)
	}
}
