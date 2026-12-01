package logmask

import (
	"bufio"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProcessStreamContinuesAfterBadRecord(t *testing.T) {
	input := strings.NewReader(
		"{\"email\":\"a@example.com\"}\n" +
			"this is not json\n" +
			"\n" +
			"{\"phone\":\"13800138000\"}\n",
	)
	var output bytes.Buffer
	var badRecords []BadLine

	result, err := ProcessStream(input, &output, NewDefaultMasker(), func(bad BadLine) {
		badRecords = append(badRecords, bad)
	})
	if err != nil {
		t.Fatalf("ProcessStream() error = %v", err)
	}

	wantOutput := "{\"email\":\"[REDACTED_EMAIL]\"}\n\n{\"phone\":\"[REDACTED_PHONE]\"}\n"
	if output.String() != wantOutput {
		t.Fatalf("ProcessStream() output = %q, want %q", output.String(), wantOutput)
	}
	wantStats := Stats{Lines: 4, Processed: 2, Failed: 1, Skipped: 1}
	if result.Stats != wantStats {
		t.Fatalf("ProcessStream() stats = %+v, want %+v", result.Stats, wantStats)
	}
	if len(badRecords) != 1 {
		t.Fatalf("bad record count = %d, want 1", len(badRecords))
	}
	if badRecords[0].Line != 2 || badRecords[0].Raw != "this is not json" {
		t.Fatalf("bad record = %+v", badRecords[0])
	}
}

func TestProcessBatchPreservesBadLinesAndNumbers(t *testing.T) {
	input := strings.NewReader(
		"{\"email\":\"a@example.com\"}\n" +
			"this is not json\n" +
			"\n" +
			"{\"phone\":\"13800138000\"}",
	)
	var output bytes.Buffer

	result, err := ProcessBatch(input, &output, NewDefaultMasker())
	if err != nil {
		t.Fatalf("ProcessBatch() error = %v", err)
	}

	wantOutput := "{\"email\":\"[REDACTED_EMAIL]\"}\n" +
		"this is not json\n" +
		"\n" +
		"{\"phone\":\"[REDACTED_PHONE]\"}"
	if output.String() != wantOutput {
		t.Fatalf("ProcessBatch() output = %q, want %q", output.String(), wantOutput)
	}
	wantStats := Stats{Lines: 4, Processed: 2, Failed: 1, Skipped: 1}
	if result.Stats != wantStats {
		t.Fatalf("ProcessBatch() stats = %+v, want %+v", result.Stats, wantStats)
	}
	if len(result.BadLines) != 1 {
		t.Fatalf("bad line count = %d, want 1", len(result.BadLines))
	}
	if result.BadLines[0].Line != 2 || result.BadLines[0].Raw != "this is not json" {
		t.Fatalf("bad line = %+v", result.BadLines[0])
	}
}

func TestModesUseSameMaskerRules(t *testing.T) {
	masker, err := NewMasker(RuleSet{
		Fields: []FieldRule{{Name: "access_code", Category: "ACCESS_CODE"}},
	})
	if err != nil {
		t.Fatalf("NewMasker() error = %v", err)
	}
	input := `{"access_code":"open-sesame"}` + "\n"

	var streamOutput bytes.Buffer
	if _, err := ProcessStream(strings.NewReader(input), &streamOutput, masker, nil); err != nil {
		t.Fatalf("ProcessStream() error = %v", err)
	}
	var batchOutput bytes.Buffer
	if _, err := ProcessBatch(strings.NewReader(input), &batchOutput, masker); err != nil {
		t.Fatalf("ProcessBatch() error = %v", err)
	}

	want := `{"access_code":"[REDACTED_ACCESS_CODE]"}` + "\n"
	if streamOutput.String() != want {
		t.Fatalf("stream output = %q, want %q", streamOutput.String(), want)
	}
	if batchOutput.String() != want {
		t.Fatalf("batch output = %q, want %q", batchOutput.String(), want)
	}
}

func TestProcessStreamHandlesOversizedLineAndContinues(t *testing.T) {
	large := strings.Repeat("x", 128*1024)
	input := strings.NewReader(
		`{"message":"` + large + `"}` + "\n" +
			"bad\n" +
			`{"email":"a@example.com"}` + "\n",
	)
	var output bytes.Buffer
	result, err := ProcessStream(input, &output, NewDefaultMasker(), nil)
	if err != nil {
		t.Fatalf("ProcessStream() error = %v", err)
	}
	if result.Processed != 2 || result.Failed != 1 {
		t.Fatalf("ProcessStream() stats = %+v", result.Stats)
	}
	if !strings.HasSuffix(output.String(), `{"email":"[REDACTED_EMAIL]"}`+"\n") {
		t.Fatalf("stream did not continue after oversized line")
	}
}

func TestProcessStreamFlushesLiveRecordsAndContinues(t *testing.T) {
	inputReader, inputWriter := io.Pipe()
	outputReader, outputWriter := io.Pipe()
	badRecords := make(chan BadLine, 1)
	done := make(chan error, 1)

	go func() {
		_, err := ProcessStream(inputReader, outputWriter, NewDefaultMasker(), func(bad BadLine) {
			badRecords <- bad
		})
		_ = outputWriter.Close()
		done <- err
	}()

	reader := bufio.NewReader(outputReader)
	writePipe := func(line string) {
		t.Helper()
		if _, err := io.WriteString(inputWriter, line); err != nil {
			t.Fatalf("write input: %v", err)
		}
	}
	readLine := func() string {
		t.Helper()
		result := make(chan string, 1)
		errors := make(chan error, 1)
		go func() {
			line, err := reader.ReadString('\n')
			if err != nil {
				errors <- err
				return
			}
			result <- line
		}()
		select {
		case line := <-result:
			return line
		case err := <-errors:
			t.Fatalf("read output: %v", err)
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for a flushed stream record")
		}
		return ""
	}

	writePipe("{\"email\":\"a@example.com\"}\n")
	if line := readLine(); line != "{\"email\":\"[REDACTED_EMAIL]\"}\n" {
		t.Fatalf("first output = %q", line)
	}

	writePipe("bad\n")
	select {
	case bad := <-badRecords:
		if bad.Line != 2 || bad.Raw != "bad" {
			t.Fatalf("bad record = %+v", bad)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for bad-record callback")
	}

	writePipe("{\"phone\":\"13800138000\"}\n")
	if line := readLine(); line != "{\"phone\":\"[REDACTED_PHONE]\"}\n" {
		t.Fatalf("output after bad record = %q", line)
	}

	_ = inputWriter.Close()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("ProcessStream() error = %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("ProcessStream() did not finish")
	}
}

func TestProcessBatchFiles(t *testing.T) {
	directory := t.TempDir()
	inputPath := filepath.Join(directory, "input.log")
	outputPath := filepath.Join(directory, "output.log")
	if err := os.WriteFile(inputPath, []byte("{\"message\":\"ok\"}\nbad\n{\"email\":\"a@example.com\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	result, err := ProcessBatchFiles(inputPath, outputPath, NewDefaultMasker())
	if err != nil {
		t.Fatalf("ProcessBatchFiles() error = %v", err)
	}
	if len(result.BadLines) != 1 || result.BadLines[0].Line != 2 {
		t.Fatalf("bad lines = %+v", result.BadLines)
	}
	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	want := "{\"message\":\"ok\"}\nbad\n{\"email\":\"[REDACTED_EMAIL]\"}\n"
	if string(output) != want {
		t.Fatalf("output = %q, want %q", output, want)
	}
}

func TestProcessBatchFilesRejectsSamePath(t *testing.T) {
	path := filepath.Join(t.TempDir(), "input.log")
	if err := os.WriteFile(path, []byte("ok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ProcessBatchFiles(path, path, NewDefaultMasker()); err == nil {
		t.Fatal("ProcessBatchFiles() unexpectedly accepted identical paths")
	}
}
