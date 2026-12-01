package rules

import (
	"errors"
	"strings"
)

// Segment is one component of a parsed field path.
// Exactly one of Name / Index / Wildcard is meaningful:
//   - Wildcard matches any map key or array element.
//   - Index >= 0 addresses an array element.
//   - otherwise Name addresses an object member.
type Segment struct {
	Name     string
	Index    int
	Wildcard bool
}

// ParsePath parses paths like "user.contact.email", "items[0].id",
// "users.*.phone" and "items[*]".
func ParsePath(raw string) ([]Segment, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return nil, errors.New("field path is empty")
	}
	if strings.HasPrefix(path, ".") || strings.HasSuffix(path, ".") {
		return nil, errors.New("field path must not start or end with '.'")
	}
	if strings.Contains(path, "..") {
		return nil, errors.New("field path contains an empty segment ('..')")
	}

	var segs []Segment
	runes := []rune(path)
	for i := 0; i < len(runes); {
		switch runes[i] {
		case '.':
			i++
			continue
		case '[':
			closeIdx := strings.IndexRune(string(runes[i:]), ']')
			if closeIdx < 0 {
				return nil, errors.New("field path has '[' without matching ']'")
			}
			inner := strings.TrimSpace(string(runes[i+1 : i+closeIdx]))
			seg, err := parseBracket(inner)
			if err != nil {
				return nil, err
			}
			segs = append(segs, seg)
			i += closeIdx + 1
		default:
			next := i
			for next < len(runes) && runes[next] != '.' && runes[next] != '[' {
				next++
			}
			token := string(runes[i:next])
			seg, err := parseToken(token)
			if err != nil {
				return nil, err
			}
			segs = append(segs, seg)
			i = next
		}
	}
	if len(segs) == 0 {
		return nil, errors.New("field path has no segments")
	}
	return segs, nil
}

func parseToken(token string) (Segment, error) {
	token = strings.TrimSpace(token)
	if token == "" {
		return Segment{}, errors.New("field path contains an empty segment")
	}
	if token == "*" {
		return Segment{Wildcard: true}, nil
	}
	if strings.ContainsAny(token, "[] ") {
		return Segment{}, errors.New("invalid field path segment: " + token)
	}
	return Segment{Name: token}, nil
}

func parseBracket(inner string) (Segment, error) {
	if inner == "" {
		return Segment{}, errors.New("empty '[]' index in field path")
	}
	if inner == "*" {
		return Segment{Wildcard: true}, nil
	}
	idx := 0
	for _, r := range inner {
		if r < '0' || r > '9' {
			return Segment{}, errors.New("array index must be a non-negative integer or '*': " + inner)
		}
		idx = idx*10 + int(r-'0')
	}
	return Segment{Index: idx}, nil
}
