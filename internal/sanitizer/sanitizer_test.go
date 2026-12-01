package sanitizer

import (
	"bytes"
	"strings"
	"testing"

	"logsanitizer/internal/rules"
)

func TestStreamCountsAndRedacts(t *testing.T) {
	set, err := rules.Load("../../testdata/rules/rules_v1.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	in := strings.NewReader(strings.Join([]string{
		"phone=13812345678",
		"# skip me",
		"plain line",
		"",
		"mail a@example.com",
	}, "\n") + "\n")

	var out bytes.Buffer
	summary, err := Stream(in, &out, set)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if summary.LineCount != 5 || summary.ProcessedCount != 3 ||
		summary.SkippedCount != 2 || summary.ReplacedCount != 2 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if len(summary.OutputHash) != 64 {
		t.Fatalf("output hash = %q", summary.OutputHash)
	}
	text := out.String()
	if strings.Contains(text, "13812345678") || strings.Contains(text, "a@example.com") ||
		strings.Contains(text, "# skip me") {
		t.Fatalf("sensitive or skipped content leaked into output: %q", text)
	}
	if !strings.Contains(text, "[PHONE]") || !strings.Contains(text, "[EMAIL]") {
		t.Fatalf("redaction markers missing: %q", text)
	}
}

func TestStreamNoTrailingNewline(t *testing.T) {
	set, err := rules.Load("../../testdata/rules/rules_v1.json")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	var out bytes.Buffer
	summary, err := Stream(strings.NewReader("phone=13812345678"), &out, set)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	if summary.LineCount != 1 || summary.ProcessedCount != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if !strings.HasSuffix(out.String(), "\n") {
		t.Fatal("output line must be newline terminated")
	}
}
