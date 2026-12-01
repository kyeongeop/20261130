package desensitize

import "testing"

func numberJSON(t *testing.T, text string) any {
	t.Helper()
	value, err := decodeJSON([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestEvaluateRuleOperators(t *testing.T) {
	data := numberJSON(t, `{
		"event": {"message": "failed login from 10.0.0.1", "severity": 7},
		"tags": ["auth", "external"],
		"user": {"email": "a@example.com"},
		"present": null
	}`)
	tests := []struct {
		name    string
		matcher Matcher
		want    bool
	}{
		{"equals", Matcher{Path: "event.severity", Op: "equals", Value: numberJSON(t, "7")}, true},
		{"not equals", Matcher{Path: "event.severity", Op: "not_equals", Value: numberJSON(t, "8")}, true},
		{"contains string", Matcher{Path: "event.message", Op: "contains", Value: "login"}, true},
		{"regex", Matcher{Path: "event.message", Op: "regex", Value: `\b10\.0\.0\.\d+\b`}, true},
		{"not regex", Matcher{Path: "event.message", Op: "not_regex", Value: `\b192\.168\.`}, true},
		{"exists", Matcher{Path: "event.message", Op: "exists"}, true},
		{"not exists", Matcher{Path: "event.missing", Op: "exists", Value: false}, true},
		{"in", Matcher{Path: "tags", Op: "in", Value: numberJSON(t, `["auth","other"]`)}, true},
		{"prefix", Matcher{Path: "event.message", Op: "prefix", Value: "failed"}, true},
		{"suffix", Matcher{Path: "event.message", Op: "suffix", Value: "10.0.0.1"}, true},
		{"gt", Matcher{Path: "event.severity", Op: "gt", Value: numberJSON(t, "5")}, true},
		{"lte", Matcher{Path: "event.severity", Op: "lte", Value: numberJSON(t, "7")}, true},
		{"length", Matcher{Path: "event.message", Op: "length", Value: numberJSON(t, "26")}, true},
		{"array contains", Matcher{Path: "tags", Op: "contains", Value: "external"}, true},
		{"null exists", Matcher{Path: "present", Op: "exists"}, true},
		{"wildcard equals", Matcher{Path: "tags.*", Op: "equals", Value: "auth"}, true},
		{"wrong value", Matcher{Path: "event.severity", Op: "equals", Value: numberJSON(t, "8")}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := EvaluateMatcher(test.matcher, data)
			if err != nil {
				t.Fatal(err)
			}
			if got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestEvaluateRuleModeAnyAndAll(t *testing.T) {
	data := numberJSON(t, `{"event":{"action":"login","severity":3}}`)
	all := Rule{ID: "all", Matchers: []Matcher{
		{Path: "event.action", Op: "equals", Value: "login"},
		{Path: "event.severity", Op: "gt", Value: numberJSON(t, "5")},
	}}
	matched, err := EvaluateRule(all, data)
	if err != nil {
		t.Fatal(err)
	}
	if matched {
		t.Fatal("all mode should fail when one matcher fails")
	}
	any := all
	any.Mode = "any"
	matched, err = EvaluateRule(any, data)
	if err != nil {
		t.Fatal(err)
	}
	if !matched {
		t.Fatal("any mode should pass when one matcher passes")
	}
}

func TestEvaluateMatcherRejectsInvalidRegex(t *testing.T) {
	_, err := EvaluateMatcher(Matcher{Path: "event.message", Op: "regex", Value: "("}, map[string]any{})
	if err == nil {
		t.Fatal("expected an invalid regex error")
	}
}

func TestEvaluateMatcherNotOperatorsRequireAPresentField(t *testing.T) {
	data := map[string]any{"event": map[string]any{"message": "safe"}}
	matched, err := EvaluateMatcher(Matcher{Path: "event.missing", Op: "not_equals", Value: "x"}, data)
	if err != nil {
		t.Fatal(err)
	}
	if matched {
		t.Fatal("not_equals should not pass when the field is missing")
	}
}
