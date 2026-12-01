package variables

import (
	"errors"
	"fmt"
)

var (
	// ErrInvalidProfile marks a structurally invalid profile.
	ErrInvalidProfile = errors.New("invalid variable profile")
	// ErrInvalidValue marks a value that does not match its declared type.
	ErrInvalidValue = errors.New("invalid variable value")
	// ErrMissingValue marks a value that cannot be resolved for an environment.
	ErrMissingValue = errors.New("variable value missing")
)

// Error carries the variable and environment involved in a validation failure.
type Error struct {
	Kind        error
	Variable    string
	Environment string
	Detail      string
}

func (e *Error) Error() string {
	where := e.Variable
	if e.Environment != "" {
		where += " (environment " + e.Environment + ")"
	}
	if where == "" {
		where = "profile"
	}
	return fmt.Sprintf("%s: %s: %s", e.Kind, where, e.Detail)
}

func (e *Error) Unwrap() error {
	return e.Kind
}

func profileError(variable, detail string) error {
	return &Error{Kind: ErrInvalidProfile, Variable: variable, Detail: detail}
}

func valueError(variable, environment, detail string) error {
	return &Error{
		Kind:        ErrInvalidValue,
		Variable:    variable,
		Environment: environment,
		Detail:      detail,
	}
}

func missingError(variable, environment string) error {
	return &Error{
		Kind:        ErrMissingValue,
		Variable:    variable,
		Environment: environment,
		Detail:      "no environment override and no default value",
	}
}
