package evaluation

import "testing"

func TestAppendHistoryBindsRuleVersion(t *testing.T) {
	path := t.TempDir() + "/evaluations.jsonl"

	first := Report{
		RuleVersion:    "rules-v1",
		RuleDigest:     "digest-v1",
		CaseSetVersion: "cases-v1",
		CaseSetDigest:  "cases-digest-v1",
		Summary: Summary{
			Total:           2,
			Hits:            1,
			FalseRedactions: 1,
			Failed:          1,
			ByCategory:      map[string]Tally{},
		},
		Cases: []CaseResult{
			{ID: "hit", Outcome: OutcomeHit},
			{ID: "false", Outcome: OutcomeFalseRedaction},
		},
	}
	record, err := AppendHistory(path, RecordReport(first))
	if err != nil {
		t.Fatalf("append first: %v", err)
	}
	if record.Run != 1 {
		t.Fatalf("first run = %d, want 1", record.Run)
	}
	if len(record.FailedCaseIDs) != 1 || record.FailedCaseIDs[0] != "false" {
		t.Fatalf("failed cases = %#v", record.FailedCaseIDs)
	}

	second := first
	second.RuleVersion = "rules-v2"
	second.RuleDigest = "digest-v2"
	second.Summary.FalseRedactions = 0
	second.Summary.Failed = 0
	second.Cases = nil
	record, err = AppendHistory(path, RecordReport(second))
	if err != nil {
		t.Fatalf("append second: %v", err)
	}
	if record.Run != 2 {
		t.Fatalf("second run = %d, want 2", record.Run)
	}
	if len(record.FailedCaseIDs) != 0 {
		t.Fatalf("failed cases = %#v, want empty", record.FailedCaseIDs)
	}

	records, err := ReadHistory(path)
	if err != nil {
		t.Fatalf("read history: %v", err)
	}
	if len(records) != 2 {
		t.Fatalf("history length = %d, want 2", len(records))
	}
	if records[0].RuleVersion != "rules-v1" || records[0].RuleDigest != "digest-v1" {
		t.Fatalf("first entry rule binding = %q %q", records[0].RuleVersion, records[0].RuleDigest)
	}
	if records[1].RuleVersion != "rules-v2" || records[1].RuleDigest != "digest-v2" {
		t.Fatalf("second entry rule binding = %q %q", records[1].RuleVersion, records[1].RuleDigest)
	}
}

func TestReadHistoryMissingFile(t *testing.T) {
	records, err := ReadHistory(t.TempDir() + "/missing.jsonl")
	if err != nil {
		t.Fatalf("missing history returned error: %v", err)
	}
	if len(records) != 0 {
		t.Fatalf("records = %d, want 0", len(records))
	}
}

func TestDigestChangesWithRuleVersion(t *testing.T) {
	first := Digest(evaluationRules())
	rules := evaluationRules()
	rules.Version = "rules-v2"
	second := Digest(rules)

	if first == "" || second == "" {
		t.Fatal("empty digest")
	}
	if first == second {
		t.Fatal("digest did not change with rule version")
	}
}
