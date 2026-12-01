package logmask

import (
	"encoding/json"
	"os"
	"testing"
)

func writeTemp(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := t.TempDir() + string(os.PathSeparator) + name
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatalf("write temp file: %v", err)
	}
	return path
}

func openFile(t *testing.T, path string) *os.File {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	return file
}

func TestProcessFileBasicMasking(t *testing.T) {
	input := writeTemp(t, "in.log", []byte(
		`{"user":"a","password":"p1"}`+"\n"+
			"call 13812345678 now\n"+
			"plain line without secrets\n",
	))
	output := t.TempDir() + string(os.PathSeparator) + "out.log"

	report, err := ProcessFile(input, output, Config{ChunkSize: 8, MaxLineBytes: 64, MaskJSON: true, MaskText: true})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}

	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("read output: %v", err)
	}
	text := string(got)
	assertContains(t, text, `"password":"******"`)
	assertContains(t, text, "138****5678")
	assertContains(t, text, "plain line without secrets")
	assertNotContains(t, text, "p1")

	if report.LinesProcessed != 3 || report.LinesSkipped != 0 || report.Limited {
		t.Fatalf("unexpected report: %+v", report)
	}
}

func TestProcessFileSkipsOverlongLineWithOffset(t *testing.T) {
	content := []byte("ok\n0123456789\nend\n")
	input := writeTemp(t, "long.log", content)
	output := t.TempDir() + string(os.PathSeparator) + "out.log"

	report, err := ProcessFile(input, output, Config{
		ChunkSize: 3, MaxLineBytes: 4, MaxTotalBytes: 1 << 20, MaskText: true,
	})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}
	if report.LinesSkipped != 1 || report.LinesProcessed != 2 {
		t.Fatalf("line counts wrong: %+v", report)
	}
	if len(report.Skipped) != 1 {
		t.Fatalf("skipped records: %+v", report.Skipped)
	}
	rec := report.Skipped[0]
	if rec.Reason != ReasonLineTooLong || rec.Offset != 3 || rec.Length != 11 {
		t.Fatalf("skip record wrong: %+v", rec)
	}

	got, _ := os.ReadFile(output)
	if string(got) != "ok\nend\n" {
		t.Fatalf("output got %q want ok\\nend\\n", got)
	}

	// The recorded region must point exactly at the skipped source bytes.
	raw, _ := os.ReadFile(input)
	if string(raw[rec.Offset:rec.Offset+rec.Length]) != "0123456789\n" {
		t.Fatalf("recorded position does not match source")
	}
}

func TestProcessFileThroughputLimitStopsAndRecordsRemainder(t *testing.T) {
	content := []byte("aaaa\nbbbb\ncccc\ndddd\n")
	input := writeTemp(t, "cap.log", content)
	output := t.TempDir() + string(os.PathSeparator) + "out.log"

	report, err := ProcessFile(input, output, Config{
		ChunkSize: 4, MaxLineBytes: 32, MaxTotalBytes: 10, MaskText: true,
	})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}
	if !report.Limited {
		t.Fatalf("expected limited report: %+v", report)
	}
	var throughput *SkipRecord
	for i := range report.Skipped {
		if report.Skipped[i].Reason == ReasonThroughput {
			throughput = &report.Skipped[i]
		}
	}
	if throughput == nil {
		t.Fatalf("missing throughput skip: %+v", report.Skipped)
	}
	if throughput.Offset != 10 || throughput.Length != int64(len(content))-10 {
		t.Fatalf("remainder record wrong: %+v", throughput)
	}

	got, _ := os.ReadFile(output)
	if string(got) != "aaaa\nbbbb\n" {
		t.Fatalf("output got %q", got)
	}
}

func TestProcessFileFailureKeepsPreviousOutput(t *testing.T) {
	dir := t.TempDir()
	input := dir + string(os.PathSeparator) + "in.log"
	output := dir + string(os.PathSeparator) + "out.log"
	if err := os.WriteFile(input, []byte("a\nb\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	original := []byte("PREVIOUS COMPLETE RESULT")
	if err := os.WriteFile(output, original, 0o600); err != nil {
		t.Fatal(err)
	}

	// Pointing the output at a directory makes the temp-file creation fail.
	_, err := ProcessFile(input, dir, Config{MaskText: true})
	if err == nil {
		t.Fatalf("expected failure when output path is a directory")
	}

	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatalf("previous output vanished: %v", err)
	}
	if string(got) != string(original) {
		t.Fatalf("previous output overwritten: %q", got)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if len(entry.Name()) > 0 && entry.Name()[0] == '.' {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
}

func TestReportWrittenAtomically(t *testing.T) {
	input := writeTemp(t, "r.log", []byte("a\n13812345678\n"))
	output := t.TempDir() + string(os.PathSeparator) + "out.log"
	reportPath := t.TempDir() + string(os.PathSeparator) + "report.json"

	report, err := ProcessFile(input, output, Config{
		ChunkSize: 3, MaxLineBytes: 64, MaskText: true, ReportPath: reportPath,
	})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}

	raw, err := os.ReadFile(reportPath)
	if err != nil {
		t.Fatalf("report missing: %v", err)
	}
	var decoded Report
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("report is not valid JSON: %v", err)
	}
	if decoded.LinesProcessed != report.LinesProcessed ||
		decoded.BytesWritten != report.BytesWritten ||
		decoded.BytesRead != report.BytesRead {
		t.Fatalf("decoded report %+v differs from returned %+v", decoded, report)
	}
}
