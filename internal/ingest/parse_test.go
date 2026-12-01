package ingest

import (
	"strings"
	"testing"

	"secretrotation/internal/model"
)

func TestParseConfigClassifiesAccessModes(t *testing.T) {
	_, evidence, err := ParseConfig([]byte(`{
	  "origin":"cfg","observed_at":"2026-11-30T10:00:00Z",
	  "entries":[
	    {"service":"a","secret":"k","access":"read"},
	    {"service":"b","secret":"k","access":"cache","cache_ttl_seconds":60},
	    {"service":"c","secret":"k","access":"derive","derive":{"info":"i","child_secret":"c2"}}
	  ]}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if evidence[0].Usage != model.UsageDirect {
		t.Fatalf("entry 0 usage = %s", evidence[0].Usage)
	}
	if evidence[1].Usage != model.UsageCache || evidence[1].Cache.TTLSeconds != 60 {
		t.Fatalf("entry 1 = %+v", evidence[1])
	}
	if evidence[2].Usage != model.UsageDerived ||
		evidence[2].Derivation == nil || evidence[2].Derivation.ChildSecret != "c2" ||
		evidence[2].Derivation.Fingerprint == "" {
		t.Fatalf("entry 2 derivation = %+v", evidence[2].Derivation)
	}
}

func TestParseRuntimeMarksUnknown(t *testing.T) {
	_, evidence, err := ParseRuntime([]byte(
		`{"service":"x","action":"secret_read","secret":"k"}` + "\n" +
			`{"service":"y","action":"mystery","secret":"k"}` + "\n" +
			`{"service":"z","action":"unknown_dependency"}` + "\n"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if evidence[0].Usage != model.UsageDirect {
		t.Fatalf("runtime direct = %s", evidence[0].Usage)
	}
	if evidence[1].Usage != "" || !strings.Contains(evidence[1].Note, "missing") {
		t.Fatalf("mystery action must be unknown: %+v", evidence[1])
	}
	if evidence[2].Secret != "" || evidence[2].Usage != "" {
		t.Fatalf("unknown dependency record: %+v", evidence[2])
	}
}

func TestParseDeploymentVolumesAndEnv(t *testing.T) {
	_, evidence, err := ParseDeployment([]byte(`{
	  "origin":"k8s","observed_at":"2026-11-30T10:00:00Z",
	  "services":[
	    {"service":"svc",
	     "env_secrets":[{"secret":"k1","env":"K1"}],
	     "volume_secrets":[{"secret":"k2","path":"/etc/k2"}]}
	  ]}`))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if len(evidence) != 2 {
		t.Fatalf("evidence count = %d, want 2", len(evidence))
	}
	for _, ev := range evidence {
		if ev.Source != model.SourceDeployment || ev.Usage != model.UsageDirect {
			t.Fatalf("deployment evidence = %+v", ev)
		}
	}
}

func TestParseRuntimeRejectsMalformedLine(t *testing.T) {
	if _, _, err := ParseRuntime([]byte("{not json}\n")); err == nil {
		t.Fatal("expected error for malformed JSONL line")
	}
}
