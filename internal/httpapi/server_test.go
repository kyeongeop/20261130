package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"secretrotation/internal/graph"
	"secretrotation/internal/model"
	"secretrotation/internal/store"
)

func newTestServer(t *testing.T) (*httptest.Server, *store.Store) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "evidence.json"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { st.Close() })
	return httptest.NewServer(NewServer(st)), st
}

func post(t *testing.T, url string, body string) {
	t.Helper()
	resp, err := http.Post(url, "application/json", bytes.NewBufferString(body))
	if err != nil {
		t.Fatalf("post %s: %v", url, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("post %s status %d", url, resp.StatusCode)
	}
}

func TestEndToEndGraphAndImpact(t *testing.T) {
	server, _ := newTestServer(t)
	defer server.Close()

	post(t, server.URL+"/api/evidence/config", `{
	  "origin":"config/prod.yaml","observed_at":"2026-11-30T10:00:00Z",
	  "entries":[
	    {"service":"api-gateway","secret":"master-signing-key","access":"read"},
	    {"service":"token-worker","secret":"master-signing-key","access":"derive",
	     "derive":{"info":"tokens","length":32,"child_secret":"token-signing-key"}}
	  ]}`)
	post(t, server.URL+"/api/evidence/deployment", `{
	  "origin":"k8s/prod","observed_at":"2026-11-30T10:05:00Z",
	  "services":[{"service":"report-worker",
	    "volume_secrets":[{"secret":"token-signing-key","path":"/etc/token"}]}]}`)
	post(t, server.URL+"/api/evidence/runtime",
		`{"observed_at":"2026-11-30T11:00:00Z","service":"legacy-batch","action":"unknown_dependency"}`+"\n")

	resp, err := http.Get(server.URL + "/api/graph")
	if err != nil {
		t.Fatalf("graph: %v", err)
	}
	defer resp.Body.Close()
	var g model.Graph
	if err := json.NewDecoder(resp.Body).Decode(&g); err != nil {
		t.Fatalf("decode graph: %v", err)
	}
	if g.UnknownCount != 1 {
		t.Fatalf("unknown count = %d, want 1", g.UnknownCount)
	}
	status := map[string]string{}
	for _, svc := range g.Services {
		status[svc.Name] = svc.Status
	}
	if status["legacy-batch"] != "unknown" {
		t.Fatalf("legacy-batch status = %q", status["legacy-batch"])
	}

	impactResp, err := http.Get(server.URL + "/api/impact?secret=master-signing-key")
	if err != nil {
		t.Fatalf("impact: %v", err)
	}
	defer impactResp.Body.Close()
	var report model.ImpactReport
	if err := json.NewDecoder(impactResp.Body).Decode(&report); err != nil {
		t.Fatalf("decode impact: %v", err)
	}
	if !report.RequiresManualReview {
		t.Fatal("unknown service must require manual review")
	}
	known := map[string]bool{}
	for _, impact := range report.KnownAffected {
		known[impact.Service] = true
	}
	for _, name := range []string{"api-gateway", "token-worker", "report-worker"} {
		if !known[name] {
			t.Fatalf("known impact missing %q", name)
		}
	}

	bad, err := http.Get(server.URL + "/api/impact")
	if err != nil {
		t.Fatalf("impact without secret: %v", err)
	}
	bad.Body.Close()
	if bad.StatusCode != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", bad.StatusCode)
	}

	home, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("console: %v", err)
	}
	defer home.Body.Close()
	if home.StatusCode != http.StatusOK {
		t.Fatalf("console status = %d", home.StatusCode)
	}
}

func TestImpactConsistencyWithDirectBuilder(t *testing.T) {
	g := model.Graph{
		Services: []model.ServiceNode{{Name: "svc", Status: "known"}},
		Edges: []model.ServiceEdge{{
			Service: "svc", Secret: "k", Primary: model.UsageDirect,
			Usages: []model.UsageKind{model.UsageDirect}, Status: "known",
		}},
	}
	report := graph.Impact(g, "k")
	if report.TotalServices != 1 || len(report.KnownAffected) != 1 {
		t.Fatalf("unexpected report: %+v", report)
	}
}
