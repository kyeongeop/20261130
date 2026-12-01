package rules_test

import (
	"errors"
	"testing"

	"detectionrules/rules"
	"detectionrules/variables"
)

func TestRenderReplacesAllStringFields(t *testing.T) {
	rule := rules.Rule{
		ID:          "probe-${environment}",
		Name:        "probe ${endpoint}",
		Description: "workers=${workers}, tls=${tls}",
		Condition:   `request.url == "${endpoint}${base_path}" && request.token == "${token}"`,
	}
	values := map[string]any{
		"environment": "test",
		"endpoint":    "https://test.example.com",
		"base_path":   "/tmp/collector",
		"workers":     float64(8),
		"tls":         false,
		"token":       "secret",
	}

	rendered, err := rule.Render(values)
	if err != nil {
		t.Fatalf("Render() error = %v", err)
	}
	if rendered.ID != "probe-test" {
		t.Errorf("ID = %q, want probe-test", rendered.ID)
	}
	if rendered.Name != "probe https://test.example.com" {
		t.Errorf("Name = %q", rendered.Name)
	}
	if rendered.Description != "workers=8, tls=false" {
		t.Errorf("Description = %q", rendered.Description)
	}
	if rendered.Condition != `request.url == "https://test.example.com/tmp/collector" && request.token == "secret"` {
		t.Errorf("Condition = %q", rendered.Condition)
	}
}

func TestRenderBlocksMissingPlaceholder(t *testing.T) {
	rule := rules.Rule{
		ID:        "probe",
		Condition: `request.url == "${endpoint}"`,
	}
	_, err := rule.Render(map[string]any{"other": "value"})
	if !errors.Is(err, rules.ErrMissingPlaceholder) {
		t.Fatalf("Render() error = %v, want ErrMissingPlaceholder", err)
	}
}

func TestRenderForEnvironmentUsesProfile(t *testing.T) {
	profile, err := variables.ParseProfile([]byte(`{
      "variables": [
        {
          "name": "endpoint",
          "type": "url",
          "default": "https://isolated.example.com",
          "environments": {"test": "https://test.example.com"}
        },
        {
          "name": "base_path",
          "type": "path",
          "default": "/opt/collector",
          "environments": {"test": "/tmp/collector"}
        }
      ]
    }`))
	if err != nil {
		t.Fatalf("ParseProfile() error = %v", err)
	}
	rule := rules.Rule{
		ID:        "probe",
		Condition: `request.url == "${endpoint}${base_path}"`,
	}

	testRule, err := rule.RenderForEnvironment(profile, "test")
	if err != nil {
		t.Fatalf("RenderForEnvironment(test) error = %v", err)
	}
	if testRule.Condition != `request.url == "https://test.example.com/tmp/collector"` {
		t.Fatalf("test Condition = %q", testRule.Condition)
	}

	isolatedRule, err := rule.RenderForEnvironment(profile, "isolated")
	if err != nil {
		t.Fatalf("RenderForEnvironment(isolated) error = %v", err)
	}
	if isolatedRule.Condition != `request.url == "https://isolated.example.com/opt/collector"` {
		t.Fatalf("isolated Condition = %q", isolatedRule.Condition)
	}
}

func TestRenderForEnvironmentBlocksMissingProfileValue(t *testing.T) {
	profile, err := variables.ParseProfile([]byte(`{
      "variables": [{
        "name": "endpoint",
        "type": "url",
        "environments": {"test": "https://test.example.com"}
      }]
    }`))
	if err != nil {
		t.Fatalf("ParseProfile() error = %v", err)
	}
	rule := rules.Rule{ID: "probe", Condition: `request.url == "${endpoint}"`}

	rendered, err := rule.RenderForEnvironment(profile, "isolated")
	if !errors.Is(err, variables.ErrMissingValue) {
		t.Fatalf("RenderForEnvironment() error = %v, want ErrMissingValue", err)
	}
	if rendered != (rules.Rule{}) {
		t.Fatalf("RenderForEnvironment() returned a partial rule: %+v", rendered)
	}
}
