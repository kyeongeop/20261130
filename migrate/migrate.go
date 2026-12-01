package migrate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

const defaultVersion = "legacy-migration-1"

// Manual reason codes emitted by the migrator.
const (
	CodeMissingID        = "M001"
	CodeDuplicateID      = "M002"
	CodeDisabledRule     = "M003"
	CodeEmptyFilter      = "M004"
	CodeMixedLogic       = "M005"
	CodeUnknownOperator  = "M006"
	CodeUnsupportedLogic = "M007"
	CodeInvalidRegexp    = "M008"
	CodeEmptyField       = "M009"
	CodeBadPriority      = "M010"
	CodeUnknownSeverity  = "M011"
	CodeExistsWithValue  = "M012"
)

// DecodeLegacyRules parses the legacy on-disk payload. It accepts either a
// bare JSON array of rules or an object with a top-level "rules" array.
func DecodeLegacyRules(data []byte) ([]LegacyRule, error) {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("legacy rule payload is empty")
	}

	if trimmed[0] == '[' {
		var rules []LegacyRule
		if err := json.Unmarshal(trimmed, &rules); err != nil {
			return nil, fmt.Errorf("decode legacy rules: %w", err)
		}
		return rules, nil
	}

	var envelope struct {
		Rules []LegacyRule `json:"rules"`
	}
	if err := json.Unmarshal(trimmed, &envelope); err != nil {
		return nil, fmt.Errorf("decode legacy rule envelope: %w", err)
	}
	return envelope.Rules, nil
}

// Migrate converts a legacy rule set into platform rules plus a manual work
// list. The result is deterministic: the same input always produces the same
// migrated order, condition order and JSON output.
func Migrate(rules []LegacyRule) Report {
	report := Report{
		Migrated: []Rule{},
		Manual:   []ManualItem{},
	}
	report.Summary.Total = len(rules)

	seenIDs := make(map[string]bool, len(rules))

	for index := range rules {
		legacy := rules[index]
		rule, item := migrateRule(legacy, seenIDs)
		if item != nil {
			report.Manual = append(report.Manual, *item)
			continue
		}
		seenIDs[rule.ID] = true
		report.Migrated = append(report.Migrated, rule)
	}

	sort.SliceStable(report.Manual, func(i, j int) bool {
		if report.Manual[i].RuleID != report.Manual[j].RuleID {
			return report.Manual[i].RuleID < report.Manual[j].RuleID
		}
		return report.Manual[i].Code < report.Manual[j].Code
	})

	report.Summary.Migrated = len(report.Migrated)
	report.Summary.Manual = len(report.Manual)
	return report
}

func migrateRule(legacy LegacyRule, seenIDs map[string]bool) (Rule, *ManualItem) {
	ruleID := strings.TrimSpace(legacy.ID)
	if ruleID == "" {
		return Rule{}, manualItem(legacy, CodeMissingID, "legacy rule is missing an id", "")
	}
	if seenIDs[ruleID] {
		return Rule{}, manualItem(legacy, CodeDuplicateID, "duplicate legacy rule id: "+ruleID, "")
	}
	if legacy.Enabled != nil && !*legacy.Enabled {
		return Rule{}, manualItem(legacy, CodeDisabledRule, "rule is disabled in the legacy system", "")
	}

	priority, item := resolvePriority(legacy)
	if item != nil {
		item.RuleID = ruleID
		return Rule{}, item
	}

	match, conditions, item := buildConditions(legacy)
	if item != nil {
		item.RuleID = ruleID
		return Rule{}, item
	}

	version := strings.TrimSpace(legacy.Version)
	if version == "" {
		version = defaultVersion
	}

	return Rule{
		ID:         ruleID,
		Version:    version,
		Name:       strings.TrimSpace(legacy.Name),
		Priority:   priority,
		Match:      match,
		Conditions: conditions,
	}, nil
}

func resolvePriority(legacy LegacyRule) (int, *ManualItem) {
	if legacy.Priority != nil {
		if *legacy.Priority < 0 || *legacy.Priority > 100 {
			return 0, manualItem(legacy, CodeBadPriority,
				fmt.Sprintf("priority %d is outside the platform range 0-100", *legacy.Priority), "")
		}
		return *legacy.Priority, nil
	}

	if strings.TrimSpace(legacy.Severity) == "" {
		return 0, manualItem(legacy, CodeBadPriority,
			"rule declares neither priority nor severity", "")
	}

	priority, ok := severityToPriority(legacy.Severity)
	if !ok {
		return 0, manualItem(legacy, CodeUnknownSeverity,
			"unknown legacy severity: "+strings.TrimSpace(legacy.Severity), "")
	}
	return priority, nil
}
