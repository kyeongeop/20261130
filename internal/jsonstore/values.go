package jsonstore

import (
	"database/sql/driver"
	"fmt"
	"time"
)

func namedValues(args []driver.NamedValue) ([]any, error) {
	out := make([]any, len(args))
	for i, arg := range args {
		if arg.Name != "" {
			return nil, fmt.Errorf("jsonstore: named parameters are not supported")
		}
		out[i] = arg.Value
	}
	return out, nil
}

func positionalValues(args []driver.Value) ([]any, error) {
	out := make([]any, len(args))
	for i, arg := range args {
		out[i] = arg
	}
	return out, nil
}

// checkNamedValue accepts the value kinds persisted by this driver. Anything
// else falls back to database/sql's default conversion rules.
func checkNamedValue(nv *driver.NamedValue) error {
	switch nv.Value.(type) {
	case nil, int, int8, int16, int32, int64,
		uint, uint8, uint16, uint32, uint64,
		float32, float64, bool, string, []byte, time.Time:
		return nil
	case driver.Valuer:
		return nil
	default:
		return driver.ErrSkip
	}
}
