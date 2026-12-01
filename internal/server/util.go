package server

import (
	"errors"
	"strconv"
)

func parseVersion(raw string) (int, error) {
	version, err := strconv.Atoi(raw)
	if err != nil || version <= 0 {
		return 0, errors.New("版本号必须是正整数: " + raw)
	}
	return version, nil
}
