package masking

import (
	"encoding/json"

	"logmasking/internal/policy"
)

const RedactionMarker = "***REDACTED***"

type Masker struct {
	rules map[string]policy.FieldRule
}

func New(tenant policy.TenantPolicy) *Masker {
	masker := &Masker{rules: make(map[string]policy.FieldRule, len(tenant.Fields))}
	for _, rule := range tenant.Fields {
		masker.rules[rule.Field] = rule
	}
	return masker
}

func (masker *Masker) MaskLine(line string) (string, bool, error) {
	if !isJSONObject(line) {
		return line, false, nil
	}

	var record map[string]any
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		return "", false, err
	}

	changed := false
	for field, rule := range masker.rules {
		value, ok := record[field]
		if !ok {
			continue
		}
		record[field] = maskValue(value, rule)
		changed = true
	}

	if !changed {
		return line, false, nil
	}
	encoded, err := json.Marshal(record)
	if err != nil {
		return "", false, err
	}
	return string(encoded), true, nil
}

func maskValue(value any, rule policy.FieldRule) any {
	switch rule.Action {
	case policy.ActionMask:
		if text, ok := value.(string); ok {
			return maskPartial(text, rule.KeepTail)
		}
		return RedactionMarker
	case policy.ActionHash:
		text, ok := value.(string)
		if !ok {
			return RedactionMarker
		}
		return hashValue(text)
	default:
		return RedactionMarker
	}
}

func maskPartial(text string, keepTail int) string {
	if keepTail <= 0 || keepTail >= len(text) {
		return RedactionMarker
	}
	return RedactionMarker + text[len(text)-keepTail:]
}

func isJSONObject(line string) bool {
	for _, char := range line {
		switch char {
		case ' ', '\t', '\r', '\n':
			continue
		case '{':
			return true
		default:
			return false
		}
	}
	return false
}
