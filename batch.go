package logmask

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// ProcessBatch redacts newline-delimited JSON records from a historical log.
// Malformed records are written to output unchanged and retained in
// BatchResult.BadLines with their original 1-based physical line number.
// Blank lines also pass through unchanged. A bad record never terminates the
// rest of the batch.
func ProcessBatch(input io.Reader, output io.Writer, masker *Masker) (BatchResult, error) {
	if input == nil {
		return BatchResult{}, errors.New("logmask: nil batch input")
	}
	if output == nil {
		return BatchResult{}, errors.New("logmask: nil batch output")
	}
	if masker == nil {
		masker = NewDefaultMasker()
	}

	writer := bufio.NewWriterSize(output, 256*1024)
	var result BatchResult
	err := readLines(input, func(record lineRecord) error {
		result.Lines++
		if isBlank(record.content) {
			result.Skipped++
			return writeRecord(writer, record.content, record.ending)
		}

		masked, maskErr := masker.MaskLine(record.content)
		if maskErr != nil {
			result.Failed++
			result.BadLines = append(result.BadLines, BadLine{
				Line:   record.number,
				Raw:    string(record.content),
				Reason: maskErr.Error(),
			})
			return writeRecord(writer, record.content, record.ending)
		}

		result.Processed++
		return writeRecord(writer, masked, record.ending)
	})
	if err != nil {
		_ = writer.Flush()
		return result, err
	}
	if err := writer.Flush(); err != nil {
		return result, err
	}
	return result, nil
}

func writeRecord(writer io.Writer, content, ending []byte) error {
	if err := writeAll(writer, content); err != nil {
		return err
	}
	return writeAll(writer, ending)
}

// ProcessBatchFiles applies ProcessBatch to an input file and output file.
// The input and output paths must differ. If processing fails, the returned
// result describes the records handled before the failure.
func ProcessBatchFiles(inputPath, outputPath string, masker *Masker) (BatchResult, error) {
	if inputPath == "" || outputPath == "" {
		return BatchResult{}, errors.New("logmask: input and output paths are required")
	}
	same, err := samePath(inputPath, outputPath)
	if err != nil {
		return BatchResult{}, err
	}
	if same {
		return BatchResult{}, errors.New("logmask: input and output paths must differ")
	}

	input, err := os.Open(inputPath)
	if err != nil {
		return BatchResult{}, fmt.Errorf("logmask: open input: %w", err)
	}
	defer input.Close()

	output, err := os.Create(outputPath)
	if err != nil {
		return BatchResult{}, fmt.Errorf("logmask: create output: %w", err)
	}

	result, processErr := ProcessBatch(input, output, masker)
	closeErr := output.Close()
	if processErr != nil {
		return result, processErr
	}
	if closeErr != nil {
		return result, fmt.Errorf("logmask: close output: %w", closeErr)
	}
	return result, nil
}

func samePath(left, right string) (bool, error) {
	leftPath, err := filepath.Abs(left)
	if err != nil {
		return false, fmt.Errorf("logmask: resolve input path: %w", err)
	}
	rightPath, err := filepath.Abs(right)
	if err != nil {
		return false, fmt.Errorf("logmask: resolve output path: %w", err)
	}
	if filepath.Clean(leftPath) == filepath.Clean(rightPath) {
		return true, nil
	}
	leftInfo, leftErr := os.Stat(leftPath)
	rightInfo, rightErr := os.Stat(rightPath)
	if leftErr == nil && rightErr == nil {
		return os.SameFile(leftInfo, rightInfo), nil
	}
	return false, nil
}
