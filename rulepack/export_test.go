package rulepack_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"detectionrules/rulepack"
	"detectionrules/rules"
	"detectionrules/variables"
)

const exportProfile = `{
  "name": "collector",
  "variables": [
    {
      "name": "endpoint",
      "type": "url",
      "default": "https://isolated.example.com",
      "environments": {"test": "https://test.example.com"}
    },
    {
      "name": "api_token",
      "type": "string",
      "sensitive": true,
      "default": "default-secret",
      "environments": {
        "test": "test-secret",
        "office": "office-secret"
      }
    }
  ]
}`

func testRule() rules.Rule {
	return rules.Rule{
		ID:        "probe",
		Name:      "collector probe",
		Condition: `request.url == "${endpoint}" && request.token == "${api_token}"`,
	}
}

func testProfile(t *testing.T) variables.Profile {
	t.Helper()
	profile, err := variables.ParseProfile([]byte(exportProfile))
	if err != nil {
		t.Fatalf("ParseProfile() error = %v", err)
	}
	return profile
}

func findVariable(t *testing.T, profile *rulepack.VariableProfile, name string) rulepack.ExportedVariable {
	t.Helper()
	for _, variable := range profile.Variables {
		if variable.Name == name {
			return variable
		}
	}
	t.Fatalf("variable %q not found", name)
	return rulepack.ExportedVariable{}
}

func TestBuildExcludesVariablesByDefault(t *testing.T) {
	pkg, err := rulepack.Build(testRule(), testProfile(t), rulepack.Options{})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if pkg.Variables != nil {
		t.Fatalf("Variables = %+v, want nil", pkg.Variables)
	}

	data, err := pkg.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	text := string(data)
	for _, unwanted := range []string{`"variables"`, "test-secret", "default-secret"} {
		if strings.Contains(text, unwanted) {
			t.Errorf("default export contains %q: %s", unwanted, text)
		}
	}
}

func TestBuildIncludesVariablesAndRedactsSensitiveValues(t *testing.T) {
	pkg, err := rulepack.Build(testRule(), testProfile(t), rulepack.Options{IncludeVariables: true})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if pkg.Variables == nil {
		t.Fatal("Variables = nil, want profile")
	}

	token := findVariable(t, pkg.Variables, "api_token")
	if !token.Sensitive {
		t.Error("api_token.Sensitive = false, want true")
	}
	if token.Default == nil || !token.Default.Redacted || len(token.Default.Value) != 0 {
		t.Errorf("api_token default = %+v, want redacted value", token.Default)
	}
	testToken := token.Environments["test"]
	if !testToken.Redacted || len(testToken.Value) != 0 {
		t.Errorf("api_token test value = %+v, want redacted", testToken)
	}

	endpoint := findVariable(t, pkg.Variables, "endpoint")
	if endpoint.Environments["test"].Value == nil {
		t.Error("non-sensitive endpoint value was not exported")
	}
	if string(endpoint.Environments["test"].Value) != `"https://test.example.com"` {
		t.Errorf("endpoint test = %s", endpoint.Environments["test"].Value)
	}

	data, err := pkg.Marshal()
	if err != nil {
		t.Fatalf("Marshal() error = %v", err)
	}
	text := string(data)
	for _, secret := range []string{"test-secret", "office-secret", "default-secret"} {
		if strings.Contains(text, secret) {
			t.Errorf("redacted export contains %q", secret)
		}
	}
	if !strings.Contains(text, `"redacted": true`) {
		t.Error("redacted export does not contain redaction markers")
	}
}

func TestBuildCanExplicitlyIncludeSensitiveValues(t *testing.T) {
	pkg, err := rulepack.Build(testRule(), testProfile(t), rulepack.Options{
		IncludeVariables:       true,
		IncludeSensitiveValues: true,
	})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	token := findVariable(t, pkg.Variables, "api_token")
	if string(token.Default.Value) != `"default-secret"` {
		t.Errorf("default = %s, want default-secret", token.Default.Value)
	}
	if string(token.Environments["test"].Value) != `"test-secret"` {
		t.Errorf("test = %s, want test-secret", token.Environments["test"].Value)
	}
}

func TestSensitiveValuesStayExcludedUnlessVariablesAreIncluded(t *testing.T) {
	pkg, err := rulepack.Build(testRule(), testProfile(t), rulepack.Options{IncludeSensitiveValues: true})
	if err != nil {
		t.Fatalf("Build() error = %v", err)
	}
	if pkg.Variables != nil {
		t.Fatalf("Variables = %+v, want nil without IncludeVariables", pkg.Variables)
	}
}

func TestBuildValidatesProfileWhenVariablesAreIncluded(t *testing.T) {
	badProfile := variables.Profile{
		Variables: []variables.Variable{{
			Name:    "endpoint",
			Type:    variables.TypeString,
			Default: json.RawMessage(`1`),
		}},
	}

	pkg, err := rulepack.Build(testRule(), badProfile, rulepack.Options{})
	if err != nil {
		t.Fatalf("Build() without variables error = %v", err)
	}
	if pkg.Variables != nil {
		t.Fatal("Build() exported variables unexpectedly")
	}

	if _, err := rulepack.Build(testRule(), badProfile, rulepack.Options{IncludeVariables: true}); err == nil {
		t.Fatal("Build() accepted an invalid profile")
	}
}

func TestExportFileWritesOwnerOnlyJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rulepack.json")
	if err := rulepack.ExportFile(path, testRule(), testProfile(t), rulepack.Options{IncludeVariables: true}); err != nil {
		t.Fatalf("ExportFile() error = %v", err)
	}

	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("Stat() error = %v", err)
	}
	if got := info.Mode().Perm(); got != 0o600 {
		t.Errorf("file mode = %o, want 600", got)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile() error = %v", err)
	}
	var decoded rulepack.Package
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("Unmarshal() error = %v", err)
	}
	if decoded.FormatVersion != rulepack.FormatVersion {
		t.Errorf("FormatVersion = %q", decoded.FormatVersion)
	}
	if decoded.Variables == nil {
		t.Error("Variables = nil, want exported profile")
	}
}
