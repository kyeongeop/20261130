package rules

import "testing"

func TestParsePath(t *testing.T) {
	cases := []struct {
		raw   string
		pass  bool
		count int
	}{
		{"user.phone", true, 2},
		{"items[0].id", true, 3},
		{"items[*].id", true, 3},
		{"users.*.phone", true, 3},
		{"a..b", false, 0},
		{".leading", false, 0},
		{"trailing.", false, 0},
		{"arr[abc]", false, 0},
		{"arr[1", false, 0},
		{"", false, 0},
	}
	for _, tc := range cases {
		segs, err := ParsePath(tc.raw)
		if tc.pass && err != nil {
			t.Errorf("ParsePath(%q) unexpected error: %v", tc.raw, err)
		}
		if !tc.pass && err == nil {
			t.Errorf("ParsePath(%q) expected error, got %v", tc.raw, segs)
		}
		if tc.pass && len(segs) != tc.count {
			t.Errorf("ParsePath(%q) got %d segments, want %d", tc.raw, len(segs), tc.count)
		}
	}
}

func baseRule(id string, priority int) Rule {
	return Rule{
		ID: id, Name: "规则 " + id, FieldPath: "user." + id,
		ValueType: TypeString, Action: ActionMask,
		Params:   ActionParams{MaskChar: "*", KeepPrefix: 1, KeepSuffix: 1},
		Priority: priority, Enabled: true,
	}
}

func TestValidateAcceptsHealthyRuleSet(t *testing.T) {
	report := Validate([]Rule{baseRule("a", 10), baseRule("b", 20)})
	if !report.Publishable {
		t.Fatalf("expected publishable, got errors=%d issues=%v", report.Errors, report.Issues)
	}
}

func TestValidateRejectsBrokenRule(t *testing.T) {
	bad := baseRule("a", 10)
	bad.FieldPath = "a..b"
	bad.ValueType = "object"
	bad.Action = "redact"
	bad.Params.MaskChar = "**"
	bad.Exceptions = []Exception{
		{ContextPath: "a..b", Values: []string{"x"}},
		{ContextPath: "env", Values: nil},
	}
	bad.Priority = -1

	report := Validate([]Rule{bad})
	if report.Publishable {
		t.Fatal("broken rule must not be publishable")
	}
	wantCodes := map[string]bool{
		"FIELD_PATH_INVALID":     false,
		"VALUE_TYPE_INVALID":     false,
		"ACTION_INVALID":         false,
		"MASK_CHAR_INVALID":      false,
		"PRIORITY_INVALID":       false,
		"EXCEPTION_PATH_INVALID": false,
		"EXCEPTION_VALUES_EMPTY": false,
	}
	for _, issue := range report.Issues {
		if _, ok := wantCodes[issue.Code]; ok {
			wantCodes[issue.Code] = true
		}
	}
	for code, found := range wantCodes {
		if !found {
			t.Errorf("expected issue code %s, got %v", code, report.Issues)
		}
	}
}

func TestAmbiguousPriorityBlocksPublish(t *testing.T) {
	first := baseRule("a", 10)
	second := baseRule("b", 10)
	second.FieldPath = first.FieldPath

	report := Validate([]Rule{first, second})
	if report.Publishable {
		t.Fatal("same-path rules with equal priority must block publish")
	}
	found := false
	for _, conflict := range report.Conflicts {
		if conflict.FieldPath == first.FieldPath && !conflict.Resolved {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected unresolved conflict, got %+v", report.Conflicts)
	}
}

func TestResolvedConflictStillShown(t *testing.T) {
	first := baseRule("a", 10)
	second := baseRule("b", 20)
	second.FieldPath = first.FieldPath

	report := Validate([]Rule{first, second})
	if !report.Publishable {
		t.Fatal("distinct priorities should keep the set publishable")
	}
	if len(report.Conflicts) != 1 || !report.Conflicts[0].Resolved {
		t.Fatalf("expected one resolved conflict, got %+v", report.Conflicts)
	}
}

func TestDuplicateIDRejected(t *testing.T) {
	first := baseRule("dup", 10)
	second := baseRule("dup", 20)
	report := Validate([]Rule{first, second})
	for _, issue := range report.Issues {
		if issue.Code == "RULE_ID_DUPLICATE" {
			return
		}
	}
	t.Fatalf("expected RULE_ID_DUPLICATE, got %+v", report.Issues)
}
