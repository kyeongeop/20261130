package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeSampleLog(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "app.log")
	lines := []string{
		"login phone=13812345678",
		"clean heartbeat",
		"register email=a@b.com",
		"phone=13900001111 email=c@d.com",
		"clean again",
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCollectPreviewSamplesAndCounts(t *testing.T) {
	rules := testRules(t)
	res, err := CollectPreview(writeSampleLog(t), rules, 10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Samples) != 5 {
		t.Fatalf("want 5 samples, got %d", len(res.Samples))
	}
	if res.TotalReplaced != 4 {
		t.Fatalf("want 4 replacements, got %d", res.TotalReplaced)
	}
	if res.Truncated {
		t.Fatal("should not be truncated")
	}
	s := res.Samples[0]
	if s.Line != 1 || !strings.Contains(s.Before, "13812345678") || !strings.Contains(s.After, "[PHONE]") {
		t.Fatalf("bad first sample: %+v", s)
	}
}

func TestCollectPreviewTruncates(t *testing.T) {
	rules := testRules(t)
	res, err := CollectPreview(writeSampleLog(t), rules, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Samples) != 2 || !res.Truncated {
		t.Fatalf("want 2 truncated samples, got %+v", res)
	}
}

func TestCollectPreviewRuleFilter(t *testing.T) {
	rules := testRules(t)
	res, err := CollectPreview(writeSampleLog(t), rules, 10, "email")
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Samples) != 2 {
		t.Fatalf("want 2 email samples, got %d", len(res.Samples))
	}
	for _, s := range res.Samples {
		if len(s.Hits) != 1 || s.Hits[0].Rule != "email" {
			t.Fatalf("unexpected hits under filter: %+v", s.Hits)
		}
	}
	if res.TotalReplaced != 2 {
		t.Fatalf("want 2 email replacements, got %d", res.TotalReplaced)
	}
}

func newPreviewServer(t *testing.T, token string) *httptest.Server {
	t.Helper()
	h := &PreviewHandler{LogPath: writeSampleLog(t), Rules: testRules(t), Token: token}
	return httptest.NewServer(h)
}

func TestPreviewRejectsWithoutToken(t *testing.T) {
	srv := newPreviewServer(t, "secret")
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/preview")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401, got %d", resp.StatusCode)
	}
}

func TestPreviewRejectsWrongToken(t *testing.T) {
	srv := newPreviewServer(t, "secret")
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/preview", nil)
	req.Header.Set("Authorization", "Bearer wrong")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401, got %d", resp.StatusCode)
	}
}

func TestPreviewRejectsWhenTokenUnset(t *testing.T) {
	srv := newPreviewServer(t, "")
	defer srv.Close()
	resp, err := http.Get(srv.URL + "/preview?token=anything")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("want 401 when token unset, got %d", resp.StatusCode)
	}
}

func TestPreviewReadOnly(t *testing.T) {
	srv := newPreviewServer(t, "secret")
	defer srv.Close()
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete} {
		req, _ := http.NewRequest(method, srv.URL+"/preview?token=secret", nil)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusMethodNotAllowed {
			t.Fatalf("%s: want 405, got %d", method, resp.StatusCode)
		}
	}
}

func TestPreviewJSONWithBearerToken(t *testing.T) {
	srv := newPreviewServer(t, "secret")
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/preview?rule=phone", nil)
	req.Header.Set("Authorization", "Bearer secret")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	var res PreviewResult
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		t.Fatal(err)
	}
	if res.RuleFilter != "phone" || len(res.Samples) != 2 || res.TotalReplaced != 2 {
		t.Fatalf("unexpected result: %+v", res)
	}
}

func TestPreviewHTMLPage(t *testing.T) {
	srv := newPreviewServer(t, "secret")
	defer srv.Close()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/preview?token=secret", nil)
	req.Header.Set("Accept", "text/html")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("want 200, got %d", resp.StatusCode)
	}
	buf := make([]byte, 4096)
	n, _ := resp.Body.Read(buf)
	body := string(buf[:n])
	if !strings.Contains(body, "脱敏预演") || !strings.Contains(body, "[PHONE]") {
		t.Fatalf("HTML page missing expected content: %q", body)
	}
	if strings.Contains(body, "13812345678") == false {
		t.Fatal("HTML page should show before-value for comparison")
	}
}
