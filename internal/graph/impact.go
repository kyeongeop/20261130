package graph

import (
	"sort"
	"time"

	"secretrotation/internal/model"
)

// Impact computes the rotation blast radius of one secret.
//
// Unknown services are never excluded: any edge marked unknown and any
// unknown service that touches the secret (or material derived from it) is
// reported under unknown_affected with requires_manual_review set.
func Impact(g model.Graph, secret string) model.ImpactReport {
	report := model.ImpactReport{
		Secret:      secret,
		GeneratedAt: time.Now().UTC().Format(time.RFC3339),
	}

	children := derivedClosure(g, secret)
	report.DerivedSecrets = children
	inScope := map[string]bool{secret: true}
	for _, child := range children {
		inScope[child] = true
	}

	serviceStatus := map[string]string{}
	for _, svc := range g.Services {
		serviceStatus[svc.Name] = svc.Status
	}

	impacted := map[string]*model.ServiceImpact{}
	for _, edge := range g.Edges {
		if !inScope[edge.Secret] {
			continue
		}
		impact, ok := impacted[edge.Service]
		if !ok {
			impact = &model.ServiceImpact{
				Service: edge.Service,
				Status:  serviceStatus[edge.Service],
				Path:    buildPath(g, secret, edge.Secret),
			}
			impacted[edge.Service] = impact
		}
		if edge.Status == "unknown" || impact.Status == "unknown" {
			impact.Status = "unknown"
			impact.Reasons = mergeReasons(impact.Reasons, edge.UnknownReasons)
			report.RequiresManualReview = true
		}
		if edge.Primary != "" && edge.Primary != "unknown" {
			impact.Relation = strongerRelation(impact.Relation, edge.Primary)
		}
	}

	names := make([]string, 0, len(impacted))
	for name := range impacted {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		impact := impacted[name]
		if impact.Status == "unknown" {
			report.UnknownAffected = append(report.UnknownAffected, *impact)
		} else {
			report.KnownAffected = append(report.KnownAffected, *impact)
		}
	}

	// Services whose dependency information is incomplete cannot be proven
	// independent of any secret, so they are surfaced for every rotation.
	unknownByName := map[string]bool{}
	for _, impact := range report.UnknownAffected {
		unknownByName[impact.Service] = true
	}
	for _, svc := range g.Services {
		if svc.Status != "unknown" || unknownByName[svc.Name] {
			continue
		}
		entry := model.ServiceImpact{
			Service: svc.Name,
			Status:  "unknown",
			Reasons: svc.UnknownReasons,
		}
		report.UnknownServices = append(report.UnknownServices, entry)
		unknownByName[svc.Name] = true
	}
	if len(report.UnknownServices) > 0 || len(report.UnknownAffected) > 0 {
		report.RequiresManualReview = true
	}
	report.TotalServices = len(impacted)
	return report
}

// derivedClosure returns all secrets transitively derived from root.
func derivedClosure(g model.Graph, root string) []string {
	seen := map[string]bool{}
	queue := []string{root}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, der := range g.Derivations {
			if der.Parent != current || seen[der.Child] || der.Child == root {
				continue
			}
			seen[der.Child] = true
			queue = append(queue, der.Child)
		}
	}
	return sortedKeys(seen)
}

func buildPath(g model.Graph, root, target string) []string {
	if root == target {
		return []string{root}
	}
	parent := map[string]string{}
	queue := []string{root}
	visited := map[string]bool{root: true}
	for len(queue) > 0 {
		current := queue[0]
		queue = queue[1:]
		for _, der := range g.Derivations {
			if der.Parent != current || visited[der.Child] {
				continue
			}
			visited[der.Child] = true
			parent[der.Child] = current
			queue = append(queue, der.Child)
		}
	}
	path := []string{target}
	for node := target; node != root; {
		up, ok := parent[node]
		if !ok {
			return nil
		}
		path = append([]string{up}, path...)
		node = up
	}
	return path
}

func mergeReasons(existing []string, additions []string) []string {
	for _, reason := range additions {
		existing = appendUnique(existing, reason)
	}
	return existing
}

func strongerRelation(current, candidate model.UsageKind) model.UsageKind {
	if current == "" {
		return candidate
	}
	rank := map[model.UsageKind]int{
		model.UsageDirect:  3,
		model.UsageCache:   2,
		model.UsageDerived: 1,
	}
	if rank[candidate] > rank[current] {
		return candidate
	}
	return current
}
