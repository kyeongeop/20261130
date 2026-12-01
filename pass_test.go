package logmask

import "testing"

func TestMaskingDisabledPassesThrough(t *testing.T) {
	m := NewMasker(false, false)
	in := []byte(`{"password":"x"} call 13812345678 a@b.com`)
	out := m.Mask(in)
	if string(out) != string(in) {
		t.Fatalf("passthrough changed line: %q", out)
	}
}

func TestCustomSensitiveKeys(t *testing.T) {
	m := NewMaskerWithKeys([]string{"corp_secret"}, true, false)
	in := []byte(`{"corp_secret":"v","other":"keep","password":"p"}`)
	out := string(m.Mask(in))
	if !contains(out, `"corp_secret":"******"`) {
		t.Fatalf("custom key not masked: %s", out)
	}
	if !contains(out, `"other":"keep"`) || !contains(out, `"password":"p"`) {
		t.Fatalf("non-custom keys must be untouched: %s", out)
	}
}
