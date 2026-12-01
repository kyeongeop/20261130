package logmask

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
)

// ErrEmptyRecord is returned when a line contains no JSON value.
var ErrEmptyRecord = errors.New("logmask: empty log record")

// MaskLine redacts one JSON value while preserving object key order and JSON
// value types. Surrounding whitespace is discarded, so callers that need the
// original line ending should handle it separately.
func (masker *Masker) MaskLine(line []byte) ([]byte, error) {
	record := bytes.TrimSpace(line)
	if len(record) == 0 {
		return nil, ErrEmptyRecord
	}

	decoder := json.NewDecoder(bytes.NewReader(record))
	decoder.UseNumber()

	var output bytes.Buffer
	output.Grow(len(record))
	walker := jsonWalker{
		decoder: decoder,
		output:  &output,
		masker:  masker,
	}
	if err := walker.writeValue(nil); err != nil {
		return nil, err
	}

	token, err := decoder.Token()
	if err == nil {
		return nil, fmt.Errorf("logmask: invalid JSON: trailing token %v", token)
	}
	if !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("logmask: invalid JSON: %w", err)
	}
	return output.Bytes(), nil
}

// MaskLineString is the string form of MaskLine.
func (masker *Masker) MaskLineString(line string) (string, error) {
	masked, err := masker.MaskLine([]byte(line))
	if err != nil {
		return "", err
	}
	return string(masked), nil
}

type jsonWalker struct {
	decoder *json.Decoder
	output  *bytes.Buffer
	masker  *Masker
}

func (walker *jsonWalker) writeValue(path []string) error {
	token, err := walker.decoder.Token()
	if err != nil {
		return fmt.Errorf("logmask: invalid JSON: %w", err)
	}

	switch value := token.(type) {
	case json.Delim:
		switch value {
		case '{':
			return walker.writeObject(path)
		case '[':
			return walker.writeArray(path)
		default:
			return fmt.Errorf("logmask: invalid JSON delimiter %q", value)
		}
	case string:
		masked := walker.masker.maskString(value, walker.masker.classifyField(path))
		return walker.writeJSONString(masked)
	case json.Number:
		if category := walker.masker.classifyField(path); category != "" {
			return walker.writeJSONString(walker.masker.placeholder(category))
		}
		walker.output.WriteString(value.String())
		return nil
	case bool:
		if value {
			walker.output.WriteString("true")
		} else {
			walker.output.WriteString("false")
		}
		return nil
	case nil:
		walker.output.WriteString("null")
		return nil
	default:
		return fmt.Errorf("logmask: invalid JSON token %T", token)
	}
}

func (walker *jsonWalker) writeObject(path []string) error {
	walker.output.WriteByte('{')
	first := true
	for walker.decoder.More() {
		token, err := walker.decoder.Token()
		if err != nil {
			return fmt.Errorf("logmask: invalid JSON object: %w", err)
		}
		key, ok := token.(string)
		if !ok {
			return fmt.Errorf("logmask: invalid JSON object key %T", token)
		}
		if !first {
			walker.output.WriteByte(',')
		}
		first = false
		if err := walker.writeJSONString(key); err != nil {
			return err
		}
		walker.output.WriteByte(':')
		if err := walker.writeValue(append(path, key)); err != nil {
			return err
		}
	}
	if _, err := walker.decoder.Token(); err != nil {
		return fmt.Errorf("logmask: invalid JSON object: %w", err)
	}
	walker.output.WriteByte('}')
	return nil
}

func (walker *jsonWalker) writeArray(path []string) error {
	walker.output.WriteByte('[')
	first := true
	for walker.decoder.More() {
		if !first {
			walker.output.WriteByte(',')
		}
		first = false
		if err := walker.writeValue(path); err != nil {
			return err
		}
	}
	if _, err := walker.decoder.Token(); err != nil {
		return fmt.Errorf("logmask: invalid JSON array: %w", err)
	}
	walker.output.WriteByte(']')
	return nil
}

func (walker *jsonWalker) writeJSONString(value string) error {
	encoded, err := json.Marshal(value)
	if err != nil {
		return fmt.Errorf("logmask: encode JSON string: %w", err)
	}
	walker.output.Write(encoded)
	return nil
}

// MaskRecord is a convenience wrapper around the default rules. It returns
// the original line and false when the line is not a valid JSON record.
func MaskRecord(line string) (string, bool) {
	masked, err := NewDefaultMasker().MaskLineString(line)
	if err != nil {
		return line, false
	}
	return masked, true
}
