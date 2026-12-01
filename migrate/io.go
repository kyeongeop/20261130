package migrate

import (
	"encoding/json"
	"fmt"
	"os"
)

// MigrateFile reads a legacy rule file and returns its migration report.
func MigrateFile(path string) (Report, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Report{}, fmt.Errorf("read legacy rules %q: %w", path, err)
	}
	rules, err := DecodeLegacyRules(data)
	if err != nil {
		return Report{}, err
	}
	return Migrate(rules), nil
}

// EncodeReport serializes a report as indented JSON. Encoding is deterministic
// because Migrate fixes every slice order and struct fields are emitted in
// declaration order.
func EncodeReport(report Report) ([]byte, error) {
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode migration report: %w", err)
	}
	return append(data, '\n'), nil
}

// WriteReport atomically writes the report to path using a same-directory
// temporary file and rename, so a crash never leaves a half-written result.
func WriteReport(path string, report Report) error {
	data, err := EncodeReport(report)
	if err != nil {
		return err
	}

	temporaryPath := path + ".tmp"
	if err := os.WriteFile(temporaryPath, data, 0o600); err != nil {
		return fmt.Errorf("write migration report: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("replace migration report: %w", err)
	}
	return nil
}

// WriteRules atomically writes only the migrated platform rules as a JSON
// array, ready for import into the new platform.
func WriteRules(path string, rules []Rule) error {
	if rules == nil {
		rules = []Rule{}
	}
	data, err := json.MarshalIndent(rules, "", "  ")
	if err != nil {
		return fmt.Errorf("encode platform rules: %w", err)
	}
	data = append(data, '\n')

	temporaryPath := path + ".tmp"
	if err := os.WriteFile(temporaryPath, data, 0o600); err != nil {
		return fmt.Errorf("write platform rules: %w", err)
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		_ = os.Remove(temporaryPath)
		return fmt.Errorf("replace platform rules: %w", err)
	}
	return nil
}
