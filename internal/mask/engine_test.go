package mask

import (
	"encoding/json"
	"testing"

	"logmask/internal/rules"
)

func decode(t *testing.T, raw string) any {
	t.Helper()
	var entry any
	if err := json.Unmarshal([]byte(raw), &entry); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return entry
}

func asMap(t *testing.T, node any) map[string]any {
	t.Helper()
	object, ok := node.(map[string]any)
	if !ok {
		t.Fatalf("expected map, got %T", node)
	}
	return object
}

func TestMaskStringWithPrefixSuffix(t *testing.T) {
	entry := decode(t, `{"user":{"phone":"13812345678"}}`)
	rule := rules.Rule{
		ID: "r1", Name: "phone", FieldPath: "user.phone",
		ValueType: rules.TypeString, Action: rules.ActionMask,
		Params:   rules.ActionParams{MaskChar: "*", KeepPrefix: 3, KeepSuffix: 2},
		Priority: 10, Enabled: true,
	}
	result := asMap(t, Apply(entry, []rules.Rule{rule}))
	user := asMap(t, result["user"])
	if user["phone"] != "138******78" {
		t.Fatalf("unexpected mask result: %v", user["phone"])
	}
}

func TestRemoveAndWildcardPath(t *testing.T) {
	entry := decode(t, `{"login":{"password":"p"},"nested":{"password":"q","name":"keep"}}`)
	rule := rules.Rule{
		ID: "r1", Name: "remove password", FieldPath: "*.password",
		ValueType: rules.TypeAny, Action: rules.ActionRemove,
		Priority: 10, Enabled: true,
	}
	result := asMap(t, Apply(entry, []rules.Rule{rule}))
	login := asMap(t, result["login"])
	nested := asMap(t, result["nested"])
	if _, ok := login["password"]; ok {
		t.Fatal("login.password should be removed")
	}
	if _, ok := nested["password"]; ok {
		t.Fatal("nested.password should be removed")
	}
	if nested["name"] != "keep" {
		t.Fatal("unrelated field must be untouched")
	}
}

func TestArrayIndexAndWildcard(t *testing.T) {
	entry := decode(t, `{"items":[{"id":"a"},{"id":"b"}]}`)
	rule := rules.Rule{
		ID: "r1", Name: "item id", FieldPath: "items[*].id",
		ValueType: rules.TypeString, Action: rules.ActionHash,
		Priority: 10, Enabled: true,
	}
	result := asMap(t, Apply(entry, []rules.Rule{rule}))
	items := result["items"].([]any)
	for _, item := range items {
		value := asMap(t, item)["id"].(string)
		if len(value) != 23 || value[:7] != "sha256:" {
			t.Fatalf("hash format wrong: %v", value)
		}
	}

	entry2 := decode(t, `{"items":[{"id":"a"},{"id":"b"}]}`)
	indexRule := rule
	indexRule.FieldPath = "items[0].id"
	result2 := asMap(t, Apply(entry2, []rules.Rule{indexRule}))
	items2 := result2["items"].([]any)
	if _, ok := asMap(t, items2[0])["id"].(string); !ok {
		t.Fatal("indexed element should be hashed")
	}
	if asMap(t, items2[1])["id"] != "b" {
		t.Fatal("non-indexed element must be untouched")
	}
}

func TestPriorityFirstMatchWinsAndKeep(t *testing.T) {
	entry := decode(t, `{"user":{"phone":"13812345678"}}`)
	keep := rules.Rule{
		ID: "keep", Name: "retain", FieldPath: "user.phone",
		ValueType: rules.TypeString, Action: rules.ActionKeep,
		Priority: 5, Enabled: true,
	}
	mask := rules.Rule{
		ID: "mask", Name: "mask", FieldPath: "user.phone",
		ValueType: rules.TypeString, Action: rules.ActionMask,
		Params:   rules.ActionParams{MaskChar: "*"},
		Priority: 10, Enabled: true,
	}
	result := asMap(t, Apply(entry, []rules.Rule{mask, keep}))
	user := asMap(t, result["user"])
	if user["phone"] != "13812345678" {
		t.Fatalf("higher-priority keep should win, got %v", user["phone"])
	}
}

func TestExceptionSkipsRule(t *testing.T) {
	entry := decode(t, `{"env":"dev","user":{"phone":"13812345678"}}`)
	rule := rules.Rule{
		ID: "r1", Name: "phone", FieldPath: "user.phone",
		ValueType: rules.TypeString, Action: rules.ActionMask,
		Params:   rules.ActionParams{MaskChar: "*"},
		Priority: 10, Enabled: true,
		Exceptions: []rules.Exception{
			{ContextPath: "env", Values: []string{"dev", "test"}},
		},
	}
	result := asMap(t, Apply(entry, []rules.Rule{rule}))
	user := asMap(t, result["user"])
	if user["phone"] != "13812345678" {
		t.Fatalf("exception should skip masking in dev, got %v", user["phone"])
	}
}

func TestValueTypeMismatchSkipped(t *testing.T) {
	entry := decode(t, `{"user":{"age":30}}`)
	rule := rules.Rule{
		ID: "r1", Name: "age", FieldPath: "user.age",
		ValueType: rules.TypeString, Action: rules.ActionMask,
		Params:   rules.ActionParams{MaskChar: "*"},
		Priority: 10, Enabled: true,
	}
	result := asMap(t, Apply(entry, []rules.Rule{rule}))
	user := asMap(t, result["user"])
	if user["age"].(float64) != 30 {
		t.Fatal("type mismatch should leave the number untouched")
	}
}

func TestDisabledRuleIgnored(t *testing.T) {
	entry := decode(t, `{"user":{"phone":"13812345678"}}`)
	rule := rules.Rule{
		ID: "r1", Name: "phone", FieldPath: "user.phone",
		ValueType: rules.TypeString, Action: rules.ActionRemove,
		Priority: 10, Enabled: false,
	}
	result := asMap(t, Apply(entry, []rules.Rule{rule}))
	user := asMap(t, result["user"])
	if user["phone"] != "13812345678" {
		t.Fatal("disabled rule must not run")
	}
}
