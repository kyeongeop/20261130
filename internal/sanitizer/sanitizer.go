// Package sanitizer streams log lines through a rule set and emits summaries only.
package sanitizer

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"io"

	"logsanitizer/internal/rules"
)

// Summary captures non-sensitive statistics about a processing run.
type Summary struct {
	LineCount      int    `json:"line_count"`
	ProcessedCount int    `json:"processed_count"`
	SkippedCount   int    `json:"skipped_count"`
	ReplacedCount  int    `json:"replaced_count"`
	OutputHash     string `json:"output_hash"`
}

// Stream reads lines from in, applies set, writes sanitized lines to out and
// returns a summary. Line contents never leave the function except via out.
func Stream(in io.Reader, out io.Writer, set *rules.Set) (Summary, error) {
	reader := bufio.NewReader(in)
	writer := bufio.NewWriter(out)
	outputDigest := sha256.New()

	var summary Summary
	for {
		line, err := reader.ReadString('\n')
		hadContent := len(line) > 0
		// ReadString keeps the trailing newline; strip it for classification.
		trimmed := line
		if len(trimmed) > 0 && trimmed[len(trimmed)-1] == '\n' {
			trimmed = trimmed[:len(trimmed)-1]
		}
		if hadContent {
			summary.LineCount++
			if set.ShouldSkip(trimmed) {
				summary.SkippedCount++
			} else {
				sanitized := set.Apply(trimmed)
				if sanitized != trimmed {
					summary.ReplacedCount++
				}
				summary.ProcessedCount++
				if _, writeErr := writer.WriteString(sanitized + "\n"); writeErr != nil {
					return summary, writeErr
				}
				outputDigest.Write([]byte(sanitized + "\n"))
			}
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return summary, err
		}
	}
	if err := writer.Flush(); err != nil {
		return summary, err
	}
	summary.OutputHash = hex.EncodeToString(outputDigest.Sum(nil))
	return summary, nil
}
