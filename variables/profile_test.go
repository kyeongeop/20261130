package variables_test

import (
	"errors"
	"testing"

	"detectionrules/variables"
)

const sampleProfile = `{
  "name": "collector",
  "variables": [
    {
      "name": "base_path",
      "type": "path",
      "default": "/var/lib/collector",
      "environments": {
        "test": "/tmp/collector",
        "office": "D:/collector",
        "isolated": "/opt/collector"
      }
    },
    {
      "name": "endpoint",
      "type": "url",
      "pattern": "^https://",
      "default": "https://collector.internal",
      "environments": {
        "test": "https://test.example.com",
        "office": "https://office.example.com"
      }
    },
    {
      "name": "workers",
      "type": "number",
      "default": 2,
      "environments": {"test": 8}
    },
    {
      "name": "tls",
      "type": "bool",
      "default": true,
      "environments": {"test": false}
    },
    {
      "name": "api_token",
      "type": "string",
      "sensitive": true,
      "environments": {
        "test": "test-secret",
        "office": "office-secret",
        "isolated": "isolated-secret"
      }
    }
  ]
}`

func TestResolveAppliesEnvironmentOverridesAndDefaults(t *testing.T) {
	profile, err := variables.ParseProfile([]byte(sampleProfile))
	if err != nil {
		t.Fatalf("ParseProfile() error = %v", err)
	}

	resolution, err := profile.ResolveDetailed("test")
	if err != nil {
		t.Fatalf("ResolveDetailed() error = %v", err)
	}
	if got := resolution.Values["base_path"]; got != "/tmp/collector" {
		t.Errorf("base_path = %v, want /tmp/collector", got)
	}
	if got := resolution.Values["endpoint"]; got != "https://test.example.com" {
		t.Errorf("endpoint = %v, want test endpoint", got)
	}
	if got := resolution.Values["workers"]; got != float64(8) {
		t.Errorf("workers = %v (%T), want 8", got, got)
	}
	if got := resolution.Values["tls"]; got != false {
		t.Errorf("tls = %v, want false", got)
	}
	if got := resolution.Values["api_token"]; got != "test-secret" {
		t.Errorf("api_token = %v, want test-secret", got)
	}
	if got := resolution.Sources["endpoint"]; got != variables.SourceEnvironment {
		t.Errorf("endpoint source = %q, want environment", got)
	}

	isolated, err := profile.ResolveDetailed("isolated")
	if err != nil {
		t.Fatalf("ResolveDetailed(isolated) error = %v", err)
	}
	if got := isolated.Values["endpoint"]; got != "https://collector.internal" {
		t.Errorf("isolated endpoint = %v, want default", got)
	}
	if got := isolated.Sources["endpoint"]; got != variables.SourceDefault {
		t.Errorf("isolated endpoint source = %q, want default", got)
	}
	if got := isolated.Values["workers"]; got != float64(2) {
		t.Errorf("isolated workers = %v, want default 2", got)
	}
	if got := isolated.Values["tls"]; got != true {
		t.Errorf("isolated tls = %v, want default true", got)
	}
}

func TestResolveBlocksMissingEnvironmentValue(t *testing.T) {
	profile, err := variables.ParseProfile([]byte(`{
      "variables": [{
        "name": "endpoint",
        "type": "url",
        "environments": {"office": "https://office.example.com"}
      }]
    }`))
	if err != nil {
		t.Fatalf("ParseProfile() error = %v", err)
	}

	_, err = profile.Resolve("isolated")
	if !errors.Is(err, variables.ErrMissingValue) {
		t.Fatalf("Resolve() error = %v, want ErrMissingValue", err)
	}
	if got := err.Error(); got == "" {
		t.Fatal("Resolve() returned an empty error")
	}

	values, err := profile.Resolve("office")
	if err != nil {
		t.Fatalf("Resolve(office) error = %v", err)
	}
	if values["endpoint"] != "https://office.example.com" {
		t.Fatalf("endpoint = %v, want office value", values["endpoint"])
	}
}

func TestExplicitNullOverrideBlocksDefaultFallback(t *testing.T) {
	profile, err := variables.ParseProfile([]byte(`{
      "variables": [{
        "name": "endpoint",
        "type": "string",
        "default": "https://default.example.com",
        "environments": {"isolated": null}
      }]
    }`))
	if err != nil {
		t.Fatalf("ParseProfile() error = %v", err)
	}
	if _, err := profile.Resolve("isolated"); !errors.Is(err, variables.ErrMissingValue) {
		t.Fatalf("Resolve() error = %v, want ErrMissingValue", err)
	}
}
