package masking

import (
	"encoding/json"
	"strings"
	"testing"

	"logmasking/internal/policy"
)

func TestMaskLineAppliesTenantRules(t *testing.T) {
	store, err := policy.Load("../../testdata/policies.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	payments, _ := store.Get("team-payments")
	health, _ := store.Get("team-health")

	paymentsLine := `{"phone":"13800138000","email":"alice@example.com","card_number":"6222021234567890123","user":"alice"}`
	out, changed, err := New(payments).MaskLine(paymentsLine)
	if err != nil || !changed {
		t.Fatalf("MaskLine changed=%v err=%v", changed, err)
	}
	record := decode(t, out)
	if record["card_number"] != RedactionMarker {
		t.Fatalf("card_number = %v", record["card_number"])
	}
	if record["phone"] != RedactionMarker+"8000" {
		t.Fatalf("phone = %v", record["phone"])
	}
	email, ok := record["email"].(string)
	if !ok || !strings.HasPrefix(email, "sha256:") {
		t.Fatalf("email = %v", record["email"])
	}
	if record["user"] != "alice" {
		t.Fatalf("untouched field changed: %v", record["user"])
	}

	healthLine := `{"phone":"13911112222","patient_name":"Carol"}`
	out, changed, err = New(health).MaskLine(healthLine)
	if err != nil || !changed {
		t.Fatalf("health MaskLine changed=%v err=%v", changed, err)
	}
	record = decode(t, out)
	if record["phone"] != RedactionMarker {
		t.Fatalf("health phone = %v, want full redaction", record["phone"])
	}
	if record["patient_name"] != RedactionMarker {
		t.Fatalf("patient_name = %v", record["patient_name"])
	}
}

func TestMaskLineSkipsNonJSONAndUnmatched(t *testing.T) {
	store, _ := policy.Load("../../testdata/policies.json")
	payments, _ := store.Get("team-payments")
	masker := New(payments)

	plain := "plain diagnostic line"
	out, changed, err := masker.MaskLine(plain)
	if err != nil || changed || out != plain {
		t.Fatalf("plain line: out=%q changed=%v err=%v", out, changed, err)
	}

	noMatch := `{"event":"logout","user":"alice"}`
	out, changed, err = masker.MaskLine(noMatch)
	if err != nil || changed || out != noMatch {
		t.Fatalf("unmatched line: out=%q changed=%v err=%v", out, changed, err)
	}
}

func TestMaskPartialEdgeCases(t *testing.T) {
	if got := maskPartial("abc", 0); got != RedactionMarker {
		t.Fatalf("keepTail 0 = %q", got)
	}
	if got := maskPartial("abc", 10); got != RedactionMarker {
		t.Fatalf("keepTail > len = %q", got)
	}
	if got := maskPartial("123456", 2); got != RedactionMarker+"56" {
		t.Fatalf("keepTail 2 = %q", got)
	}
}

func TestHashDeterministic(t *testing.T) {
	if hashValue("alice@example.com") != hashValue("alice@example.com") {
		t.Fatal("hash is not deterministic")
	}
	if hashValue("a") == hashValue("b") {
		t.Fatal("hash collides for distinct inputs")
	}
}

func decode(t *testing.T, line string) map[string]any {
	t.Helper()
	var record map[string]any
	if err := json.Unmarshal([]byte(line), &record); err != nil {
		t.Fatalf("decode %q: %v", line, err)
	}
	return record
}
