package desensitize

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

type pathSegment struct {
	key      string
	index    int
	isIndex  bool
	wildcard bool
}

type pathValue struct {
	path  string
	value any
}

func parsePath(path string) ([]pathSegment, error) {
	path = strings.TrimSpace(path)
	if path == "" || path == "$" {
		return nil, nil
	}
	if strings.HasPrefix(path, "/") {
		return parseJSONPointer(path)
	}
	path = strings.TrimPrefix(path, "$")
	path = strings.TrimPrefix(path, ".")
	if path == "" {
		return nil, nil
	}

	var segments []pathSegment
	var key strings.Builder
	flushKey := func() error {
		if key.Len() == 0 {
			return nil
		}
		raw := key.String()
		key.Reset()
		if raw == "*" {
			segments = append(segments, pathSegment{wildcard: true})
		} else {
			segments = append(segments, pathSegment{key: raw})
		}
		return nil
	}

	for i := 0; i < len(path); i++ {
		switch path[i] {
		case '\\':
			i++
			if i >= len(path) {
				return nil, fmt.Errorf("path %q ends with an escape", path)
			}
			key.WriteByte(path[i])
		case '.':
			if err := flushKey(); err != nil {
				return nil, err
			}
		case '[':
			if err := flushKey(); err != nil {
				return nil, err
			}
			end := findClosingBracket(path, i+1)
			if end < 0 {
				return nil, fmt.Errorf("path %q has an unterminated bracket", path)
			}
			seg, err := parseBracketSegment(path[i+1 : end])
			if err != nil {
				return nil, fmt.Errorf("path %q: %w", path, err)
			}
			segments = append(segments, seg)
			i = end
		default:
			key.WriteByte(path[i])
		}
	}
	if err := flushKey(); err != nil {
		return nil, err
	}
	return segments, nil
}

func findClosingBracket(path string, start int) int {
	quoted := byte(0)
	escaped := false
	for i := start; i < len(path); i++ {
		ch := path[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if quoted != 0 {
			if ch == quoted {
				quoted = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' {
			quoted = ch
			continue
		}
		if ch == ']' {
			return i
		}
	}
	return -1
}

func parseBracketSegment(raw string) (pathSegment, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return pathSegment{}, fmt.Errorf("empty bracket segment")
	}
	if raw == "*" {
		return pathSegment{wildcard: true}, nil
	}
	if raw[0] == '\'' || raw[0] == '"' {
		if len(raw) < 2 || raw[len(raw)-1] != raw[0] {
			return pathSegment{}, fmt.Errorf("unterminated quoted key")
		}
		quoted := raw[1 : len(raw)-1]
		quoted = strings.ReplaceAll(quoted, `\\`, `\`)
		quoted = strings.ReplaceAll(quoted, `\"`, `"`)
		quoted = strings.ReplaceAll(quoted, `\'`, `'`)
		return pathSegment{key: quoted}, nil
	}
	index, err := strconv.Atoi(raw)
	if err != nil {
		return pathSegment{}, fmt.Errorf("bracket segment %q is not an index or quoted key", raw)
	}
	return pathSegment{index: index, isIndex: true}, nil
}

func parseJSONPointer(path string) ([]pathSegment, error) {
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	segments := make([]pathSegment, 0, len(parts))
	for _, part := range parts {
		part = strings.ReplaceAll(part, "~1", "/")
		part = strings.ReplaceAll(part, "~0", "~")
		if part == "*" {
			segments = append(segments, pathSegment{wildcard: true})
			continue
		}
		if index, err := strconv.Atoi(part); err == nil {
			segments = append(segments, pathSegment{index: index, isIndex: true})
			continue
		}
		segments = append(segments, pathSegment{key: part})
	}
	return segments, nil
}

// transformPath visits every value selected by pattern. The callback receives
// the concrete path and current value and returns a replacement value plus
// whether it changed. Maps and slices are updated in place; the possible new
// root value is returned as well.
func transformPath(root any, pattern string, fn func(path string, value any) (any, bool)) (any, int, error) {
	segments, err := parsePath(pattern)
	if err != nil {
		return root, 0, err
	}
	newRoot, count, _, err := transformNode(root, segments, "$", fn)
	return newRoot, count, err
}

func collectPath(root any, pattern string) ([]pathValue, error) {
	var values []pathValue
	_, _, err := transformPath(root, pattern, func(path string, value any) (any, bool) {
		values = append(values, pathValue{path: path, value: value})
		return value, false
	})
	return values, err
}

func transformNode(node any, segments []pathSegment, path string, fn func(string, any) (any, bool)) (any, int, bool, error) {
	if len(segments) == 0 {
		replacement, changed := fn(path, node)
		if changed {
			return replacement, 1, true, nil
		}
		return node, 0, false, nil
	}
	seg := segments[0]
	switch current := node.(type) {
	case map[string]any:
		keys := make([]string, 0, 1)
		if seg.wildcard {
			keys = make([]string, 0, len(current))
			for key := range current {
				keys = append(keys, key)
			}
			sort.Strings(keys)
		} else if seg.isIndex {
			keys = append(keys, strconv.Itoa(seg.index))
		} else {
			keys = append(keys, seg.key)
		}
		total := 0
		changedAny := false
		for _, key := range keys {
			child, ok := current[key]
			if !ok {
				continue
			}
			replacement, count, changed, err := transformNode(child, segments[1:], appendJSONPath(path, key), fn)
			if err != nil {
				return node, total, changedAny, err
			}
			total += count
			if changed {
				current[key] = replacement
				changedAny = true
			}
		}
		return node, total, changedAny, nil
	case []any:
		total := 0
		changedAny := false
		if seg.wildcard {
			for index, child := range current {
				replacement, count, changed, err := transformNode(child, segments[1:], appendJSONIndex(path, index), fn)
				if err != nil {
					return node, total, changedAny, err
				}
				total += count
				if changed {
					current[index] = replacement
					changedAny = true
				}
			}
			return node, total, changedAny, nil
		}
		if !seg.isIndex {
			if index, err := strconv.Atoi(seg.key); err == nil {
				seg.index = index
				seg.isIndex = true
			}
		}
		if !seg.isIndex || seg.index < 0 || seg.index >= len(current) {
			return node, 0, false, nil
		}
		replacement, count, changed, err := transformNode(current[seg.index], segments[1:], appendJSONIndex(path, seg.index), fn)
		if err != nil {
			return node, 0, false, err
		}
		if changed {
			current[seg.index] = replacement
		}
		return node, count, changed, nil
	default:
		return node, 0, false, nil
	}
}

func walkStrings(root any, path string, fn func(path, value string) (string, bool)) (any, int) {
	switch current := root.(type) {
	case string:
		replacement, changed := fn(path, current)
		if changed {
			return replacement, 1
		}
		return current, 0
	case map[string]any:
		keys := make([]string, 0, len(current))
		for key := range current {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		total := 0
		for _, key := range keys {
			replacement, count := walkStrings(current[key], appendJSONPath(path, key), fn)
			if count > 0 {
				current[key] = replacement
			}
			total += count
		}
		return current, total
	case []any:
		total := 0
		for index, child := range current {
			replacement, count := walkStrings(child, appendJSONIndex(path, index), fn)
			if count > 0 {
				current[index] = replacement
			}
			total += count
		}
		return current, total
	default:
		return root, 0
	}
}
