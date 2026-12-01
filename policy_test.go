package desensitize

import (
	"errors"
	"testing"
)

func TestCompilePolicyRejectsMalformedRules(t *testing.T) {
	tests := []struct {
		name   string
		policy Policy
	}{
		{
			name:   "missing replacement path",
			policy: Policy{FieldReplacements: []FieldReplacement{{Replacement: "x"}}},
		},
		{
			name:   "invalid path",
			policy: Policy{FieldReplacements: []FieldReplacement{{Path: "events[0", Replacement: "x"}}},
		},
		{
			name:   "negative keep length",
			policy: Policy{TokenMasks: []TokenMask{{Path: "token", KeepPrefix: -1}}},
		},
		{
			name:   "invalid mask regex",
			policy: Policy{TokenMasks: []TokenMask{{Pattern: "("}}},
		},
		{
			name:   "invalid capture group",
			policy: Policy{TokenMasks: []TokenMask{{Pattern: "(a)", Group: 2}}},
		},
		{
			name: "match exception without pattern",
			policy: Policy{ContextExceptions: []ContextException{
				{Path: "message", Scope: "match"},
			}},
		},
		{
			name: "field exception without path",
			policy: Policy{ContextExceptions: []ContextException{
				{Pattern: "secret"},
			}},
		},
		{
			name: "invalid condition path",
			policy: Policy{ContextExceptions: []ContextException{
				{Path: "message", When: []Condition{{Path: "bad["}}},
			}},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := compilePolicy(test.policy)
			if err == nil {
				t.Fatal("expected an error")
			}
			if !errors.Is(err, ErrInvalidPolicy) {
				t.Fatalf("expected ErrInvalidPolicy, got %v", err)
			}
		})
	}
}

func TestPolicyRejectsUnknownStepType(t *testing.T) {
	var policy Policy
	err := policy.UnmarshalJSON([]byte(`{"steps":[{"type":"unknown"}]}`))
	if err == nil {
		t.Fatal("expected an error")
	}
}
