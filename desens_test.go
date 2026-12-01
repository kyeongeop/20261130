package desens

import (
	"encoding/json"
	"os"
	"testing"
)

// fakeClock 返回递进的固定时间戳，便于断言生效时间被记录。
type fakeClock struct {
	ticks []string
	i     int
}

func (c *fakeClock) now() string {
	t := c.ticks[c.i]
	if c.i < len(c.ticks)-1 {
		c.i++
	}
	return t
}

func setupService(t *testing.T) (*Service, *Store, *fakeClock) {
	t.Helper()
	dir := t.TempDir()
	store := NewStore(dir)
	clock := &fakeClock{ticks: []string{
		"2026-12-01T10:00:00+08:00",
		"2026-12-01T11:00:00+08:00",
		"2026-12-01T12:00:00+08:00",
	}}
	svc := NewService(store, clock.now)

	v1 := RuleSet{Version: "v1", Rules: []MaskRule{
		{Field: "phone", Mode: ModeMask},
		{Field: "id_card", Mode: ModeKeepLast4},
	}}
	v2 := RuleSet{Version: "v2", Rules: []MaskRule{
		{Field: "phone", Mode: ModeMask},
		{Field: "trace_id", Mode: ModeDrop}, // 误删关键诊断字段的规则
	}}
	if err := store.SaveRuleSet(v1); err != nil {
		t.Fatal(err)
	}
	if err := store.SaveRuleSet(v2); err != nil {
		t.Fatal(err)
	}
	return svc, store, clock
}

func writeLogFile(t *testing.T, dir, name string, lines []string) string {
	t.Helper()
	path := dir + "/" + name
	content := ""
	for _, l := range lines {
		content += l + "\n"
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func readJSONLines(t *testing.T, path string) []map[string]interface{} {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]interface{}
	start := 0
	for i := 0; i <= len(data); i++ {
		if i == len(data) || data[i] == '\n' {
			if i > start {
				var rec map[string]interface{}
				if err := json.Unmarshal(data[start:i], &rec); err != nil {
					t.Fatal(err)
				}
				out = append(out, rec)
			}
			start = i + 1
		}
	}
	return out
}

func TestMaskValue(t *testing.T) {
	if got := maskValue(ModeMask, "13800001234"); got != "***" {
		t.Fatalf("mask = %q", got)
	}
	if got := maskValue(ModeKeepLast4, "6222021234567890"); got != "************7890" {
		t.Fatalf("keep_last4 = %q", got)
	}
	if got := maskValue(ModeKeepLast4, "123"); got != "123" {
		t.Fatalf("short keep_last4 = %q", got)
	}
}

func TestActivateRecordsAudit(t *testing.T) {
	svc, store, _ := setupService(t)
	if err := svc.Activate("v1", "alice"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Activate("v2", "bob"); err != nil {
		t.Fatal(err)
	}
	if svc.ActiveVersion() != "v2" {
		t.Fatalf("active = %q", svc.ActiveVersion())
	}
	entries, err := store.ListAudit()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("audit entries = %d", len(entries))
	}
	if entries[0].Time != "2026-12-01T10:00:00+08:00" || entries[0].Operator != "alice" {
		t.Fatalf("first entry = %+v", entries[0])
	}
	if entries[1].Time != "2026-12-01T11:00:00+08:00" || entries[1].Operator != "bob" ||
		entries[1].PrevVersion != "v1" {
		t.Fatalf("second entry = %+v", entries[1])
	}
}

func TestActivateUnknownVersionFails(t *testing.T) {
	svc, _, _ := setupService(t)
	if err := svc.Activate("v9", "alice"); err == nil {
		t.Fatal("expected error for unknown version")
	}
}
