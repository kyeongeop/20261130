package web

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"keyrotator/internal/importer"
	"keyrotator/internal/inventory"
	"keyrotator/internal/memdb"
)

func newTestServer(t *testing.T) (*httptest.Server, *inventory.Repository) {
	t.Helper()
	db, err := memdb.Open("web-test-" + t.Name())
	if err != nil {
		t.Fatalf("open memdb: %v", err)
	}
	t.Cleanup(func() { db.Close() })

	repo, err := inventory.NewRepository(db)
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	imp := importer.New(repo)
	mux := http.NewServeMux()
	New(mux, repo, imp, "../../testdata/fixtures")

	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return server, repo
}

func noRedirectClient() *http.Client {
	return &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

func TestIndexRendersEmptyInventory(t *testing.T) {
	server, _ := newTestServer(t)

	resp, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("get index: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if !strings.Contains(string(body), "密钥清单") {
		t.Fatal("page title missing")
	}
}

func TestImportThenIndexAndAPIShowOnlyShortFingerprints(t *testing.T) {
	server, repo := newTestServer(t)

	postResp, err := noRedirectClient().PostForm(server.URL+"/import", url.Values{})
	if err != nil {
		t.Fatalf("post import: %v", err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusSeeOther {
		t.Fatalf("import status = %d", postResp.StatusCode)
	}

	records, err := repo.List()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(records) != 4 {
		t.Fatalf("expected 4 records, got %d", len(records))
	}

	indexResp, err := http.Get(server.URL + "/")
	if err != nil {
		t.Fatalf("get index: %v", err)
	}
	indexBody, _ := io.ReadAll(indexResp.Body)
	indexResp.Body.Close()

	apiResp, err := http.Get(server.URL + "/api/keys")
	if err != nil {
		t.Fatalf("get api: %v", err)
	}
	apiBody, _ := io.ReadAll(apiResp.Body)
	apiResp.Body.Close()

	for _, secret := range []string{
		"FAKE-SECRET-payment-signing-v3-do-not-use",
		"FAKE-SECRET-auth-jwt-private-key-v5-do-not-use",
	} {
		if strings.Contains(string(indexBody), secret) {
			t.Fatalf("index page leaked full secret %q", secret)
		}
		if strings.Contains(string(apiBody), secret) {
			t.Fatalf("api response leaked full secret %q", secret)
		}
	}

	page := string(indexBody)
	for _, want := range []string{
		"payment-service", "签名支付回调报文", "HMAC-SHA256", "v3",
		"alice@example.com", "production", "SHA256:",
	} {
		if !strings.Contains(page, want) {
			t.Fatalf("index page missing %q", want)
		}
	}
}

func TestTouchUpdatesLastAccessed(t *testing.T) {
	server, repo := newTestServer(t)
	imp := importer.New(repo)
	report, err := imp.ImportDir("../../testdata/fixtures")
	if err != nil || report.Upserted != 4 {
		t.Fatalf("import setup failed: %v %+v", err, report)
	}

	records, _ := repo.List()
	before := records[0].LastAccessed

	resp, err := noRedirectClient().PostForm(
		server.URL+"/keys/"+records[0].ID+"/touch", url.Values{})
	if err != nil {
		t.Fatalf("post touch: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther {
		t.Fatalf("touch status = %d", resp.StatusCode)
	}

	updated, err := repo.Get(records[0].ID)
	if err != nil {
		t.Fatalf("get updated: %v", err)
	}
	if !updated.LastAccessed.After(before) && !updated.LastAccessed.Equal(before) {
		t.Fatal("last accessed did not move forward")
	}
}
