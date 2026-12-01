package rules

import (
	"encoding/json"
	"errors"
	"regexp"
	"strconv"

	"detectionrules/variables"
)

// ErrMissingPlaceholder marks a rule reference without a resolved value.
var ErrMissingPlaceholder = errors.New("rule variable missing")

var placeholderPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)

// Rule is a portable detection rule. String fields may reference variables
// with the ${name} syntax.
type Rule struct {
	ID          string `json:"id"`
	Name        string `json:"name,omitempty"`
	Description string `json:"description,omitempty"`
	Condition   string `json:"condition"`
}

// PlaceholderError identifies a rule placeholder that has no value.
type PlaceholderError struct {
	Name string
}

func (e *PlaceholderError) Error() string {
	return "rule variable missing: " + e.Name
}

func (e *PlaceholderError) Unwrap() error {
	return ErrMissingPlaceholder
}

// Render replaces ${name} placeholders with resolved values.
func (r Rule) Render(values map[string]any) (Rule, error) {
	rendered := r
	var err error
	if rendered.ID, err = renderText("id", r.ID, values); err != nil {
		return Rule{}, err
	}
	if rendered.Name, err = renderText("name", r.Name, values); err != nil {
		return Rule{}, err
	}
	if rendered.Description, err = renderText("description", r.Description, values); err != nil {
		return Rule{}, err
	}
	if rendered.Condition, err = renderText("condition", r.Condition, values); err != nil {
		return Rule{}, err
	}
	return rendered, nil
}

// RenderForEnvironment resolves a profile and renders the rule for one
// environment. Missing values stop rendering before the rule is returned.
func (r Rule) RenderForEnvironment(profile variables.Profile, environment string) (Rule, error) {
	values, err := profile.Resolve(environment)
	if err != nil {
		return Rule{}, err
	}
	return r.Render(values)
}

func renderText(field, text string, values map[string]any) (string, error) {
	var renderErr error
	rendered := placeholderPattern.ReplaceAllStringFunc(text, func(token string) string {
		if renderErr != nil {
			return token
		}
		match := placeholderPattern.FindStringSubmatch(token)
		name := match[1]
		value, exists := values[name]
		if !exists {
			renderErr = &PlaceholderError{Name: name}
			return token
		}
		formatted, err := formatValue(value)
		if err != nil {
			renderErr = &PlaceholderError{Name: name + " in " + field + ": " + err.Error()}
			return token
		}
		return formatted
	})
	if renderErr != nil {
		return "", renderErr
	}
	return rendered, nil
}

func formatValue(value any) (string, error) {
	switch typed := value.(type) {
	case string:
		return typed, nil
	case float64:
		return strconv.FormatFloat(typed, 'f', -1, 64), nil
	case bool:
		return strconv.FormatBool(typed), nil
	case json.Number:
		return typed.String(), nil
	default:
		return "", errors.New("unsupported variable value type")
	}
}
