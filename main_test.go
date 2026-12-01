package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	store, err := openStore(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewServer(newServer(store))
}

func rule(id, pattern string) string {
	return fmt.Sprintf(`{"id":%q,"name":%q,"pattern":%q,"severity":"high"}`, id, id, pattern)
}

func do(t *testing.T, method, url string, body any, want int) map[string]any {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req, err := http.NewRequest(method, url, &buf)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	if resp.StatusCode != want {
		t.Fatalf("%s %s: got %d want %d, body=%v", method, url, resp.StatusCode, want, out)
	}
	return out
}

func putVersion(t *testing.T, base, ver string, files map[string]string) map[string]any {
	t.Helper()
	return do(t, "PUT", base+"/api/packages/waf/versions/"+ver,
		map[string]any{"files": files}, http.StatusCreated)
}

func TestPublishGrayAckAndRollback(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	v1 := putVersion(t, ts.URL, "v1.0.0", map[string]string{
		"sqli/basic.json": rule("r1", `union\s+select`),
	})
	d1 := v1["digest"].(string)
	if d1 == "" {
		t.Fatal("缺少内容摘要")
	}

	// 同版本不同内容必须冲突。
	do(t, "PUT", ts.URL+"/api/packages/waf/versions/v1.0.0",
		map[string]any{"files": map[string]string{
			"sqli/basic.json": rule("r1", `union\s+select\s+\w+`),
		}}, http.StatusConflict)

	v2 := putVersion(t, ts.URL, "v1.1.0", map[string]string{
		"sqli/basic.json": rule("r1", `union\s+select`),
		"xss/basic.json":  rule("r2", `<script\b`),
	})

	// 灰度发布到 node-a。
	rel := do(t, "POST", ts.URL+"/api/packages/waf/releases",
		map[string]any{"version": "v1.1.0", "nodes": []string{"node-a"}}, http.StatusCreated)
	relID := rel["id"].(string)
	if rel["status"] != StatusPublishing {
		t.Fatalf("节点确认前不应成功: %v", rel["status"])
	}
	cs := rel["change_summary"].(map[string]any)
	if cs["from_version"] != "v1.0.0" || cs["to_version"] != "v1.1.0" {
		t.Fatalf("变更摘要版本不对: %v", cs)
	}
	if added := cs["added"].([]any); len(added) != 1 || added[0] != "xss/basic.json" {
		t.Fatalf("变更摘要 added 不对: %v", added)
	}

	// 非目标节点确认灰度发布应被拒绝。
	do(t, "POST", ts.URL+"/api/releases/"+relID+"/ack",
		map[string]any{"node": "node-b", "digest": v2["digest"]}, http.StatusConflict)
	// 摘要不一致应被拒绝。
	do(t, "POST", ts.URL+"/api/releases/"+relID+"/ack",
		map[string]any{"node": "node-a", "digest": "sha256:bad"}, http.StatusConflict)

	// 目标节点确认后成功。
	rel = do(t, "POST", ts.URL+"/api/releases/"+relID+"/ack",
		map[string]any{"node": "node-a", "digest": v2["digest"]}, http.StatusOK)
	if rel["status"] != StatusSuccess {
		t.Fatalf("确认后应为 success: %v", rel["status"])
	}

	// 节点状态可查：能回答服务器跑的是哪个版本。
	resp, err := http.Get(ts.URL + "/api/nodes")
	if err != nil {
		t.Fatal(err)
	}
	var nodes []NodeState
	_ = json.NewDecoder(resp.Body).Decode(&nodes)
	resp.Body.Close()
	if len(nodes) != 1 || nodes[0].Version != "v1.1.0" || nodes[0].Digest != v2["digest"] {
		t.Fatalf("节点状态不对: %+v", nodes)
	}

	// 快速回滚到 v1.0.0，沿用灰度目标节点。
	rb := do(t, "POST", ts.URL+"/api/releases/"+relID+"/rollback", nil, http.StatusCreated)
	if rb["to_version"] != "v1.0.0" || rb["rollback_of"] != relID {
		t.Fatalf("回滚发布不对: %v", rb)
	}
	if rb["status"] != StatusPublishing {
		t.Fatalf("回滚发布需重新等节点确认: %v", rb["status"])
	}
	rbID := rb["id"].(string)
	rb = do(t, "POST", ts.URL+"/api/releases/"+rbID+"/ack",
		map[string]any{"node": "node-a", "digest": d1}, http.StatusOK)
	if rb["status"] != StatusSuccess {
		t.Fatalf("回滚确认后应为 success: %v", rb["status"])
	}
}

func TestFullReleaseWaitsForAllNodes(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()

	v := putVersion(t, ts.URL, "v1.0.0", map[string]string{
		"rce/basic.json": rule("r1", `;\s*cat\s+/etc/passwd`),
	})
	for _, n := range []string{"node-1", "node-2"} {
		do(t, "POST", ts.URL+"/api/nodes/register",
			map[string]any{"node": n, "package": "waf"}, http.StatusOK)
	}
	rel := do(t, "POST", ts.URL+"/api/packages/waf/releases",
		map[string]any{"version": "v1.0.0"}, http.StatusCreated)
	relID := rel["id"].(string)
	if rel["gray"] != false {
		t.Fatal("无 nodes 应为全量发布")
	}
	if len(rel["target_nodes"].([]any)) != 2 {
		t.Fatalf("全量发布目标应为全部已注册节点: %v", rel["target_nodes"])
	}
	if rel["status"] != StatusPublishing {
		t.Fatal("无任何节点确认前不能显示全量成功")
	}
	// 两个节点依次确认；第一个确认后仍不能成功。
	rel = do(t, "POST", ts.URL+"/api/releases/"+relID+"/ack",
		map[string]any{"node": "node-1", "digest": v["digest"]}, http.StatusOK)
	if rel["status"] != StatusPublishing {
		t.Fatal("部分节点确认时不能显示全量成功")
	}
	rel = do(t, "POST", ts.URL+"/api/releases/"+relID+"/ack",
		map[string]any{"node": "node-2", "digest": v["digest"]}, http.StatusOK)
	if rel["status"] != StatusSuccess {
		t.Fatal("全部节点确认后应为 success")
	}
}

func TestInvalidRuleRejected(t *testing.T) {
	ts := newTestServer(t)
	defer ts.Close()
	do(t, "PUT", ts.URL+"/api/packages/waf/versions/v1.0.0",
		map[string]any{"files": map[string]string{
			"bad.json": `{"id":"x","pattern":"(unclosed"}`,
		}}, http.StatusBadRequest)
	do(t, "PUT", ts.URL+"/api/packages/waf/versions/1.0",
		map[string]any{"files": map[string]string{
			"ok.json": rule("r1", "abc"),
		}}, http.StatusBadRequest)
}
