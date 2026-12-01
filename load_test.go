package desensitize

import (
	"os"
	"path/filepath"
	"testing"
)

func TestLoadBundleAcceptsBareSampleAndAliases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sample.json")
	writeTestFile(t, path, `{
		"name": "bare-sample",
		"rule": "r1",
		"expected": true,
		"event": {"message": "login failed"}
	}`)
	bundle, err := LoadBundle(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(bundle.Samples) != 1 {
		t.Fatalf("unexpected samples: %#v", bundle.Samples)
	}
	sample := bundle.Samples[0]
	if sample.ID != "bare-sample" || sample.RuleID != "r1" || sample.Expected == nil || !*sample.Expected {
		t.Fatalf("aliases were not decoded: %#v", sample)
	}
	data, ok := sample.Data.(map[string]any)
	if !ok {
		t.Fatalf("unexpected data type: %T", sample.Data)
	}
	if _, exists := data["expected"]; exists {
		t.Fatalf("metadata leaked into bare sample data: %#v", data)
	}
	if _, exists := data["event"]; !exists {
		t.Fatalf("bare payload missing: %#v", data)
	}
}

func TestLoadPolicyAcceptsAliases(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.json")
	writeTestFile(t, path, `{
		"replacements": [{"id": "email", "paths": ["user.email"], "replacement": "[EMAIL]"}],
		"masks": [{"id": "token", "path": "auth.token"}],
		"exceptions": [{"id": "docs", "path": "user.email", "pattern": "@example.com$"}]
	}`)
	policy, err := LoadPolicy(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(policy.FieldReplacements) != 1 || len(policy.TokenMasks) != 1 || len(policy.ContextExceptions) != 1 {
		t.Fatalf("unexpected policy: %#v", policy)
	}
	if policy.Version != Version {
		t.Fatalf("version default not applied: %#v", policy)
	}
}

func TestLoadPolicyAcceptsTypedSteps(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy-steps.json")
	writeTestFile(t, path, `{
		"steps": [
			{"type": "field_replace", "field": "user.email", "value": "[EMAIL]"},
			{"type": "token_mask", "field": "auth.token", "regex": "(?i)token=([a-z0-9]+)"},
			{"type": "context_exception", "field": "user.email", "pattern": "@example.com$", "reason": "docs",
			 "when": [{"field": "user.role", "equals": "analyst", "operator": "equals"}]}
		]
	}`)
	policy, err := LoadPolicy(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(policy.FieldReplacements) != 1 || policy.FieldReplacements[0].Field != "user.email" {
		t.Fatalf("unexpected replacement steps: %#v", policy.FieldReplacements)
	}
	if len(policy.TokenMasks) != 1 || policy.TokenMasks[0].Regex == "" {
		t.Fatalf("unexpected mask steps: %#v", policy.TokenMasks)
	}
	if len(policy.ContextExceptions) != 1 || policy.ContextExceptions[0].Field != "user.email" {
		t.Fatalf("unexpected exception steps: %#v", policy.ContextExceptions)
	}
	if len(policy.ContextExceptions[0].When) != 1 || policy.ContextExceptions[0].When[0].Value != "analyst" {
		t.Fatalf("condition aliases were not decoded: %#v", policy.ContextExceptions[0].When)
	}
}

func TestLoadRulesAcceptsObjectAndArray(t *testing.T) {
	dir := t.TempDir()
	objectPath := filepath.Join(dir, "rules-object.json")
	arrayPath := filepath.Join(dir, "rules-array.json")
	writeTestFile(t, objectPath, `{"rules":[{"id":"r1","matchers":[]}]}`)
	writeTestFile(t, arrayPath, `[{"id":"r2","conditions":[{"field":"event.message","operator":"contains","value":"login"}]}]`)
	objectRules, err := LoadRules(objectPath)
	if err != nil {
		t.Fatal(err)
	}
	arrayRules, err := LoadRules(arrayPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(objectRules) != 1 || objectRules[0].ID != "r1" {
		t.Fatalf("unexpected object rules: %#v", objectRules)
	}
	if len(arrayRules) != 1 || arrayRules[0].ID != "r2" {
		t.Fatalf("unexpected array rules: %#v", arrayRules)
	}
	if len(arrayRules[0].Matchers) != 1 || arrayRules[0].Matchers[0].Op != "contains" {
		t.Fatalf("condition aliases were not decoded: %#v", arrayRules[0])
	}
}

func TestLoadPolicyRejectsMissingFile(t *testing.T) {
	_, err := LoadPolicy(filepath.Join(t.TempDir(), "missing.json"))
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestLoadBundleRejectsEmptyFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "empty.json")
	if err := os.WriteFile(path, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadBundle(path); err == nil {
		t.Fatal("expected an error")
	}
}
