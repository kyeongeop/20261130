package logmask

import "testing"

func TestMaskJSONSensitiveKeys(t *testing.T) {
	masker := NewMasker(true, false)
	in := []byte(`{"user":"alice","password":"hunter2","nested":{"api_key":"abc","phone":"13800138000"}}`)
	out := string(masker.Mask(in))

	assertContains(t, out, `"password":"******"`)
	assertContains(t, out, `"api_key":"******"`)
	assertContains(t, out, `"phone":"******"`)
	assertContains(t, out, `"user":"alice"`)
	assertNotContains(t, out, "hunter2")
	assertNotContains(t, out, "13800138000")
}

func TestMaskJSONCaseAndSeparators(t *testing.T) {
	masker := NewMasker(true, false)
	in := []byte(`{"Auth-Token":"x","PWD":"y"}`)
	out := string(masker.Mask(in))

	assertContains(t, out, `"Auth-Token":"******"`)
	assertContains(t, out, `"PWD":"******"`)
	assertNotContains(t, out, `"x"`)
	assertNotContains(t, out, `"y"`)
}

func TestMaskTextPatterns(t *testing.T) {
	masker := NewMasker(false, true)
	in := []byte("mail me at alice@example.com or call 13812345678, id 110101199003078888")
	out := string(masker.Mask(in))

	assertContains(t, out, "******")
	assertContains(t, out, "138****5678")
	assertContains(t, out, "1101**********8888")
	assertNotContains(t, out, "alice@example.com")
}

func TestMaskTextShortDigitsUntouched(t *testing.T) {
	masker := NewMasker(false, true)
	in := []byte("order 42 paid 100 yuan at port 8080")
	out := string(masker.Mask(in))

	if string(out) != string(in) {
		t.Fatalf("short digit runs must be unchanged, got %q", out)
	}
}

func TestMalformedJSONFallsBackToText(t *testing.T) {
	masker := NewMasker(true, true)
	in := []byte(`{"broken": "alice@example.com"`)
	out := string(masker.Mask(in))

	assertContains(t, out, "******")
	assertNotContains(t, out, "alice@example.com")
}

func TestChunkReaderLinesAndCRLF(t *testing.T) {
	path := writeTemp(t, "chunk_reader", []byte("alpha\nbeta\r\ngamma\n"))
	file := openFile(t, path)
	defer file.Close()

	reader := newChunkReader(file, 4, 1024)
	want := []string{"alpha", "beta", "gamma"}
	for _, expected := range want {
		line, _, tooLong, err := reader.nextLine()
		if err != nil {
			t.Fatalf("nextLine: %v", err)
		}
		if tooLong {
			t.Fatalf("line %q unexpectedly too long", line)
		}
		if string(line) != expected {
			t.Fatalf("got %q want %q", line, expected)
		}
	}
	if _, _, _, err := reader.nextLine(); !isEOF(err) {
		t.Fatalf("got err %v want EOF", err)
	}
}

func TestChunkReaderLongLineDrain(t *testing.T) {
	path := writeTemp(t, "long_line", []byte("ok\n0123456789ABCDEFGHIJ\nend\n"))
	file := openFile(t, path)
	defer file.Close()

	reader := newChunkReader(file, 3, 4)

	line, offset, tooLong, err := reader.nextLine()
	if err != nil || tooLong || string(line) != "ok" || offset != 0 {
		t.Fatalf("first line: %q offset=%d tooLong=%v err=%v", line, offset, tooLong, err)
	}

	line, offset, tooLong, err = reader.nextLine()
	if err != nil {
		t.Fatalf("second line: %v", err)
	}
	if !tooLong {
		t.Fatalf("expected tooLong, got line %q", line)
	}
	if string(line) != "0123" {
		t.Fatalf("truncated head got %q want 0123", line)
	}
	if offset != 3 {
		t.Fatalf("offset got %d want 3", offset)
	}

	line, offset, tooLong, err = reader.nextLine()
	if err != nil || tooLong || string(line) != "end" {
		t.Fatalf("third line: %q tooLong=%v err=%v", line, tooLong, err)
	}
	if offset != 24 {
		t.Fatalf("third offset got %d want 24", offset)
	}
}

func TestChunkReaderNoTrailingNewline(t *testing.T) {
	path := writeTemp(t, "no_nl", []byte("one\ntwo"))
	file := openFile(t, path)
	defer file.Close()

	reader := newChunkReader(file, 2, 8)
	line, _, _, err := reader.nextLine()
	if err != nil || string(line) != "one" {
		t.Fatalf("first: %q %v", line, err)
	}
	line, offset, tooLong, err := reader.nextLine()
	if err != nil || tooLong || string(line) != "two" || offset != 4 {
		t.Fatalf("last: %q offset=%d err=%v", line, offset, err)
	}
	if _, _, _, err := reader.nextLine(); !isEOF(err) {
		t.Fatalf("got %v want EOF", err)
	}
}

func assertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !contains(haystack, needle) {
		t.Fatalf("%q does not contain %q", haystack, needle)
	}
}

func assertNotContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if contains(haystack, needle) {
		t.Fatalf("%q unexpectedly contains %q", haystack, needle)
	}
}

func contains(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}
