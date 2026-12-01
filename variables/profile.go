package variables

import (
	"encoding/json"
	"os"
	"regexp"
	"sort"
)

const (
	SourceEnvironment = "environment"
	SourceDefault     = "default"
)

var variableNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Variable is one configurable value in a profile.
type Variable struct {
	Name         string                     `json:"name"`
	Type         ValueType                  `json:"type"`
	Description  string                     `json:"description,omitempty"`
	Pattern      string                     `json:"pattern,omitempty"`
	Sensitive    bool                       `json:"sensitive,omitempty"`
	Default      json.RawMessage            `json:"default,omitempty"`
	Environments map[string]json.RawMessage `json:"environments,omitempty"`
}

// Profile is a set of variables shared by rules in every environment.
type Profile struct {
	Name      string     `json:"name,omitempty"`
	Variables []Variable `json:"variables"`
}

// Resolution contains the values and their origin for one environment.
type Resolution struct {
	Environment string
	Values      map[string]any
	Sources     map[string]string
}

// ParseProfile decodes and validates a JSON variable profile.
func ParseProfile(data []byte) (Profile, error) {
	var profile Profile
	if err := json.Unmarshal(data, &profile); err != nil {
		return Profile{}, profileError("", "cannot decode JSON: "+err.Error())
	}
	if err := profile.Validate(); err != nil {
		return Profile{}, err
	}
	return profile, nil
}

// LoadProfile reads, decodes, and validates a profile from disk.
func LoadProfile(path string) (Profile, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Profile{}, profileError("", "cannot read profile: "+err.Error())
	}
	return ParseProfile(data)
}

// Validate checks names, types, patterns, and every declared value.
func (p Profile) Validate() error {
	seen := make(map[string]struct{}, len(p.Variables))
	for i := range p.Variables {
		variable := &p.Variables[i]
		if !variableNamePattern.MatchString(variable.Name) {
			return profileError(variable.Name, "name must be a valid identifier")
		}
		if _, exists := seen[variable.Name]; exists {
			return profileError(variable.Name, "duplicate variable name")
		}
		seen[variable.Name] = struct{}{}

		if !variable.Type.valid() {
			return profileError(variable.Name, "unknown value type "+string(variable.Type))
		}
		pattern, err := variable.compilePattern()
		if err != nil {
			return err
		}
		if isPresent(variable.Default) {
			if _, err := decodeValue(variable.Name, variable.Default, "", variable.Type, pattern); err != nil {
				return err
			}
		}

		environments := make([]string, 0, len(variable.Environments))
		for environment := range variable.Environments {
			environments = append(environments, environment)
		}
		sort.Strings(environments)
		for _, environment := range environments {
			if environment == "" {
				return profileError(variable.Name, "environment name must not be empty")
			}
			raw := variable.Environments[environment]
			if !isPresent(raw) {
				continue
			}
			if _, err := decodeValue(variable.Name, raw, environment, variable.Type, pattern); err != nil {
				return err
			}
		}
	}
	return nil
}

func (v Variable) compilePattern() (*regexp.Regexp, error) {
	if v.Pattern == "" {
		return nil, nil
	}
	if !v.Type.stringLike() {
		return nil, profileError(v.Name, "pattern requires a string-like type")
	}
	pattern, err := regexp.Compile(v.Pattern)
	if err != nil {
		return nil, profileError(v.Name, "invalid pattern: "+err.Error())
	}
	return pattern, nil
}

func (v Variable) lookup(environment string) (json.RawMessage, string, bool) {
	if environment != "" {
		if raw, exists := v.Environments[environment]; exists {
			if !isPresent(raw) {
				return nil, "", false
			}
			return raw, SourceEnvironment, true
		}
	}
	if isPresent(v.Default) {
		return v.Default, SourceDefault, true
	}
	return nil, "", false
}

// Resolve returns the validated values for one environment.
func (p Profile) Resolve(environment string) (map[string]any, error) {
	resolution, err := p.ResolveDetailed(environment)
	if err != nil {
		return nil, err
	}
	return resolution.Values, nil
}

// ResolveDetailed resolves values and records whether each came from an
// environment override or the default.
func (p Profile) ResolveDetailed(environment string) (Resolution, error) {
	if err := p.Validate(); err != nil {
		return Resolution{}, err
	}
	result := Resolution{
		Environment: environment,
		Values:      make(map[string]any, len(p.Variables)),
		Sources:     make(map[string]string, len(p.Variables)),
	}
	for i := range p.Variables {
		variable := &p.Variables[i]
		raw, source, ok := variable.lookup(environment)
		if !ok {
			return Resolution{}, missingError(variable.Name, environment)
		}
		pattern, err := variable.compilePattern()
		if err != nil {
			return Resolution{}, err
		}
		value, err := decodeValue(variable.Name, raw, environment, variable.Type, pattern)
		if err != nil {
			return Resolution{}, err
		}
		result.Values[variable.Name] = value
		result.Sources[variable.Name] = source
	}
	return result, nil
}
