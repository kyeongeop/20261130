package variables_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"detectionrules/variables"
)

func TestProfileRejectsTypeAndPatternViolations(t *testing.T) {
	tests := []struct {
		name      string
		profile   string
		wantError error
	}{
		{
			name:      "number declared as string",
			profile:   `{"variables":[{"name":"workers","type":"number","default":"eight"}]}`,
			wantError: variables.ErrInvalidValue,
		},
		{
			name:      "boolean declared as number",
			profile:   `{"variables":[{"name":"tls","type":"bool","default":1}]}`,
			wantError: variables.ErrInvalidValue,
		},
		{
			name:      "url without scheme",
			profile:   `{"variables":[{"name":"endpoint","type":"url","default":"collector.internal"}]}`,
			wantError: variables.ErrInvalidValue,
		},
		{
			name:      "environment value fails regexp",
			profile:   `{"variables":[{"name":"endpoint","type":"url","pattern":"^https://","environments":{"test":"http://test"}}]}`,
			wantError: variables.ErrInvalidValue,
		},
		{
			name:      "invalid regexp",
			profile:   `{"variables":[{"name":"endpoint","type":"string","pattern":"["}]}`,
			wantError: variables.ErrInvalidProfile,
		},
		{
			name:      "pattern on number",
			profile:   `{"variables":[{"name":"workers","type":"number","pattern":"^[0-9]+$"}]}`,
			wantError: variables.ErrInvalidProfile,
		},
		{
			name:      "duplicate name",
			profile:   `{"variables":[{"name":"workers","type":"number","default":1},{"name":"workers","type":"number","default":2}]}`,
			wantError: variables.ErrInvalidProfile,
		},
		{
			name:      "invalid identifier",
			profile:   `{"variables":[{"name":"worker-count","type":"number","default":1}]}`,
			wantError: variables.ErrInvalidProfile,
		},
		{
			name:      "empty environment key",
			profile:   `{"variables":[{"name":"workers","type":"number","environments":{"":1}}]}`,
			wantError: variables.ErrInvalidProfile,
		},
		{
			name:      "empty path",
			profile:   `{"variables":[{"name":"base_path","type":"path","default":"   "}]}`,
			wantError: variables.ErrInvalidValue,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := variables.ParseProfile([]byte(test.profile))
			if !errors.Is(err, test.wantError) {
				t.Fatalf("ParseProfile() error = %v, want %v", err, test.wantError)
			}
		})
	}
}

func TestParseProfileRejectsInvalidJSON(t *testing.T) {
	_, err := variables.ParseProfile([]byte(`{"variables":`))
	if !errors.Is(err, variables.ErrInvalidProfile) {
		t.Fatalf("ParseProfile() error = %v, want ErrInvalidProfile", err)
	}
}

func TestLoadProfileReadsAndValidatesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "profile.json")
	if err := os.WriteFile(path, []byte(sampleProfile), 0o600); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	profile, err := variables.LoadProfile(path)
	if err != nil {
		t.Fatalf("LoadProfile() error = %v", err)
	}
	if profile.Name != "collector" {
		t.Fatalf("profile.Name = %q, want collector", profile.Name)
	}

	_, err = variables.LoadProfile(filepath.Join(dir, "missing.json"))
	if !errors.Is(err, variables.ErrInvalidProfile) {
		t.Fatalf("LoadProfile(missing) error = %v, want ErrInvalidProfile", err)
	}
}
