package main

import (
	"encoding/json"
	"os"
)

// redactor walks one JSON record. The replacements map guarantees that the
// same raw value is replaced by the same mask everywhere in the record;
// counters keep numbering stable per sensitive category.
type redactor struct {
	decoder      *json.Decoder
	replacements map[string]string
	counters     map[string]int
}

type maskError string

func (err maskError) Error() string {
	return string(err)
}

func newRedactor(decoder *json.Decoder) *redactor {
	return &redactor{
		decoder:      decoder,
		replacements: make(map[string]string),
		counters: map[string]int{
			categoryEmail: 0,
			categoryToken: 0,
		},
	}
}

// maskValue replaces a string when either its field path or its value
// pattern identifies it as sensitive. Non-string values keep their type.
func (redactor *redactor) maskValue(value string, path []string) string {
	category := classifyField(path)
	if category == "" {
		category = classifyValue(value)
	}
	if category == "" {
		return value
	}
	if masked, ok := redactor.replacements[value]; ok {
		return masked
	}
	redactor.counters[category]++
	masked := "[REDACTED_" + category + "_" +
		intToString(redactor.counters[category]) + "]"
	redactor.replacements[value] = masked
	return masked
}

// walkValue emits the current JSON value in compact form while descending
// recursively into nested objects and arrays.
func (redactor *redactor) walkValue(path []string) (string, error) {
	token, err := redactor.decoder.Token()
	if err != nil {
		return "", err
	}
	switch value := token.(type) {
	case json.Delim:
		if value == '{' {
			return redactor.walkObject(path)
		}
		return redactor.walkArray(path)
	case string:
		return quoteJSONString(redactor.maskValue(value, path)), nil
	case json.Number:
		return value.String(), nil
	case bool:
		if value {
			return "true", nil
		}
		return "false", nil
	case nil:
		return "null", nil
	default:
		return "", maskError("unexpected JSON token")
	}
}

// walkObject preserves the original key order by emitting keys in the same
// sequence the decoder reports them.
func (redactor *redactor) walkObject(path []string) (string, error) {
	output := []byte{'{'}
	first := true
	for redactor.decoder.More() {
		keyToken, err := redactor.decoder.Token()
		if err != nil {
			return "", err
		}
		key, ok := keyToken.(string)
		if !ok {
			return "", maskError("object key must be a string")
		}
		child, err := redactor.walkValue(append(path, key))
		if err != nil {
			return "", err
		}
		if !first {
			output = append(output, ',')
		}
		first = false
		output = append(output, quoteJSONString(key)...)
		output = append(output, ':')
		output = append(output, child...)
	}
	if _, err := redactor.decoder.Token(); err != nil {
		return "", err
	}
	output = append(output, '}')
	return string(output), nil
}

func (redactor *redactor) walkArray(path []string) (string, error) {
	output := []byte{'['}
	first := true
	for redactor.decoder.More() {
		child, err := redactor.walkValue(path)
		if err != nil {
			return "", err
		}
		if !first {
			output = append(output, ',')
		}
		first = false
		output = append(output, child...)
	}
	if _, err := redactor.decoder.Token(); err != nil {
		return "", err
	}
	output = append(output, ']')
	return string(output), nil
}

// MaskRecord parses and redacts a single JSON record. The returned text
// keeps the original key order and JSON value types.
func MaskRecord(line string) (string, bool) {
	decoder := newLineDecoder(line)
	decoder.UseNumber()
	redactor := newRedactor(decoder)
	masked, err := redactor.walkValue(nil)
	if err != nil {
		return line, false
	}
	if decoder.More() {
		return line, false
	}
	return masked, true
}

// newLineDecoder builds a JSON decoder over one line without importing io:
// the line is fed through one end of an os.Pipe.
func newLineDecoder(line string) *json.Decoder {
	reader, writer, err := os.Pipe()
	if err != nil {
		panic(err)
	}
	go func() {
		writer.WriteString(line)
		writer.Close()
	}()
	return json.NewDecoder(reader)
}

func intToString(value int) string {
	if value == 0 {
		return "0"
	}
	digits := make([]byte, 0, 8)
	for value > 0 {
		digits = append([]byte{byte('0' + value%10)}, digits...)
		value /= 10
	}
	return string(digits)
}
