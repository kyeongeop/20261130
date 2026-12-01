package rulepack

import (
	"encoding/json"
	"os"

	"detectionrules/rules"
	"detectionrules/variables"
)

const FormatVersion = "1"

// Options controls which variable data is included in an exported package.
// The zero value exports the rule only and never exposes variable values.
type Options struct {
	IncludeVariables       bool
	IncludeSensitiveValues bool
}

// Package is the portable JSON representation of a rule and optional profile.
type Package struct {
	FormatVersion string           `json:"formatVersion"`
	Rule          rules.Rule       `json:"rule"`
	Variables     *VariableProfile `json:"variables,omitempty"`
}

// VariableProfile is the variable section of an exported package.
type VariableProfile struct {
	Name      string             `json:"name,omitempty"`
	Variables []ExportedVariable `json:"variables"`
}

// ExportedVariable keeps the profile definition while allowing values to be
// redacted independently from their metadata.
type ExportedVariable struct {
	Name         string                   `json:"name"`
	Type         variables.ValueType      `json:"type"`
	Description  string                   `json:"description,omitempty"`
	Pattern      string                   `json:"pattern,omitempty"`
	Sensitive    bool                     `json:"sensitive,omitempty"`
	Default      *ExportedValue           `json:"default,omitempty"`
	Environments map[string]ExportedValue `json:"environments,omitempty"`
}

// ExportedValue either carries a JSON value or records that it was redacted.
type ExportedValue struct {
	Value    json.RawMessage `json:"value,omitempty"`
	Redacted bool            `json:"redacted,omitempty"`
}

// Build creates an export package. Variables are excluded by default. When
// they are included, sensitive values are redacted unless explicitly allowed.
func Build(rule rules.Rule, profile variables.Profile, options Options) (Package, error) {
	pkg := Package{
		FormatVersion: FormatVersion,
		Rule:          rule,
	}
	if !options.IncludeVariables {
		return pkg, nil
	}
	if err := profile.Validate(); err != nil {
		return Package{}, err
	}

	exported := &VariableProfile{Name: profile.Name}
	exported.Variables = make([]ExportedVariable, 0, len(profile.Variables))
	for i := range profile.Variables {
		variable := &profile.Variables[i]
		item := ExportedVariable{
			Name:        variable.Name,
			Type:        variable.Type,
			Description: variable.Description,
			Pattern:     variable.Pattern,
			Sensitive:   variable.Sensitive,
		}
		if len(variable.Default) > 0 {
			if exportedValue, ok := exportValue(variable.Default, variable.Sensitive, options); ok {
				item.Default = &exportedValue
			}
		}
		if len(variable.Environments) > 0 {
			item.Environments = make(map[string]ExportedValue, len(variable.Environments))
			for environment, raw := range variable.Environments {
				if exportedValue, ok := exportValue(raw, variable.Sensitive, options); ok {
					item.Environments[environment] = exportedValue
				}
			}
		}
		exported.Variables = append(exported.Variables, item)
	}
	pkg.Variables = exported
	return pkg, nil
}

func exportValue(raw json.RawMessage, sensitive bool, options Options) (ExportedValue, bool) {
	if len(raw) == 0 {
		return ExportedValue{}, false
	}
	if sensitive && !options.IncludeSensitiveValues {
		return ExportedValue{Redacted: true}, true
	}
	return ExportedValue{Value: append(json.RawMessage(nil), raw...)}, true
}

// Marshal returns a stable, indented JSON representation.
func (p Package) Marshal() ([]byte, error) {
	return json.MarshalIndent(p, "", "  ")
}

// ExportFile writes a package with owner-only permissions so an explicit
// sensitive-value export cannot be read by other local users by default.
func ExportFile(path string, rule rules.Rule, profile variables.Profile, options Options) error {
	pkg, err := Build(rule, profile, options)
	if err != nil {
		return err
	}
	data, err := pkg.Marshal()
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o600)
}
