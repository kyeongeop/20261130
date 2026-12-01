package main

import (
	"encoding/json"
	"os"
	"testing"
)

func readLines(t *testing.T, path string) []string {
	t.Helper()
	file, err := os.Open(path)
	if err != nil {
		t.Fatalf("open %s: %v", path, err)
	}
	defer file.Close()
	lines := []string{}
	buffer := make([]byte, 0, 64*1024)
	chunk := make([]byte, 4096)
	for {
		count, readErr := file.Read(chunk)
		for index := 0; index < count; index++ {
			if chunk[index] == '\n' {
				lines = append(lines, string(buffer))
				buffer = buffer[:0]
				continue
			}
			buffer = append(buffer, chunk[index])
		}
		if readErr != nil {
			break
		}
	}
	return lines
}

func TestProcessGoldenFixture(t *testing.T) {
	inputPath := "testdata/input.ndjson"
	inputFile, err := os.Open(inputPath)
	if err != nil {
		t.Fatalf("open input: %v", err)
	}
	defer inputFile.Close()

	outputPath := "testdata/actual.ndjson"
	outputFile, err := os.Create(outputPath)
	if err != nil {
		t.Fatalf("create output: %v", err)
	}
	if err := Process(inputFile, outputFile); err != nil {
		t.Fatalf("process: %v", err)
	}
	outputFile.Close()
	defer os.Remove(outputPath)

	actual := readLines(t, outputPath)
	expected := readLines(t, "testdata/expected.ndjson")
	if len(actual) != len(expected) {
		t.Fatalf("line count = %d, want %d", len(actual), len(expected))
	}
	for index := range expected {
		if actual[index] != expected[index] {
			t.Errorf("line %d mismatch:\n  got  %s\n  want %s",
				index+1, actual[index], expected[index])
		}
	}
}

func TestMasksNestedObjectsAndArrays(t *testing.T) {
	line := `{"outer":[{"emails":["a@example.com","b@example.com"]},{"token":{"value":"ghp_0123456789abcdef"}}]}`
	got, ok := MaskRecord(line)
	if !ok {
		t.Fatal("record was not recognized as JSON")
	}
	want := `{"outer":[{"emails":["[REDACTED_EMAIL_1]","[REDACTED_EMAIL_2]"]},{"token":{"value":"[REDACTED_TOKEN_1]"}}]}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestRepeatedValueUsesSameMask(t *testing.T) {
	line := `{"email":"same@example.com","a":["same@example.com"],"b":{"contact":"same@example.com"}}`
	got, _ := MaskRecord(line)
	want := `{"email":"[REDACTED_EMAIL_1]","a":["[REDACTED_EMAIL_1]"],"b":{"contact":"[REDACTED_EMAIL_1]"}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestPreservesKeyOrderAndTypes(t *testing.T) {
	line := `{"zeta":1,"alpha":[true,null,3.14,"x@example.com"],"middle":{"k":"v"}}`
	got, _ := MaskRecord(line)

	decoder := newLineDecoder(got)
	decoder.UseNumber()
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		t.Fatalf("expected object start, got %v (%v)", token, err)
	}
	var keys []string
	for decoder.More() {
		keyToken, err := decoder.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, keyToken.(string))
		var value any
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
	}
	wantKeys := []string{"zeta", "alpha", "middle"}
	for index, want := range wantKeys {
		if keys[index] != want {
			t.Fatalf("key order = %v, want %v", keys, wantKeys)
		}
	}

	var parsed map[string]any
	if err := json.Unmarshal([]byte(got), &parsed); err != nil {
		t.Fatalf("output is not valid JSON: %v", err)
	}
	alpha := parsed["alpha"].([]any)
	if alpha[0] != true || alpha[1] != nil {
		t.Fatalf("bool/null types not preserved: %#v", alpha)
	}
	if _, ok := alpha[2].(float64); !ok {
		t.Fatalf("number type not preserved: %#v", alpha[2])
	}
}

func TestValuePatterns(t *testing.T) {
	cases := []struct {
		name     string
		value    string
		category string
	}{
		{"email", "user.name@sub.example.com", categoryEmail},
		{"not email", "user.name@nodot", ""},
		{"jwt", "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.signature-part_123", categoryToken},
		{"hex secret", "0123456789abcdef0123456789abcdef01234567", categoryToken},
		{"github token", "ghp_0123456789abcdefghijklmnop", categoryToken},
		{"short hex", "abcdef", ""},
		{"plain text", "application/json", ""},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := classifyValue(testCase.value); got != testCase.category {
				t.Fatalf("classifyValue(%q) = %q, want %q",
					testCase.value, got, testCase.category)
			}
		})
	}
}

func TestFieldPathMatching(t *testing.T) {
	line := `{"payload":{"Authorization":"not-a-token-shape","data":{"api_key":"plain-looking"}}}`
	got, ok := MaskRecord(line)
	if !ok {
		t.Fatal("record was not recognized as JSON")
	}
	want := `{"payload":{"Authorization":"[REDACTED_TOKEN_1]","data":{"api_key":"[REDACTED_TOKEN_2]"}}}`
	if got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestNonJSONLinesPassThrough(t *testing.T) {
	line := "INFO startup complete; contact ops@example.com"
	got, ok := MaskRecord(line)
	if ok || got != line {
		t.Fatalf("got %q (%v), want unchanged passthrough", got, ok)
	}
}

func TestCountersResetPerRecord(t *testing.T) {
	first, _ := MaskRecord(`{"email":"a@example.com"}`)
	second, _ := MaskRecord(`{"email":"b@example.com"}`)
	if first != `{"email":"[REDACTED_EMAIL_1]"}` {
		t.Fatalf("first record = %s", first)
	}
	if second != `{"email":"[REDACTED_EMAIL_1]"}` {
		t.Fatalf("second record = %s, counters must reset per record", second)
	}
}
