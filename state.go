package detectionrules

import (
	"fmt"
	"regexp"
	"strings"
)

const stateSchemaVersion = 1

type State struct {
	SchemaVersion  int    `json:"schema_version"`
	NextSequence   int    `json:"next_sequence"`
	NextRuleNumber int    `json:"next_rule_number"`
	Rules          []Rule `json:"rules"`
}

func newState() State {
	return State{
		SchemaVersion:  stateSchemaVersion,
		NextSequence:   1,
		NextRuleNumber: 1,
		Rules:          []Rule{},
	}
}

func copyRule(rule Rule) Rule {
	copied := rule
	copied.Versions = make([]RuleVersion, len(rule.Versions))
	for i, version := range rule.Versions {
		copied.Versions[i] = version
		copied.Versions[i].Transitions = append(
			[]Transition(nil), version.Transitions...,
		)
	}
	return copied
}

func copyRules(rules []Rule) []Rule {
	copied := make([]Rule, len(rules))
	for i, rule := range rules {
		copied[i] = copyRule(rule)
	}
	return copied
}

func validateState(state State) error {
	if state.SchemaVersion != stateSchemaVersion {
		return validationf("unsupported schema version %d", state.SchemaVersion)
	}
	if state.NextSequence < 1 {
		return validationf("next_sequence must be positive")
	}
	if state.NextRuleNumber < 1 {
		return validationf("next_rule_number must be positive")
	}

	ruleIDs := make(map[string]struct{}, len(state.Rules))
	sequences := make(map[int]struct{})
	for _, rule := range state.Rules {
		if err := validateStoredRule(rule, sequences); err != nil {
			return err
		}
		if _, exists := ruleIDs[rule.ID]; exists {
			return validationf("duplicate rule id %q", rule.ID)
		}
		ruleIDs[rule.ID] = struct{}{}
	}
	for sequence := 1; sequence < state.NextSequence; sequence++ {
		if _, exists := sequences[sequence]; !exists {
			return validationf("missing transition sequence %d", sequence)
		}
	}
	if len(sequences) != state.NextSequence-1 {
		return validationf("transition sequence count does not match next_sequence")
	}
	return nil
}

func validateStoredRule(rule Rule, sequences map[int]struct{}) error {
	if strings.TrimSpace(rule.ID) == "" {
		return validationf("stored rule id is empty")
	}
	if len(rule.Versions) == 0 {
		return validationf("rule %q has no versions", rule.ID)
	}
	if rule.CurrentVersion != rule.Versions[len(rule.Versions)-1].Number {
		return validationf("rule %q current_version is not its latest version", rule.ID)
	}
	for index, version := range rule.Versions {
		expectedNumber := index + 1
		if version.Number != expectedNumber {
			return validationf(
				"rule %q has non-contiguous version %d", rule.ID, version.Number,
			)
		}
		if err := validateStoredVersion(rule.ID, version, sequences); err != nil {
			return err
		}
	}
	return nil
}

func validateStoredVersion(
	ruleID string,
	version RuleVersion,
	sequences map[int]struct{},
) error {
	if strings.TrimSpace(version.Name) == "" || version.Pattern == "" {
		return validationf("rule %q version %d is incomplete", ruleID, version.Number)
	}
	if _, err := regexp.Compile(version.Pattern); err != nil {
		return validationf(
			"rule %q version %d has invalid pattern: %v",
			ruleID, version.Number, err,
		)
	}
	if !version.Status.valid() {
		return validationf(
			"rule %q version %d has invalid status %q",
			ruleID, version.Number, version.Status,
		)
	}
	if strings.TrimSpace(version.CreatedBy) == "" {
		return validationf(
			"rule %q version %d has no creator", ruleID, version.Number,
		)
	}
	if len(version.Transitions) == 0 {
		return validationf(
			"rule %q version %d has no transition history", ruleID, version.Number,
		)
	}
	for index, transition := range version.Transitions {
		if transition.Sequence < 1 {
			return validationf("transition sequence must be positive")
		}
		if _, exists := sequences[transition.Sequence]; exists {
			return validationf("duplicate transition sequence %d", transition.Sequence)
		}
		sequences[transition.Sequence] = struct{}{}
		if err := validateStoredTransition(version, index, transition); err != nil {
			return fmt.Errorf("rule %q version %d: %w", ruleID, version.Number, err)
		}
	}
	if last := version.Transitions[len(version.Transitions)-1]; last.To != version.Status {
		return validationf(
			"rule %q version %d status %q does not match history %q",
			ruleID, version.Number, version.Status, last.To,
		)
	}
	return nil
}

func validateStoredTransition(
	version RuleVersion,
	index int,
	transition Transition,
) error {
	if strings.TrimSpace(transition.ActorID) == "" || !transition.Role.valid() {
		return validationf("transition %d has invalid actor", transition.Sequence)
	}
	if index == 0 {
		if transition.Action != ActionCreateDraft &&
			transition.Action != ActionCreateVersion {
			return validationf("version does not start with a create action")
		}
		if transition.To != StatusDraft {
			return validationf("new version does not start in draft")
		}
		return nil
	}
	if previous := version.Transitions[index-1]; previous.To != transition.From {
		return validationf(
			"transition %d starts at %q after %q",
			transition.Sequence, transition.From, previous.To,
		)
	}
	if !validStatusChange(transition.Action, transition.From, transition.To) {
		return validationf(
			"invalid transition %q from %q to %q",
			transition.Action, transition.From, transition.To,
		)
	}
	return nil
}

func validStatusChange(action Action, from, to Status) bool {
	switch action {
	case ActionEditDraft:
		return from == StatusDraft && to == StatusDraft
	case ActionSubmitTest:
		return from == StatusDraft && to == StatusPendingTest
	case ActionPassTest:
		return from == StatusPendingTest && to == StatusPendingApproval
	case ActionApprove:
		return from == StatusPendingApproval && to == StatusGray
	case ActionPublish:
		return from == StatusGray && to == StatusFormal
	case ActionWithdraw:
		return (from == StatusGray || from == StatusFormal) &&
			to == StatusWithdrawn
	default:
		return false
	}
}
