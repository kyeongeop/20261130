package desensitize

import (
	"reflect"
	"testing"
)

func TestTransformPathDotBracketWildcardAndPointer(t *testing.T) {
	data := map[string]any{
		"user": map[string]any{
			"email": "a@example.com",
		},
		"events": []any{
			map[string]any{"token": "one"},
			map[string]any{"token": "two"},
		},
		"a.b": "quoted",
	}
	tests := []struct {
		path  string
		count int
	}{
		{"user.email", 1},
		{"events[0].token", 1},
		{"events.1.token", 1},
		{"events[*].token", 2},
		{"/user/email", 1},
		{`["a.b"]`, 1},
		{"$", 1},
	}
	for _, test := range tests {
		_, count, err := transformPath(data, test.path, func(_ string, value any) (any, bool) {
			return value, false
		})
		if err != nil {
			t.Fatalf("path %q: %v", test.path, err)
		}
		if count != 0 {
			t.Fatalf("path %q returned %d changes for a no-op callback", test.path, count)
		}
		values, err := collectPath(data, test.path)
		if err != nil {
			t.Fatalf("collect %q: %v", test.path, err)
		}
		if len(values) != test.count {
			t.Fatalf("collect %q returned %d values, want %d: %#v", test.path, len(values), test.count, values)
		}
	}
}

func TestTransformPathReplacesNestedArrayValue(t *testing.T) {
	data := map[string]any{
		"events": []any{
			map[string]any{"token": "one"},
			map[string]any{"token": "two"},
		},
	}
	_, count, err := transformPath(data, "events.*.token", func(_ string, value any) (any, bool) {
		return "[MASKED]", true
	})
	if err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("changed %d values, want 2", count)
	}
	want := map[string]any{
		"events": []any{
			map[string]any{"token": "[MASKED]"},
			map[string]any{"token": "[MASKED]"},
		},
	}
	if !equalJSON(data, want) {
		t.Fatalf("unexpected data: %#v", data)
	}
}

func TestParsePathRejectsUnterminatedBracket(t *testing.T) {
	if _, err := parsePath("events[0.token"); err == nil {
		t.Fatal("expected an error")
	}
}

func TestCloneJSONDoesNotShareContainers(t *testing.T) {
	original := map[string]any{
		"nested": []any{map[string]any{"value": "keep"}},
	}
	cloned := cloneJSON(original).(map[string]any)
	cloned["nested"].([]any)[0].(map[string]any)["value"] = "changed"
	if !equalJSON(original, map[string]any{
		"nested": []any{map[string]any{"value": "keep"}},
	}) {
		t.Fatalf("clone mutated original: %#v", original)
	}
}

func TestEqualJSONPreservesWideIntegers(t *testing.T) {
	left, err := decodeJSON([]byte(`{"n": 9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	right, err := decodeJSON([]byte(`{"n": 9007199254740993}`))
	if err != nil {
		t.Fatal(err)
	}
	if !equalJSON(left, right) {
		t.Fatal("equal numbers should compare equal")
	}
	other, err := decodeJSON([]byte(`{"n": 9007199254740992}`))
	if err != nil {
		t.Fatal(err)
	}
	if equalJSON(left, other) {
		t.Fatal("wide integers should not compare equal after float conversion")
	}
	if reflect.DeepEqual(left, right) == false {
		t.Fatal("decoded values should use the same JSON number representation")
	}
}
