package offline

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var semverPattern = regexp.MustCompile(
	`^([0-9]+)\.([0-9]+)\.([0-9]+)(?:-([0-9A-Za-z.-]+))?(?:\+([0-9A-Za-z.-]+))?$`,
)

type semVersion struct {
	major      uint64
	minor      uint64
	patch      uint64
	prerelease []string
}

func parseVersion(value string) (semVersion, error) {
	var v semVersion
	parts := semverPattern.FindStringSubmatch(value)
	if parts == nil {
		return v, fmt.Errorf("invalid semantic version %q", value)
	}
	var err error
	v.major, err = parseVersionNumber(parts[1])
	if err != nil {
		return v, err
	}
	v.minor, err = parseVersionNumber(parts[2])
	if err != nil {
		return v, err
	}
	v.patch, err = parseVersionNumber(parts[3])
	if err != nil {
		return v, err
	}
	if parts[4] != "" {
		v.prerelease = strings.Split(parts[4], ".")
		for _, identifier := range v.prerelease {
			if identifier == "" || (isNumeric(identifier) && hasLeadingZero(identifier)) {
				return semVersion{}, fmt.Errorf("invalid semantic version %q", value)
			}
		}
	}
	if parts[5] != "" {
		for _, identifier := range strings.Split(parts[5], ".") {
			if identifier == "" {
				return semVersion{}, fmt.Errorf("invalid semantic version %q", value)
			}
		}
	}
	return v, nil
}

func parseVersionNumber(value string) (uint64, error) {
	if len(value) > 1 && value[0] == '0' {
		return 0, fmt.Errorf("invalid semantic version number %q", value)
	}
	number, err := strconv.ParseUint(value, 10, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid semantic version number %q: %w", value, err)
	}
	return number, nil
}

func isNumeric(value string) bool {
	for _, r := range value {
		if r < '0' || r > '9' {
			return false
		}
	}
	return value != ""
}

func hasLeadingZero(value string) bool {
	return len(value) > 1 && value[0] == '0'
}

func compareVersions(left, right string) (int, error) {
	a, err := parseVersion(left)
	if err != nil {
		return 0, err
	}
	b, err := parseVersion(right)
	if err != nil {
		return 0, err
	}
	return compareParsedVersions(a, b), nil
}

func compareParsedVersions(a, b semVersion) int {
	if result := compareNumber(a.major, b.major); result != 0 {
		return result
	}
	if result := compareNumber(a.minor, b.minor); result != 0 {
		return result
	}
	if result := compareNumber(a.patch, b.patch); result != 0 {
		return result
	}
	if len(a.prerelease) == 0 && len(b.prerelease) == 0 {
		return 0
	}
	if len(a.prerelease) == 0 {
		return 1
	}
	if len(b.prerelease) == 0 {
		return -1
	}
	for i := 0; i < len(a.prerelease) && i < len(b.prerelease); i++ {
		if result := comparePrereleaseIdentifier(a.prerelease[i], b.prerelease[i]); result != 0 {
			return result
		}
	}
	switch {
	case len(a.prerelease) < len(b.prerelease):
		return -1
	case len(a.prerelease) > len(b.prerelease):
		return 1
	default:
		return 0
	}
}

func compareNumber(a, b uint64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func comparePrereleaseIdentifier(a, b string) int {
	aNumeric, bNumeric := isNumeric(a), isNumeric(b)
	switch {
	case aNumeric && bNumeric:
		switch {
		case len(a) < len(b):
			return -1
		case len(a) > len(b):
			return 1
		case a < b:
			return -1
		case a > b:
			return 1
		default:
			return 0
		}
	case aNumeric:
		return -1
	case bNumeric:
		return 1
	case a < b:
		return -1
	case a > b:
		return 1
	default:
		return 0
	}
}

func engineVersionSatisfied(actual string, requirement EngineRequirement) (bool, error) {
	if _, err := parseVersion(actual); err != nil {
		return false, fmt.Errorf("installed engine version: %w", err)
	}
	if requirement.MinVersion != "" {
		result, err := compareVersions(actual, requirement.MinVersion)
		if err != nil {
			return false, err
		}
		if result < 0 {
			return false, nil
		}
	}
	if requirement.MaxVersion != "" {
		result, err := compareVersions(actual, requirement.MaxVersion)
		if err != nil {
			return false, err
		}
		if result > 0 {
			return false, nil
		}
	}
	return true, nil
}

// CompareVersions exposes semantic version ordering for callers that need to
// present or audit engine compatibility.
func CompareVersions(left, right string) (int, error) {
	return compareVersions(left, right)
}
