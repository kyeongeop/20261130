package desensitize

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
)

// UnmarshalJSON accepts both the canonical field_replacements/token_masks/
// context_exceptions names and shorter replacements/masks/exceptions aliases.
func (p *Policy) UnmarshalJSON(data []byte) error {
	var raw struct {
		Version           int                `json:"version"`
		FieldReplacements []FieldReplacement `json:"field_replacements"`
		Replacements      []FieldReplacement `json:"replacements"`
		TokenMasks        []TokenMask        `json:"token_masks"`
		Masks             []TokenMask        `json:"masks"`
		ContextExceptions []ContextException `json:"context_exceptions"`
		Exceptions        []ContextException `json:"exceptions"`
		Steps             []json.RawMessage  `json:"steps"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	p.Version = raw.Version
	p.FieldReplacements = raw.FieldReplacements
	if len(p.FieldReplacements) == 0 {
		p.FieldReplacements = raw.Replacements
	}
	p.TokenMasks = raw.TokenMasks
	if len(p.TokenMasks) == 0 {
		p.TokenMasks = raw.Masks
	}
	p.ContextExceptions = raw.ContextExceptions
	if len(p.ContextExceptions) == 0 {
		p.ContextExceptions = raw.Exceptions
	}
	for _, step := range raw.Steps {
		if err := p.addStep(step); err != nil {
			return err
		}
	}
	return nil
}

func (p *Policy) addStep(raw json.RawMessage) error {
	var header struct {
		Type string `json:"type"`
		Kind string `json:"kind"`
	}
	if err := json.Unmarshal(raw, &header); err != nil {
		return err
	}
	name := header.Type
	if name == "" {
		name = header.Kind
	}
	name = strings.ToLower(strings.TrimSpace(name))
	switch name {
	case "field_replace", "field_replacement", "replace_field", "replace":
		var rule FieldReplacement
		if err := decodeInto(raw, &rule); err != nil {
			return err
		}
		p.FieldReplacements = append(p.FieldReplacements, rule)
	case "token_mask", "mask_token", "token", "mask":
		var rule TokenMask
		if err := decodeInto(raw, &rule); err != nil {
			return err
		}
		p.TokenMasks = append(p.TokenMasks, rule)
	case "context_exception", "exception", "context":
		var rule ContextException
		if err := decodeInto(raw, &rule); err != nil {
			return err
		}
		p.ContextExceptions = append(p.ContextExceptions, rule)
	default:
		return fmt.Errorf("unknown desensitization step type %q", name)
	}
	return nil
}

// UnmarshalJSON treats a sample without a "data" member as a bare event
// payload, so simple sample files can be shared directly.
func (s *Sample) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID            string          `json:"id"`
		Name          string          `json:"name"`
		RuleID        string          `json:"rule_id"`
		Rule          string          `json:"rule"`
		ExpectedMatch *bool           `json:"expected_match"`
		Expected      *bool           `json:"expected"`
		Data          json.RawMessage `json:"data"`
		Input         json.RawMessage `json:"input"`
		Payload       json.RawMessage `json:"payload"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	s.ID = raw.ID
	if s.ID == "" {
		s.ID = raw.Name
	}
	s.RuleID = raw.RuleID
	if s.RuleID == "" {
		s.RuleID = raw.Rule
	}
	s.Expected = raw.ExpectedMatch
	if s.Expected == nil {
		s.Expected = raw.Expected
	}
	dataRaw := raw.Data
	if len(dataRaw) == 0 && len(raw.Input) > 0 {
		dataRaw = raw.Input
	}
	if len(dataRaw) == 0 && len(raw.Payload) > 0 {
		dataRaw = raw.Payload
	}
	if len(dataRaw) == 0 || string(dataRaw) == "null" {
		payload, err := bareSampleData(data)
		if err != nil {
			return err
		}
		s.Data = payload
		return nil
	}
	payload, err := decodeJSON(dataRaw)
	if err != nil {
		return fmt.Errorf("sample %s data: %w", s.ID, err)
	}
	s.Data = payload
	return nil
}

func bareSampleData(data []byte) (any, error) {
	var object map[string]json.RawMessage
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&object); err != nil {
		return nil, err
	}
	for _, key := range []string{"id", "name", "rule", "rule_id", "expected", "expected_match"} {
		delete(object, key)
	}
	out := make(map[string]any, len(object))
	for key, raw := range object {
		value, err := decodeJSON(raw)
		if err != nil {
			return nil, err
		}
		out[key] = value
	}
	return out, nil
}

// UnmarshalJSON accepts "operator" as an alias for "op".
func (m *Matcher) UnmarshalJSON(data []byte) error {
	var raw struct {
		Path     string `json:"path"`
		Field    string `json:"field"`
		Op       string `json:"op"`
		Operator string `json:"operator"`
		Value    any    `json:"value"`
		Pattern  string `json:"pattern"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	m.Path = raw.Path
	m.Field = raw.Field
	m.Op = raw.Op
	if m.Op == "" {
		m.Op = raw.Operator
	}
	m.Value = raw.Value
	if m.Value == nil && raw.Pattern != "" {
		m.Value = raw.Pattern
	}
	m.Pattern = raw.Pattern
	return nil
}

// UnmarshalJSON accepts "conditions" as an alias for "matchers".
func (r *Rule) UnmarshalJSON(data []byte) error {
	var raw struct {
		ID          string    `json:"id"`
		Description string    `json:"description"`
		Mode        string    `json:"mode"`
		Matchers    []Matcher `json:"matchers"`
		Conditions  []Matcher `json:"conditions"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	r.ID = raw.ID
	r.Description = raw.Description
	r.Mode = raw.Mode
	r.Matchers = raw.Matchers
	if len(r.Matchers) == 0 {
		r.Matchers = raw.Conditions
	}
	return nil
}

// UnmarshalJSON accepts "equals" and "operator" aliases in conditions.
func (c *Condition) UnmarshalJSON(data []byte) error {
	var raw struct {
		Path     string `json:"path"`
		Field    string `json:"field"`
		Op       string `json:"op"`
		Operator string `json:"operator"`
		Value    any    `json:"value"`
		Equals   any    `json:"equals"`
		Regex    string `json:"regex"`
		Contains string `json:"contains"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	if err := dec.Decode(&raw); err != nil {
		return err
	}
	c.Path = raw.Path
	c.Field = raw.Field
	c.Op = raw.Op
	if c.Op == "" {
		c.Op = raw.Operator
	}
	c.Value = raw.Value
	if c.Value == nil && raw.Equals != nil {
		c.Value = raw.Equals
	}
	c.Regex = raw.Regex
	c.Contains = raw.Contains
	return nil
}
