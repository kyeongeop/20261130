package redaction

import "testing"

func testRuleSet() RuleSet {
	return RuleSet{
		Version: "test-v1",
		Rules: []Rule{
			{
				ID:          "phone",
				Source:      "rules.json#phone",
				Kind:        "key",
				Keys:        []string{"phone", "mobile"},
				Replacement: "[REDACTED]",
				SkipValues:  []string{"unknown", "n/a", "-", "[REDACTED]", "***"},
			},
			{
				ID:          "authorization",
				Source:      "rules.json#authorization",
				Kind:        "key",
				Keys:        []string{"authorization"},
				Replacement: "[REDACTED]",
				TakeRest:    true,
				SkipValues:  []string{"unknown", "n/a", "-", "[REDACTED]", "***"},
			},
		},
	}
}

func TestRedactKeyValues(t *testing.T) {
	tests := []struct {
		name   string
		input  string
		output string
	}{
		{
			name:   "plain value stops at next field",
			input:  "phone=13800138000 status=ok",
			output: "phone=[REDACTED] status=ok",
		},
		{
			name:   "quoted JSON value keeps quotes",
			input:  `{"mobile":"138-0013-8000","trace_id":"abc"}`,
			output: `{"mobile":"[REDACTED]","trace_id":"abc"}`,
		},
		{
			name:   "single quoted value keeps quotes",
			input:  "mobile='13800138000' result=ok",
			output: "mobile='[REDACTED]' result=ok",
		},
		{
			name:   "spaces around separator",
			input:  "phone = 13800138000",
			output: "phone = [REDACTED]",
		},
		{
			name:   "query parameter value",
			input:  "GET /api?phone=13800138000&status=200",
			output: "GET /api?phone=[REDACTED]&status=200",
		},
		{
			name:   "authorization header consumes value with spaces",
			input:  "Authorization: Bearer live-token-123",
			output: "Authorization: [REDACTED]",
		},
		{
			name:   "take rest stops at comma",
			input:  "Authorization: Bearer live-token-123, status=200",
			output: "Authorization: [REDACTED], status=200",
		},
		{
			name:   "compound diagnostic key is not a partial match",
			input:  "phone_count=3 mobile_phone_count=2",
			output: "phone_count=3 mobile_phone_count=2",
		},
		{
			name:   "free-form message is not a key value",
			input:  `message="phone validation passed"`,
			output: `message="phone validation passed"`,
		},
		{
			name:   "unknown placeholder is retained",
			input:  "phone=unknown",
			output: "phone=unknown",
		},
		{
			name:   "masked placeholder is retained",
			input:  `{"phone":"[REDACTED]"}`,
			output: `{"phone":"[REDACTED]"}`,
		},
		{
			name:   "empty quoted value is retained",
			input:  `{"phone":""}`,
			output: `{"phone":""}`,
		},
	}

	set := testRuleSet()
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			result := set.Redact(test.input)
			if result.Output != test.output {
				t.Fatalf("output = %q, want %q", result.Output, test.output)
			}
		})
	}
}

func TestRedactReportsRuleSource(t *testing.T) {
	set := testRuleSet()
	result := set.Redact("phone=13800138000")

	if len(result.Matches) != 1 {
		t.Fatalf("matches = %d, want 1", len(result.Matches))
	}
	if result.Matches[0].RuleID != "phone" {
		t.Fatalf("rule id = %q, want phone", result.Matches[0].RuleID)
	}
	if result.Matches[0].Source != "rules.json#phone" {
		t.Fatalf("rule source = %q, want rules.json#phone", result.Matches[0].Source)
	}
}

func TestRedactReportsEveryOccurrence(t *testing.T) {
	set := testRuleSet()
	result := set.Redact("phone=13800138000 mobile=13900139000")

	if len(result.Matches) != 2 {
		t.Fatalf("matches = %d, want 2", len(result.Matches))
	}
	if result.Output != "phone=[REDACTED] mobile=[REDACTED]" {
		t.Fatalf("output = %q", result.Output)
	}
}

func TestRuleSetValidate(t *testing.T) {
	valid := testRuleSet()
	if err := valid.Validate(); err != nil {
		t.Fatalf("valid rule set rejected: %v", err)
	}

	tests := []struct {
		name string
		set  RuleSet
	}{
		{name: "missing version", set: RuleSet{Rules: valid.Rules}},
		{
			name: "duplicate id",
			set: RuleSet{Version: "v1", Rules: []Rule{
				{ID: "same", Source: "a", Kind: "key", Keys: []string{"x"}, Replacement: "[X]"},
				{ID: "same", Source: "b", Kind: "key", Keys: []string{"y"}, Replacement: "[Y]"},
			}},
		},
		{
			name: "unsupported kind",
			set: RuleSet{Version: "v1", Rules: []Rule{
				{ID: "r", Source: "a", Kind: "other", Keys: []string{"x"}, Replacement: "[X]"},
			}},
		},
		{
			name: "empty key",
			set: RuleSet{Version: "v1", Rules: []Rule{
				{ID: "r", Source: "a", Kind: "key", Keys: []string{""}, Replacement: "[X]"},
			}},
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if err := test.set.Validate(); err == nil {
				t.Fatal("invalid rule set accepted")
			}
		})
	}
}
