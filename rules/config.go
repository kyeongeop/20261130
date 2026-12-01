package rules

import (
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

type compiledRule struct {
	rule           Rule
	pattern        *regexp.Regexp
	field          string
	enabled        bool
	priority       int
	prioritySource PrioritySource
}

type compiledSuppression struct {
	suppression Suppression
	id          string
}

// Engine holds a validated configuration with all regular expressions
// compiled once.
type Engine struct {
	config       Config
	packages     map[string]Package
	rules        []*compiledRule
	ruleByID     map[string]*compiledRule
	suppressions []compiledSuppression
	exceptions   []Exception
}

func LoadConfig(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read config %q: %w", path, err)
	}
	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("decode config %q: %w", path, err)
	}
	return &cfg, nil
}

func LoadEvents(path string) ([]Event, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("read events %q: %w", path, err)
	}
	return DecodeEvents(data)
}

// DecodeEvents accepts {"events": [...]}, a bare array, or one event object.
func DecodeEvents(data []byte) ([]Event, error) {
	var file struct {
		Events []json.RawMessage `json:"events"`
	}
	if err := json.Unmarshal(data, &file); err == nil && file.Events != nil {
		return decodeEventList(file.Events)
	}
	var rawEvents []json.RawMessage
	if err := json.Unmarshal(data, &rawEvents); err == nil {
		return decodeEventList(rawEvents)
	}
	event, err := DecodeEvent(data)
	if err == nil {
		return []Event{event}, nil
	}
	return nil, fmt.Errorf("decode events: expected an event object, an array, or an events file")
}

func decodeEventList(rawEvents []json.RawMessage) ([]Event, error) {
	events := make([]Event, 0, len(rawEvents))
	for index, raw := range rawEvents {
		event, err := DecodeEvent(raw)
		if err != nil {
			return nil, fmt.Errorf("decode event %d: %w", index, err)
		}
		events = append(events, event)
	}
	return events, nil
}

func DecodeEvent(data []byte) (Event, error) {
	var event Event
	if err := json.Unmarshal(data, &event); err != nil {
		return Event{}, fmt.Errorf("decode event: %w", err)
	}
	if event.Fields == nil {
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err == nil {
			delete(fields, "id")
			delete(fields, "timestamp")
			delete(fields, "fields")
			event.Fields = fields
		}
	}
	return event, nil
}

// NewEngine validates cfg and compiles every rule and suppression relation.
func NewEngine(cfg Config) (*Engine, error) {
	engine := &Engine{
		config:   cfg,
		packages: make(map[string]Package, len(cfg.Packages)),
		ruleByID: make(map[string]*compiledRule, len(cfg.Rules)),
	}
	for _, pkg := range cfg.Packages {
		if strings.TrimSpace(pkg.ID) == "" {
			return nil, fmt.Errorf("package id is required")
		}
		if _, exists := engine.packages[pkg.ID]; exists {
			return nil, fmt.Errorf("duplicate package id %q", pkg.ID)
		}
		engine.packages[pkg.ID] = pkg
	}

	for _, rule := range cfg.Rules {
		if strings.TrimSpace(rule.ID) == "" {
			return nil, fmt.Errorf("rule id is required")
		}
		if _, exists := engine.ruleByID[rule.ID]; exists {
			return nil, fmt.Errorf("duplicate rule id %q", rule.ID)
		}
		pkg, exists := engine.packages[rule.PackageID]
		if !exists {
			return nil, fmt.Errorf("rule %q references unknown package %q", rule.ID, rule.PackageID)
		}
		if strings.TrimSpace(rule.Pattern) == "" {
			return nil, fmt.Errorf("rule %q pattern is required", rule.ID)
		}
		re, err := regexp.Compile(rule.Pattern)
		if err != nil {
			return nil, fmt.Errorf("rule %q has invalid pattern: %w", rule.ID, err)
		}
		field := rule.Field
		if field == "" {
			field = "message"
		}
		compiled := &compiledRule{
			rule:           rule,
			pattern:        re,
			field:          field,
			enabled:        rule.Enabled == nil || *rule.Enabled,
			priority:       pkg.DefaultPriority,
			prioritySource: PriorityPackageDefault,
		}
		if rule.Priority != nil {
			compiled.priority = *rule.Priority
			compiled.prioritySource = PriorityRuleOverride
		}
		engine.rules = append(engine.rules, compiled)
		engine.ruleByID[rule.ID] = compiled
	}

	if err := engine.compileSuppressions(); err != nil {
		return nil, err
	}
	if err := engine.validateExceptions(); err != nil {
		return nil, err
	}
	return engine, nil
}

func (e *Engine) compileSuppressions() error {
	seenIDs := make(map[string]bool)
	seenPairs := make(map[string]bool)
	add := func(s Suppression, autoID string) error {
		if s.SourceRuleID == "" || s.TargetRuleID == "" {
			return fmt.Errorf("suppression %q requires source_rule_id and target_rule_id", s.ID)
		}
		if s.SourceRuleID == s.TargetRuleID {
			return fmt.Errorf("suppression %q cannot target itself", s.ID)
		}
		if _, ok := e.ruleByID[s.SourceRuleID]; !ok {
			return fmt.Errorf("suppression %q references unknown source rule %q", s.ID, s.SourceRuleID)
		}
		if _, ok := e.ruleByID[s.TargetRuleID]; !ok {
			return fmt.Errorf("suppression %q references unknown target rule %q", s.ID, s.TargetRuleID)
		}
		if err := validateWindow(s.StartsAt, s.ExpiresAt); err != nil {
			return fmt.Errorf("suppression %q: %w", s.ID, err)
		}
		id := s.ID
		if id == "" {
			id = autoID
		}
		if id == "" {
			id = fmt.Sprintf("%s>%s", s.SourceRuleID, s.TargetRuleID)
		}
		if seenIDs[id] {
			return fmt.Errorf("duplicate suppression id %q", id)
		}
		pair := s.SourceRuleID + "\x00" + s.TargetRuleID
		if seenPairs[pair] {
			return fmt.Errorf("duplicate suppression relation %q -> %q", s.SourceRuleID, s.TargetRuleID)
		}
		seenIDs[id] = true
		seenPairs[pair] = true
		e.suppressions = append(e.suppressions, compiledSuppression{suppression: s, id: id})
		return nil
	}

	for _, s := range e.config.Suppressions {
		if err := add(s, ""); err != nil {
			return err
		}
	}
	for _, cr := range e.rules {
		for _, target := range cr.rule.Suppresses {
			s := Suppression{
				ID:           fmt.Sprintf("rule:%s>%s", cr.rule.ID, target),
				SourceRuleID: cr.rule.ID,
				TargetRuleID: target,
				Reason:       "declared by rule " + cr.rule.ID,
			}
			if err := add(s, s.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *Engine) validateExceptions() error {
	seenIDs := make(map[string]bool)
	suppressionIDs := make(map[string]bool, len(e.suppressions))
	for _, s := range e.suppressions {
		suppressionIDs[s.id] = true
	}
	for _, exc := range e.config.Exceptions {
		if strings.TrimSpace(exc.ID) == "" {
			return fmt.Errorf("exception id is required")
		}
		if seenIDs[exc.ID] {
			return fmt.Errorf("duplicate exception id %q", exc.ID)
		}
		seenIDs[exc.ID] = true
		if err := validateWindow(exc.StartsAt, exc.ExpiresAt); err != nil {
			return fmt.Errorf("exception %q: %w", exc.ID, err)
		}
		if exc.RuleID != "" {
			if _, ok := e.ruleByID[exc.RuleID]; !ok {
				return fmt.Errorf("exception %q references unknown rule %q", exc.ID, exc.RuleID)
			}
		}
		if exc.SuppressionID != "" && !suppressionIDs[exc.SuppressionID] {
			return fmt.Errorf("exception %q references unknown suppression %q", exc.ID, exc.SuppressionID)
		}
		if exc.SourceRuleID != "" {
			if _, ok := e.ruleByID[exc.SourceRuleID]; !ok {
				return fmt.Errorf("exception %q references unknown source rule %q", exc.ID, exc.SourceRuleID)
			}
		}
		if exc.TargetRuleID != "" {
			if _, ok := e.ruleByID[exc.TargetRuleID]; !ok {
				return fmt.Errorf("exception %q references unknown target rule %q", exc.ID, exc.TargetRuleID)
			}
		}
		hasSuppressionScope := exc.SuppressionID != "" || exc.TargetRuleID != ""
		if exc.Priority == nil && !hasSuppressionScope {
			return fmt.Errorf("exception %q must set priority, suppression_id, or target_rule_id", exc.ID)
		}
		if exc.Priority != nil && exc.RuleID == "" {
			return fmt.Errorf("exception %q sets priority but has no rule_id", exc.ID)
		}
		e.exceptions = append(e.exceptions, exc)
	}
	return nil
}

func validateWindow(startsAt, expiresAt *time.Time) error {
	if startsAt != nil && expiresAt != nil && !startsAt.Before(*expiresAt) {
		return fmt.Errorf("starts_at must be before expires_at")
	}
	return nil
}
