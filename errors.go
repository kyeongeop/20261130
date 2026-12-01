package rotation

import "errors"

var (
	ErrNotFound          = errors.New("not found")
	ErrEnvironmentPaused = errors.New("environment is paused")
	ErrNoRollbackPoint   = errors.New("no previous environment version")
	ErrInvalidInput      = errors.New("invalid input")
)
