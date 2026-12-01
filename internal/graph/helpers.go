package graph

import (
	"sort"

	"secretrotation/internal/model"
)

func getService(m map[string]*serviceAccumulator, name string) *serviceAccumulator {
	if acc, ok := m[name]; ok {
		return acc
	}
	acc := &serviceAccumulator{
		sources: map[string]bool{},
		secrets: map[string]bool{},
	}
	m[name] = acc
	return acc
}

func getEdge(m map[edgeKey]*edgeAccumulator, key edgeKey) *edgeAccumulator {
	if acc, ok := m[key]; ok {
		return acc
	}
	acc := &edgeAccumulator{
		usages: map[model.UsageKind]bool{},
		status: "known",
	}
	m[key] = acc
	return acc
}

func appendUnique(items []string, value string) []string {
	if value == "" {
		return items
	}
	for _, item := range items {
		if item == value {
			return items
		}
	}
	return append(items, value)
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func sortedSet(m map[string]bool) []string {
	return sortedKeys(m)
}

func sortedServiceKeys(m map[string]*serviceAccumulator) []string {
	out := make([]string, 0, len(m))
	for key := range m {
		out = append(out, key)
	}
	sort.Strings(out)
	return out
}

func sortedUsages(m map[model.UsageKind]bool) []model.UsageKind {
	priority := []model.UsageKind{model.UsageDirect, model.UsageCache, model.UsageDerived}
	var out []model.UsageKind
	for _, usage := range priority {
		if m[usage] {
			out = append(out, usage)
		}
	}
	return out
}

func primaryUsage(usages []model.UsageKind) model.UsageKind {
	if len(usages) == 0 {
		return ""
	}
	return usages[0]
}
