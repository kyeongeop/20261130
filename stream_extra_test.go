package logmask

import (
	"os"
	"testing"
)

func TestChunkReaderSkipsUTF8BOM(t *testing.T) {
	content := append([]byte{0xEF, 0xBB, 0xBF}, []byte("alpha\nbeta\n")...)
	path := writeTemp(t, "bom.log", content)
	file := openFile(t, path)
	defer file.Close()

	reader := newChunkReader(file, 4, 32)
	line, offset, _, err := reader.nextLine()
	if err != nil || string(line) != "alpha" || offset != 0 {
		t.Fatalf("first line after BOM: %q offset=%d err=%v", line, offset, err)
	}
	line, _, _, err = reader.nextLine()
	if err != nil || string(line) != "beta" {
		t.Fatalf("second line: %q err=%v", line, err)
	}
}

func TestProcessFileEmptyInput(t *testing.T) {
	input := writeTemp(t, "empty.log", nil)
	output := t.TempDir() + string(os.PathSeparator) + "out.log"

	report, err := ProcessFile(input, output, Config{MaskText: true})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}
	if report.LinesProcessed != 0 || report.LinesSkipped != 0 || report.Limited {
		t.Fatalf("unexpected report for empty input: %+v", report)
	}
	info, err := os.Stat(output)
	if err != nil {
		t.Fatalf("output not created: %v", err)
	}
	if info.Size() != 0 {
		t.Fatalf("output size got %d want 0", info.Size())
	}
}

func TestProcessFileLargeStreamBoundedMemory(t *testing.T) {
	dir := t.TempDir()
	input := dir + string(os.PathSeparator) + "big.log"
	output := dir + string(os.PathSeparator) + "out.log"

	// 2000 lines, each 256 bytes, processed with tiny buffers to force many
	// refills and retained-tail compactions.
	fd, err := os.OpenFile(input, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	const lineCount = 2000
	line := make([]byte, 255)
	for i := range line {
		line[i] = 'x'
	}
	for i := 0; i < lineCount; i++ {
		if _, err := fd.Write(append(line, '\n')); err != nil {
			t.Fatal(err)
		}
	}
	fd.Close()

	report, err := ProcessFile(input, output, Config{
		ChunkSize: 16, MaxLineBytes: 512, MaxTotalBytes: 1 << 30, MaskText: true,
	})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}
	if report.LinesProcessed != lineCount || report.LinesSkipped != 0 {
		t.Fatalf("counts wrong: %+v", report)
	}

	got, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != lineCount*256 {
		t.Fatalf("output size got %d want %d", len(got), lineCount*256)
	}
}

func TestLoadConfigAppliesDefaults(t *testing.T) {
	path := writeTemp(t, "cfg.json", []byte(`{"mask_text":true}`))
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig: %v", err)
	}
	if cfg.ChunkSize != DefaultChunkSize || cfg.MaxLineBytes != DefaultMaxLine ||
		cfg.MaxTotalBytes != DefaultMaxTotal || !cfg.MaskText || cfg.MaskJSON {
		t.Fatalf("defaults not applied: %+v", cfg)
	}
}

func TestProcessFileOverlongLastLineWithoutNewline(t *testing.T) {
	input := writeTemp(t, "tail.log", []byte("ok\n0123456789"))
	output := t.TempDir() + string(os.PathSeparator) + "out.log"

	report, err := ProcessFile(input, output, Config{
		ChunkSize: 3, MaxLineBytes: 4, MaxTotalBytes: 1 << 20, MaskText: true,
	})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}
	if report.LinesSkipped != 1 || report.LinesProcessed != 1 {
		t.Fatalf("counts wrong: %+v", report)
	}
	rec := report.Skipped[0]
	if rec.Reason != ReasonLineTooLong || rec.Offset != 3 || rec.Length != 10 {
		t.Fatalf("skip record wrong: %+v", rec)
	}
	got, _ := os.ReadFile(output)
	if string(got) != "ok\n" {
		t.Fatalf("output got %q", got)
	}
}

func TestChunkReaderOverlongSpanningManyChunks(t *testing.T) {
	// 100-byte line read through a 7-byte buffer with a 10-byte limit must
	// be reported exactly once, bounded, and followed by a healthy next line.
	long := make([]byte, 100)
	for i := range long {
		long[i] = byte('a' + (i % 26))
	}
	content := append(append([]byte("head\n"), long...), []byte("\ntail\n")...)
	path := writeTemp(t, "spanning.log", content)
	file := openFile(t, path)
	defer file.Close()

	reader := newChunkReader(file, 7, 10)

	line, offset, tooLong, err := reader.nextLine()
	if err != nil || tooLong || string(line) != "head" || offset != 0 {
		t.Fatalf("head line: %q off=%d tl=%v err=%v", line, offset, tooLong, err)
	}

	line, offset, tooLong, err = reader.nextLine()
	if err != nil {
		t.Fatalf("long line err: %v", err)
	}
	if !tooLong {
		t.Fatalf("long line must be flagged tooLong, got %q", line)
	}
	if len(line) != 10 {
		t.Fatalf("truncated line length got %d want 10", len(line))
	}
	if offset != 5 {
		t.Fatalf("long line offset got %d want 5", offset)
	}

	line, offset, tooLong, err = reader.nextLine()
	if err != nil || tooLong || string(line) != "tail" || offset != 106 {
		t.Fatalf("tail line: %q off=%d tl=%v err=%v", line, offset, tooLong, err)
	}

	if _, _, _, err := reader.nextLine(); !isEOF(err) {
		t.Fatalf("got %v want EOF", err)
	}
}

func TestProcessFileThroughputOnFirstLineBoundary(t *testing.T) {
	content := []byte("aaaa\nbbbb\n")
	input := writeTemp(t, "first.log", content)
	output := t.TempDir() + string(os.PathSeparator) + "out.log"

	report, err := ProcessFile(input, output, Config{
		ChunkSize: 2, MaxLineBytes: 32, MaxTotalBytes: 5, MaskText: true,
	})
	if err != nil {
		t.Fatalf("ProcessFile: %v", err)
	}
	if !report.Limited || len(report.Skipped) != 1 {
		t.Fatalf("expected one throughput skip: %+v", report)
	}
	rec := report.Skipped[0]
	if rec.Reason != ReasonThroughput || rec.Offset != 5 || rec.Length != 5 {
		t.Fatalf("throughput record wrong: %+v", rec)
	}
}

func TestProcessFileMissingInputFailsCleanly(t *testing.T) {
	output := t.TempDir() + string(os.PathSeparator) + "out.log"
	if _, err := ProcessFile(t.TempDir()+string(os.PathSeparator)+"nope.log", output, Config{}); err == nil {
		t.Fatalf("expected error for missing input")
	}
	if _, err := os.Stat(output); !os.IsNotExist(err) {
		t.Fatalf("output must not be created on input failure, stat err=%v", err)
	}
}
