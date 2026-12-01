// Package graph builds the secret dependency graph from normalized evidence.
package graph

import (
	"sort"
	"time"

	"secretrotation/internal/model"
)

type edgeAccumulator struct {
	usages      map[model.UsageKind]bool
	evidenceIDs []string
	cache       *model.CacheInfo
	derivation  *model.DerivationInfo
	unknown     []string
	status      string
}

type edgeKey struct{ service, secret string }

type serviceAccumulator struct {
	sources map[string]bool
	secrets map[string]bool
	unknown []string
}

// Build constructs the dependency graph. Services with incomplete evidence
// are kept as "unknown" nodes and edges; nothing is silently excluded.
func Build(evidence []model.Evidence) model.Graph {
	services := map[string]*serviceAccumulator{}
	secretSet := map[string]bool{}
	secretSources := map[string]map[string]bool{}
	secretParents := map[string]map[string]bool{}
	derived := map[string]bool{}
	derivations := map[string]*model.DerivationEdge{}
	edges := map[edgeKey]*edgeAccumulator{}

	for _, ev := range evidence {
		svc := getService(services, ev.Service)
		svc.sources[string(ev.Source)] = true

		if ev.Secret == "" || ev.Usage == "" {
			reason := "evidence lacks secret or usage classification"
			if ev.Note != "" {
				reason = ev.Note
			}
			svc.unknown = appendUnique(svc.unknown, reason)
			if ev.Secret != "" {
				secretSet[ev.Secret] = true
				if secretSources[ev.Secret] == nil {
					secretSources[ev.Secret] = map[string]bool{}
				}
				secretSources[ev.Secret][string(ev.Source)] = true
				svc.secrets[ev.Secret] = true
				key := edgeKey{ev.Service, ev.Secret}
				acc := getEdge(edges, key)
				acc.status = "unknown"
				acc.unknown = appendUnique(acc.unknown, reason)
				acc.evidenceIDs = appendUnique(acc.evidenceIDs, ev.ID)
			}
			continue
		}

		secretSet[ev.Secret] = true
		if secretSources[ev.Secret] == nil {
			secretSources[ev.Secret] = map[string]bool{}
		}
		secretSources[ev.Secret][string(ev.Source)] = true
		svc.secrets[ev.Secret] = true
		key := edgeKey{ev.Service, ev.Secret}
		acc := getEdge(edges, key)
		acc.usages[ev.Usage] = true
		acc.evidenceIDs = appendUnique(acc.evidenceIDs, ev.ID)
		if ev.Cache != nil {
			acc.cache = ev.Cache
		}
		if ev.Derivation != nil {
			acc.derivation = ev.Derivation
			child := ev.Derivation.ChildSecret
			if child != "" {
				secretSet[child] = true
				if secretSources[child] == nil {
					secretSources[child] = map[string]bool{}
				}
				secretSources[child][string(ev.Source)] = true
				derived[child] = true
				if secretParents[child] == nil {
					secretParents[child] = map[string]bool{}
				}
				secretParents[child][ev.Secret] = true
				derKey := ev.Secret + "->" + child
				if _, ok := derivations[derKey]; !ok {
					derivations[derKey] = &model.DerivationEdge{
						Parent:      ev.Secret,
						Child:       child,
						Algorithm:   ev.Derivation.Algorithm,
						Info:        ev.Derivation.Info,
						Fingerprint: ev.Derivation.Fingerprint,
					}
				}
				derivations[derKey].EvidenceIDs = appendUnique(
					derivations[derKey].EvidenceIDs, ev.ID)
			}
		}
	}

	return assemble(services, secretSet, secretSources, secretParents, derived, edges, derivations)
}

func assemble(
	services map[string]*serviceAccumulator,
	secretSet map[string]bool,
	secretSources map[string]map[string]bool,
	secretParents map[string]map[string]bool,
	derived map[string]bool,
	edges map[edgeKey]*edgeAccumulator,
	derivations map[string]*model.DerivationEdge,
) model.Graph {
	g := model.Graph{GeneratedAt: time.Now().UTC().Format(time.RFC3339)}

	secretNames := sortedKeys(secretSet)
	for _, name := range secretNames {
		node := model.SecretNode{
			Name:    name,
			Derived: derived[name],
			Sources: sortedSet(secretSources[name]),
		}
		if parents := secretParents[name]; len(parents) > 0 {
			node.Parents = sortedSet(parents)
		}
		g.Secrets = append(g.Secrets, node)
	}

	serviceNames := sortedServiceKeys(services)
	for _, name := range serviceNames {
		acc := services[name]
		node := model.ServiceNode{
			Name:    name,
			Status:  "known",
			Sources: sortedSet(acc.sources),
			Secrets: sortedSet(acc.secrets),
		}
		if len(acc.unknown) > 0 {
			node.Status = "unknown"
			node.UnknownReasons = acc.unknown
			g.UnknownCount++
		}
		g.Services = append(g.Services, node)
	}

	edgeKeys := make([]edgeKey, 0, len(edges))
	for key := range edges {
		edgeKeys = append(edgeKeys, key)
	}
	sort.Slice(edgeKeys, func(i, j int) bool {
		if edgeKeys[i].service != edgeKeys[j].service {
			return edgeKeys[i].service < edgeKeys[j].service
		}
		return edgeKeys[i].secret < edgeKeys[j].secret
	})
	for _, key := range edgeKeys {
		acc := edges[key]
		usages := sortedUsages(acc.usages)
		edge := model.ServiceEdge{
			Service:        key.service,
			Secret:         key.secret,
			Primary:        primaryUsage(usages),
			Usages:         usages,
			Status:         acc.status,
			EvidenceIDs:    acc.evidenceIDs,
			Cache:          acc.cache,
			Derivation:     acc.derivation,
			UnknownReasons: acc.unknown,
		}
		if edge.Status == "" {
			edge.Status = "known"
		}
		if edge.Primary == "" {
			edge.Primary = model.UsageKind("unknown")
		}
		g.Edges = append(g.Edges, edge)
	}

	derKeys := make([]string, 0, len(derivations))
	for key := range derivations {
		derKeys = append(derKeys, key)
	}
	sort.Strings(derKeys)
	for _, key := range derKeys {
		g.Derivations = append(g.Derivations, *derivations[key])
	}
	return g
}
