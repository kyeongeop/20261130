package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"logmask"
)

func TestRunStreamReportsBadLineAndContinues(t *testing.T) {
	input := "{\"email\":\"a@example.com\"}\n" +
		"not json\n" +
		"{\"phone\":\"13800138000\"}\n"
	var stdout bytes.Buffer
	var stderr bytes.Buffer

	err := run([]string{"-quiet"}, strings.NewReader(input), &stdout, &stderr)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}

	wantOutput := "{\"email\":\"[REDACTED_EMAIL]\"}\n{\"phone\":\"[REDACTED_PHONE]\"}\n"
	if stdout.String() != wantOutput {
		t.Fatalf("stdout = %q, want %q", stdout.String(), wantOutput)
	}
	var bad logmask.BadLine
	if err := json.Unmarshal(bytes.TrimSpace(stderr.Bytes()), &bad); err != nil {
		t.Fatalf("decode bad record: %v; output=%q", err, stderr.String())
	}
	if bad.Line != 2 || bad.Raw != "not json" {
		t.Fatalf("bad record = %+v", bad)
	}
}

func TestRunBatchWritesPreservedLinesAndBadReport(t *testing.T) {
	directory := t.TempDir()
	inputPath := filepath.Join(directory, "input.log")
	outputPath := filepath.Join(directory, "output.log")
	badPath := filepath.Join(directory, "bad.jsonl")
	if err := os.WriteFile(inputPath, []byte(
		"{\"email\":\"a@example.com\"}\n"+
			"not json\n"+
			"{\"phone\":\"13800138000\"}\n",
	), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run(
		[]string{"-batch", inputPath, "-output", outputPath, "-bad", badPath, "-quiet"},
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("unexpected console output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}

	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	wantOutput := "{\"email\":\"[REDACTED_EMAIL]\"}\nnot json\n{\"phone\":\"[REDACTED_PHONE]\"}\n"
	if string(output) != wantOutput {
		t.Fatalf("batch output = %q, want %q", output, wantOutput)
	}

	badData, err := os.ReadFile(badPath)
	if err != nil {
		t.Fatal(err)
	}
	var bad logmask.BadLine
	if err := json.Unmarshal(bytes.TrimSpace(badData), &bad); err != nil {
		t.Fatalf("decode bad record: %v", err)
	}
	if bad.Line != 2 || bad.Raw != "not json" {
		t.Fatalf("bad record = %+v", bad)
	}
}

func TestRunStreamWritesOutputFile(t *testing.T) {
	outputPath := filepath.Join(t.TempDir(), "stream.log")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run(
		[]string{"-output", outputPath, "-quiet"},
		strings.NewReader("{\"token\":\"secret-value\"}\n"),
		&stdout,
		&stderr,
	)
	if err != nil {
		t.Fatalf("run() error = %v", err)
	}
	if stdout.Len() != 0 || stderr.Len() != 0 {
		t.Fatalf("unexpected console output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != "{\"token\":\"[REDACTED_TOKEN]\"}\n" {
		t.Fatalf("stream output = %q", output)
	}
}

func TestRunRejectsBadPathThatOverlapsInput(t *testing.T) {
	inputPath := filepath.Join(t.TempDir(), "input.log")
	if err := os.WriteFile(inputPath, []byte("{\"email\":\"a@example.com\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	err := run(
		[]string{"-batch", inputPath, "-bad", inputPath, "-quiet"},
		strings.NewReader(""),
		&stdout,
		&stderr,
	)
	if err == nil || !strings.Contains(err.Error(), "batch input") {
		t.Fatalf("run() error = %v, want path collision error", err)
	}
	data, readErr := os.ReadFile(inputPath)
	if readErr != nil {
		t.Fatal(readErr)
	}
	if string(data) != "{\"email\":\"a@example.com\"}\n" {
		t.Fatalf("input file was modified: %q", data)
	}
}
