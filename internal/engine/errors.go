package engine

import "errors"

// ErrInvalidToken indicates an owner acknowledgment token did not match.
var ErrInvalidToken = errors.New("engine: invalid owner token")
