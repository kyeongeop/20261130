package graph

import (
	"testing"

	"secretrotation/internal/ingest"
	"secretrotation/internal/model"
)

const configDoc = `{
  "kind": "config",
  "origin": "config/prod.yaml",
  "observed_at": "2026-11-30T10:00:00Z",
  "entries": [
    {"service": "api-gateway", "secret": "master-signing-key", "access": "read"},
    {"service": "billing", "secret": "master-signing-key", "access": "cache", "cache_ttl_seconds": 300, "refresh_mode": "ttl"},
    {"service": "token-worker", "secret": "master-signing-key", "access": "derive",
     "derive": {"algorithm": "HKDF-SHA256", "info": "tokens", "length": 32, "child_secret": "token-signing-key"}}
  ]
}`

const deploymentDoc = `{
  "kind": "deployment",
  "origin": "k8s/prod",
  "observed_at": "2026-11-30T10:05:00Z",
  "services": [
    {"service": "api-gateway", "env_secrets": [{"secret": "master-signing-key", "env": "SIGNING_KEY"}]},
    {"service": "report-worker", "volume_secrets": [{"secret": "token-signing-key", "path": "/etc/secrets/token"}]}
  ]
}`

const runtimeLogs = `
{"observed_at":"2026-11-30T11:00:00Z","service":"billing","action":"cache_refresh","secret":"master-signing-key","cache":{"ttl_seconds":300}}
{"observed_at":"2026-11-30T11:01:00Z","service":"legacy-batch","action":"unknown_dependency"}
{"observed_at":"2026-11-30T11:02:00Z","service":"edge-proxy","action":"mystery_call","secret":"master-signing-key"}
`

func buildTestGraph(t *testing.T) model.Graph {
	t.Helper()
	var all []model.Evidence
	if _, ev, err := ingest.ParseConfig([]byte(configDoc)); err != nil {
		t.Fatalf("parse config: %v", err)
	} else {
		all = append(all, ev...)
	}
	if _, ev, err := ingest.ParseDeployment([]byte(deploymentDoc)); err != nil {
		t.Fatalf("parse deployment: %v", err)
	} else {
		all = append(all, ev...)
	}
	if _, ev, err := ingest.ParseRuntime([]byte(runtimeLogs)); err != nil {
		t.Fatalf("parse runtime: %v", err)
	} else {
		all = append(all, ev...)
	}
	return Build(all)
}

func TestEdgeClassifications(t *testing.T) {
	g := buildTestGraph(t)
	byKey := map[string]model.ServiceEdge{}
	for _, edge := range g.Edges {
		byKey[edge.Service+"|"+edge.Secret] = edge
	}

	direct := byKey["api-gateway|master-signing-key"]
	if direct.Primary != model.UsageDirect || direct.Status != "known" {
		t.Fatalf("api-gateway edge = %+v", direct)
	}
	cache := byKey["billing|master-signing-key"]
	if cache.Primary != model.UsageCache || cache.Cache == nil ||
		cache.Cache.TTLSeconds != 300 {
		t.Fatalf("billing edge = %+v", cache)
	}
	derived := byKey["token-worker|master-signing-key"]
	if derived.Primary != model.UsageDerived || derived.Derivation == nil ||
		derived.Derivation.ChildSecret != "token-signing-key" {
		t.Fatalf("token-worker edge = %+v", derived)
	}
}

func TestUnknownServicesRetained(t *testing.T) {
	g := buildTestGraph(t)
	status := map[string]string{}
	for _, svc := range g.Services {
		status[svc.Name] = svc.Status
	}
	if status["legacy-batch"] != "unknown" {
		t.Fatalf("legacy-batch must stay in graph as unknown, got %q", status["legacy-batch"])
	}
	if status["edge-proxy"] != "unknown" {
		t.Fatalf("edge-proxy has unclassified action, got %q", status["edge-proxy"])
	}
	if g.UnknownCount < 2 {
		t.Fatalf("unknown count = %d, want >= 2", g.UnknownCount)
	}
	edge, ok := findEdge(g, "edge-proxy", "master-signing-key")
	if !ok || edge.Status != "unknown" {
		t.Fatalf("edge-proxy edge must be unknown: %+v", edge)
	}
}

func TestRotationImpactIncludesDerivedAndUnknown(t *testing.T) {
	g := buildTestGraph(t)
	report := Impact(g, "master-signing-key")

	hasChild := false
	for _, child := range report.DerivedSecrets {
		if child == "token-signing-key" {
			hasChild = true
		}
	}
	if !hasChild {
		t.Fatalf("derived child missing from report: %+v", report.DerivedSecrets)
	}

	names := map[string]bool{}
	for _, impact := range report.KnownAffected {
		names[impact.Service] = true
	}
	for _, impact := range report.UnknownAffected {
		names[impact.Service] = true
	}
	for _, expected := range []string{"api-gateway", "billing", "token-worker", "report-worker", "edge-proxy"} {
		if !names[expected] {
			t.Fatalf("rotation impact missing service %q: %+v", expected, names)
		}
	}
	if !report.RequiresManualReview {
		t.Fatal("unknown dependencies must force manual review")
	}

	unknownNames := map[string]bool{}
	for _, impact := range report.UnknownAffected {
		unknownNames[impact.Service] = true
	}
	if !unknownNames["edge-proxy"] {
		t.Fatalf("edge-proxy must be listed as unknown affected: %+v", report.UnknownAffected)
	}
	untracked := map[string]bool{}
	for _, impact := range report.UnknownServices {
		untracked[impact.Service] = true
	}
	if !untracked["legacy-batch"] {
		t.Fatalf("legacy-batch has no dependency info and must not be excluded: %+v", report.UnknownServices)
	}

	worker := findImpact(report.KnownAffected, "report-worker")
	if worker == nil || len(worker.Path) < 2 ||
		worker.Path[0] != "master-signing-key" ||
		worker.Path[len(worker.Path)-1] != "token-signing-key" {
		t.Fatalf("derivation path wrong for report-worker: %+v", worker)
	}
}

func findEdge(g model.Graph, service, secret string) (model.ServiceEdge, bool) {
	for _, edge := range g.Edges {
		if edge.Service == service && edge.Secret == secret {
			return edge, true
		}
	}
	return model.ServiceEdge{}, false
}

func findImpact(impacts []model.ServiceImpact, service string) *model.ServiceImpact {
	for i := range impacts {
		if impacts[i].Service == service {
			return &impacts[i]
		}
	}
	return nil
}
