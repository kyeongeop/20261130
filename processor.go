package logmask

import (
	"bufio"
	"bytes"
	"errors"
	"io"
)

// Stats summarizes a completed processing run.
type Stats struct {
	Lines     int
	Processed int
	Failed    int
	Skipped   int
}

// BadLine preserves a record that could not be parsed or redacted. Line is
// the original 1-based physical line number in the input.
type BadLine struct {
	Line   int    `json:"line"`
	Raw    string `json:"raw"`
	Reason string `json:"reason"`
}

// StreamResult summarizes a streaming run. Bad records are deliberately not
// retained because a stream can stay open indefinitely; use the error handler
// passed to ProcessStream for per-record observability.
type StreamResult struct {
	Stats
}

// BatchResult summarizes a batch run and retains every bad record.
type BatchResult struct {
	Stats
	BadLines []BadLine
}

// ErrorHandler receives a bad streaming record. A nil handler is allowed.
type ErrorHandler func(BadLine)

type lineRecord struct {
	number  int
	content []byte
	ending  []byte
}

// readLines reads complete physical lines without Scanner's token-size limit.
// In particular, an oversized record does not tear down a live connection.
func readLines(input io.Reader, handle func(lineRecord) error) error {
	reader := bufio.NewReaderSize(input, 64*1024)
	lineNumber := 0
	for {
		data, readErr := reader.ReadBytes('\n')
		if len(data) > 0 {
			lineNumber++
			content, ending := splitLineEnding(data)
			if err := handle(lineRecord{
				number:  lineNumber,
				content: content,
				ending:  ending,
			}); err != nil {
				return err
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				return nil
			}
			return readErr
		}
	}
}

func splitLineEnding(line []byte) ([]byte, []byte) {
	if len(line) > 0 && line[len(line)-1] == '\n' {
		if len(line) > 1 && line[len(line)-2] == '\r' {
			return line[:len(line)-2], line[len(line)-2:]
		}
		return line[:len(line)-1], line[len(line)-1:]
	}
	return line, nil
}

func writeAll(writer io.Writer, data []byte) error {
	for len(data) > 0 {
		written, err := writer.Write(data)
		if err != nil {
			return err
		}
		if written == 0 {
			return io.ErrShortWrite
		}
		data = data[written:]
	}
	return nil
}

func isBlank(content []byte) bool {
	return len(bytes.TrimSpace(content)) == 0
}
