package rules

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"time"
)

type matchedRule struct {
	rule   *compiledRule
	hit    RuleHit
	source []string
}

// EvaluateAll resolves every event and returns one conflict view per event.
func (e *Engine) EvaluateAll(events []Event) []Resolution {
	results := make([]Resolution, 0, len(events))
	for _, event := range events {
		results = append(results, e.Evaluate(event))
	}
	return results
}

// Evaluate uses the event timestamp when present, otherwise the current time.
func (e *Engine) Evaluate(event Event) Resolution {
	at := time.Now().UTC()
	if event.Timestamp != nil {
		at = event.Timestamp.UTC()
	}
	return e.EvaluateAt(event, at)
}

// EvaluateAt resolves rules and time-boxed exceptions at a fixed instant. It
// is the deterministic entry point used by tests and by the CLI --at flag.
func (e *Engine) EvaluateAt(event Event, at time.Time) Resolution {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	at = at.UTC()

	result := Resolution{
		EventID:      event.ID,
		EvaluatedAt:  at,
		MatchedRules: []RuleHit{},
		Suppressed:   []SuppressedRule{},
	}
	priorityOverrides, disabledSuppressions, active := e.activeExceptions(at)

	matched := make(map[string]*matchedRule)
	for _, cr := range e.rules {
		if !cr.enabled {
			continue
		}
		value, ok := fieldValue(event.Fields, cr.field)
		if !ok || !cr.pattern.MatchString(value) {
			continue
		}
		priority := cr.priority
		source := cr.prioritySource
		if override, ok := priorityOverrides[cr.rule.ID]; ok {
			priority = override
			source = PriorityException
		}
		hit := RuleHit{
			RuleID:       cr.rule.ID,
			PackageID:    cr.rule.PackageID,
			Name:         cr.rule.Name,
			Priority:     priority,
			PriorityFrom: source,
		}
		matched[cr.rule.ID] = &matchedRule{rule: cr, hit: hit}
		result.MatchedRules = append(result.MatchedRules, hit)
	}

	if len(result.MatchedRules) == 0 {
		return result
	}
	sort.Slice(result.MatchedRules, func(i, j int) bool {
		return hitLess(result.MatchedRules[i], result.MatchedRules[j])
	})

	for _, relation := range e.suppressions {
		if !e.suppressionActive(relation, at, disabledSuppressions) {
			continue
		}
		source, sourceMatched := matched[relation.suppression.SourceRuleID]
		if !sourceMatched {
			continue
		}
		target, targetMatched := matched[relation.suppression.TargetRuleID]
		if !targetMatched {
			continue
		}
		target.source = append(target.source, source.rule.rule.ID)
	}
	result.Exceptions = e.appliedExceptions(active, matched, disabledSuppressions)

	candidates := make([]RuleHit, 0, len(result.MatchedRules))
	for _, hit := range result.MatchedRules {
		if len(matched[hit.RuleID].source) == 0 {
			candidates = append(candidates, hit)
		}
	}
	if len(candidates) == 0 {
		result.CycleDetected = true
		candidates = append(candidates, result.MatchedRules[0])
	}

	primary := candidates[0]
	result.PrimaryRule = &primary
	result.HasConflict = len(result.MatchedRules) > 1
	for _, hit := range result.MatchedRules {
		if hit.RuleID == primary.RuleID {
			continue
		}
		suppressed := SuppressedRule{
			RuleHit: hit,
			Reason:  "lower_priority",
		}
		if sources := matched[hit.RuleID].source; len(sources) > 0 {
			suppressed.Reason = "explicit_suppression"
			suppressed.SuppressedBy = uniqueSorted(sources)
		}
		result.Suppressed = append(result.Suppressed, suppressed)
	}
	sort.Slice(result.Suppressed, func(i, j int) bool {
		return hitLess(result.Suppressed[i].RuleHit, result.Suppressed[j].RuleHit)
	})
	return result
}

// EffectiveRules lists every rule with its statically resolved priority.
func (e *Engine) EffectiveRules() []RuleHit {
	out := make([]RuleHit, 0, len(e.rules))
	for _, cr := range e.rules {
		out = append(out, RuleHit{
			RuleID:       cr.rule.ID,
			PackageID:    cr.rule.PackageID,
			Name:         cr.rule.Name,
			Priority:     cr.priority,
			PriorityFrom: cr.prioritySource,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		return hitLess(out[i], out[j])
	})
	return out
}

// SuppressionCount includes both explicit suppressions and the rule-level
// "suppresses" shorthand.
func (e *Engine) SuppressionCount() int {
	return len(e.suppressions)
}

func (e *Engine) activeExceptions(at time.Time) (map[string]int, map[string]bool, []Exception) {
	overrides := make(map[string]int)
	overrideStart := make(map[string]time.Time)
	disabled := make(map[string]bool)
	active := make([]Exception, 0, len(e.exceptions))
	for _, exc := range e.exceptions {
		if !windowActive(exc.StartsAt, exc.ExpiresAt, at) {
			continue
		}
		if exc.Priority != nil {
			currentStart := overrideStart[exc.RuleID]
			current, exists := overrides[exc.RuleID]
			start := at
			if exc.StartsAt != nil {
				start = exc.StartsAt.UTC()
			}
			if !exists || *exc.Priority > current || (*exc.Priority == current && start.After(currentStart)) {
				overrides[exc.RuleID] = *exc.Priority
				overrideStart[exc.RuleID] = start
			}
		}
		if exc.SuppressionID != "" || exc.TargetRuleID != "" {
			for _, relation := range e.suppressions {
				if exceptionMatchesSuppression(exc, relation) {
					disabled[relation.id] = true
				}
			}
		}
		active = append(active, exc)
	}
	return overrides, disabled, active
}

func (e *Engine) appliedExceptions(active []Exception, matched map[string]*matchedRule, disabled map[string]bool) []AppliedException {
	applied := make([]AppliedException, 0, len(active))
	for _, exc := range active {
		actions := make([]string, 0, 2)
		if exc.Priority != nil && matched[exc.RuleID] != nil {
			actions = append(actions, "priority_override")
		}
		if exc.SuppressionID != "" || exc.TargetRuleID != "" {
			for _, relation := range e.suppressions {
				if !disabled[relation.id] || !exceptionMatchesSuppression(exc, relation) {
					continue
				}
				if matched[relation.suppression.SourceRuleID] != nil && matched[relation.suppression.TargetRuleID] != nil {
					actions = append(actions, "disable_suppression")
					break
				}
			}
		}
		if len(actions) == 0 {
			continue
		}
		applied = append(applied, AppliedException{
			ID:     exc.ID,
			RuleID: exc.RuleID,
			Action: strings.Join(actions, "+"),
			Reason: exc.Reason,
		})
	}
	return applied
}

func exceptionMatchesSuppression(exc Exception, relation compiledSuppression) bool {
	if exc.SuppressionID != "" {
		return relation.id == exc.SuppressionID
	}
	if relation.suppression.TargetRuleID != exc.TargetRuleID {
		return false
	}
	return exc.SourceRuleID == "" || relation.suppression.SourceRuleID == exc.SourceRuleID
}

func (e *Engine) suppressionActive(relation compiledSuppression, at time.Time, disabled map[string]bool) bool {
	if disabled[relation.id] {
		return false
	}
	s := relation.suppression
	return windowActive(s.StartsAt, s.ExpiresAt, at)
}

func windowActive(startsAt, expiresAt *time.Time, at time.Time) bool {
	if startsAt != nil && at.Before(*startsAt) {
		return false
	}
	if expiresAt != nil && !at.Before(*expiresAt) {
		return false
	}
	return true
}

func hitLess(a, b RuleHit) bool {
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	return a.RuleID < b.RuleID
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
	out := make([]string, 0, len(values))
	for _, value := range values {
		if seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

func fieldValue(fields map[string]any, path string) (string, bool) {
	if fields == nil {
		return "", false
	}
	if path == "" || path == "*" || path == "$" {
		data, err := json.Marshal(fields)
		if err != nil {
			return "", false
		}
		return string(data), true
	}
	var current any = fields
	for _, part := range strings.Split(path, ".") {
		object, ok := current.(map[string]any)
		if !ok {
			return "", false
		}
		current, ok = object[part]
		if !ok {
			return "", false
		}
	}
	switch value := current.(type) {
	case string:
		return value, true
	case float64, bool, json.Number:
		return fmt.Sprint(value), true
	default:
		data, err := json.Marshal(value)
		if err != nil {
			return "", false
		}
		return string(data), true
	}
}
