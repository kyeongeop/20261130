package mask

import (
	"sort"
	"strconv"

	"logmask/internal/rules"
)

// Apply runs the effective rules over a decoded JSON entry and returns the
// masked copy. Rules are evaluated in ascending priority order and the first
// applicable rule wins for each concrete field path.
func Apply(entry any, ruleList []rules.Rule) any {
	active := make([]rules.Rule, 0, len(ruleList))
	for _, rule := range ruleList {
		if rule.Enabled {
			active = append(active, rule)
		}
	}
	sort.SliceStable(active, func(i, j int) bool {
		return active[i].Priority < active[j].Priority
	})

	visited := map[string]bool{}
	for _, rule := range active {
		if exceptionMatches(entry, rule.Exceptions) {
			continue
		}
		segs, err := rules.ParsePath(rule.FieldPath)
		if err != nil {
			continue
		}
		walk(entry, nil, nil, false, segs, 0, "", visited, rule)
	}
	return entry
}

// walk descends node. parent/key/isMap locate node in its parent so leaf
// values can be replaced or removed even though map elements are not
// addressable in Go.
func walk(node, parent any, key any, isMap bool,
	segs []rules.Segment, depth int, concrete string,
	visited map[string]bool, rule rules.Rule) {

	if depth == len(segs) {
		if visited[concrete] || !eligible(node, rule) {
			return
		}
		applyAt(parent, key, isMap, node, rule)
		visited[concrete] = true
		return
	}

	seg := segs[depth]
	switch current := node.(type) {
	case map[string]any:
		if seg.Wildcard {
			for childKey, child := range current {
				walk(child, current, childKey, true, segs, depth+1,
					joinPath(concrete, childKey, true), visited, rule)
			}
			return
		}
		if seg.Name != "" {
			if child, ok := current[seg.Name]; ok {
				walk(child, current, seg.Name, true, segs, depth+1,
					joinPath(concrete, seg.Name, true), visited, rule)
			}
		}
	case []any:
		if seg.Wildcard {
			for idx, child := range current {
				walk(child, current, idx, false, segs, depth+1,
					joinPath(concrete, idx, false), visited, rule)
			}
			return
		}
		if seg.Index >= 0 && seg.Index < len(current) {
			walk(current[seg.Index], current, seg.Index, false, segs, depth+1,
				joinPath(concrete, seg.Index, false), visited, rule)
		}
	}
}

func applyAt(parent any, key any, isMap bool, node any, rule rules.Rule) {
	if parent == nil {
		return
	}
	if isMap {
		object := parent.(map[string]any)
		field := key.(string)
		if rule.Action == rules.ActionRemove {
			delete(object, field)
			return
		}
		object[field] = transform(node, rule)
		return
	}
	slice := parent.([]any)
	idx := key.(int)
	if rule.Action == rules.ActionRemove {
		slice[idx] = nil
		return
	}
	slice[idx] = transform(node, rule)
}

func joinPath(concrete string, key any, isMap bool) string {
	if concrete == "" {
		if isMap {
			return key.(string)
		}
		return "[" + strconv.Itoa(key.(int)) + "]"
	}
	if isMap {
		return concrete + "." + key.(string)
	}
	return concrete + "[" + strconv.Itoa(key.(int)) + "]"
}
