package logmask

import (
	"bufio"
	"errors"
	"io"
)

// ProcessStream redacts newline-delimited JSON records from input to output.
// A malformed or unredactable record is reported to onError and omitted from
// the output, but it never stops the rest of the connection. Blank lines pass
// through unchanged.
//
// Output is flushed after every input line so this entry point is suitable for
// long-lived streams.
func ProcessStream(input io.Reader, output io.Writer, masker *Masker, onError ErrorHandler) (StreamResult, error) {
	if input == nil {
		return StreamResult{}, errors.New("logmask: nil stream input")
	}
	if output == nil {
		return StreamResult{}, errors.New("logmask: nil stream output")
	}
	if masker == nil {
		masker = NewDefaultMasker()
	}

	writer := bufio.NewWriterSize(output, 64*1024)
	var result StreamResult
	err := readLines(input, func(record lineRecord) error {
		result.Lines++
		if isBlank(record.content) {
			result.Skipped++
			if err := writeAll(writer, record.content); err != nil {
				return err
			}
			if err := writeAll(writer, record.ending); err != nil {
				return err
			}
			return writer.Flush()
		}

		masked, maskErr := masker.MaskLine(record.content)
		if maskErr != nil {
			result.Failed++
			if onError != nil {
				onError(BadLine{
					Line:   record.number,
					Raw:    string(record.content),
					Reason: maskErr.Error(),
				})
			}
			return nil
		}

		result.Processed++
		if err := writeAll(writer, masked); err != nil {
			return err
		}
		if err := writeAll(writer, record.ending); err != nil {
			return err
		}
		return writer.Flush()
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
