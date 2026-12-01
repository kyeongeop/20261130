// Package service orchestrates a desensitization job and its audit trail.
package service

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"time"

	"logsanitizer/internal/audit"
	"logsanitizer/internal/rules"
	"logsanitizer/internal/sanitizer"
)

// Options parameterizes a single processing job.
type Options struct {
	RulePath   string
	InputPath  string
	OutputPath string
	AuditDir   string
	Operator   string
	JobID      string
	Now        func() time.Time
}

// Run executes one job: load rules, stream the input, write sanitized
// output and append a summary-only audit record.
func Run(opts Options) (audit.Record, error) {
	if opts.Operator == "" {
		return audit.Record{}, fmt.Errorf("operator is required")
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}

	set, err := rules.Load(opts.RulePath)
	if err != nil {
		return audit.Record{}, err
	}
	input, inputInfo, err := openInput(opts.InputPath)
	if err != nil {
		return audit.Record{}, err
	}
	defer input.Close()

	output, err := os.OpenFile(opts.OutputPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return audit.Record{}, fmt.Errorf("open output %q: %w", opts.OutputPath, err)
	}
	summary, streamErr := sanitizer.Stream(input, output, set)
	if closeErr := output.Close(); streamErr == nil && closeErr != nil {
		streamErr = closeErr
	}
	if streamErr != nil {
		return audit.Record{}, streamErr
	}

	inputHash, err := hashFile(opts.InputPath)
	if err != nil {
		return audit.Record{}, err
	}
	outputHash, err := hashFile(opts.OutputPath)
	if err != nil {
		return audit.Record{}, err
	}

	record := audit.Record{
		JobID:     opts.JobID,
		Timestamp: now().UTC().Format(time.RFC3339),
		Operator:  opts.Operator,
		Rule: audit.RuleSummary{
			Version:    set.Version,
			RuleIDs:    set.RuleIDs(),
			SourceHash: set.SourceHash(),
		},
		Input: audit.InputSource{
			Path: opts.InputPath, Bytes: inputInfo.Size(), Hash: inputHash,
		},
		Output: audit.OutputSummary{
			Path:           opts.OutputPath,
			Hash:           outputHash,
			LineCount:      summary.LineCount,
			ProcessedCount: summary.ProcessedCount,
			SkippedCount:   summary.SkippedCount,
			ReplacedCount:  summary.ReplacedCount,
		},
	}

	logger, err := audit.Open(opts.AuditDir)
	if err != nil {
		return record, err
	}
	defer logger.Close()
	sealed, err := logger.Append(record)
	if err != nil {
		return record, err
	}
	return sealed, nil
}

func openInput(path string) (*os.File, os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, nil, fmt.Errorf("stat input %q: %w", path, err)
	}
	if info.IsDir() {
		return nil, nil, fmt.Errorf("input %q is a directory", path)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, fmt.Errorf("open input %q: %w", path, err)
	}
	return file, info, nil
}

func hashFile(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}
