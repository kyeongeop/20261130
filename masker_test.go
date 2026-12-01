package logmask

import (
	"errors"
	"strings"
	"testing"
)

func TestMaskLineAppliesFieldsAndValueRules(t *testing.T) {
	masker := NewDefaultMasker()
	input := `{"email":"Alice@example.com","profile":{"phone":"13800138000","password":12345},"notes":["call 13900139000","key sk-abcdefghijklmnopqrstuvwxyz"],"safe":"ok"}`
	want := `{"email":"[REDACTED_EMAIL]","profile":{"phone":"[REDACTED_PHONE]","password":"[REDACTED_SECRET]"},"notes":["call [REDACTED_PHONE]","key [REDACTED_TOKEN]"],"safe":"ok"}`

	got, err := masker.MaskLineString(input)
	if err != nil {
		t.Fatalf("MaskLineString() error = %v", err)
	}
	if got != want {
		t.Fatalf("MaskLineString()\n got: %s\nwant: %s", got, want)
	}
}

func TestMaskLineMatchesNormalizedFieldSuffixes(t *testing.T) {
	masker := NewDefaultMasker()
	got, err := masker.MaskLineString(`{"user_email":"a@example.com","mobile_number":"13800138000","id_card_number":"110101199001011234","password_hash":"abc"}`)
	if err != nil {
		t.Fatalf("MaskLineString() error = %v", err)
	}
	want := `{"user_email":"[REDACTED_EMAIL]","mobile_number":"[REDACTED_PHONE]","id_card_number":"[REDACTED_ID_CARD]","password_hash":"[REDACTED_SECRET]"}`
	if got != want {
		t.Fatalf("MaskLineString() = %s, want %s", got, want)
	}
}

func TestMaskLineRejectsInvalidJSON(t *testing.T) {
	masker := NewDefaultMasker()
	tests := []string{
		`not json`,
		`{"email":"a@example.com"} trailing`,
		`{"email":}`,
	}
	for _, input := range tests {
		t.Run(input, func(t *testing.T) {
			if _, err := masker.MaskLineString(input); err == nil {
				t.Fatalf("MaskLineString(%q) unexpectedly succeeded", input)
			}
		})
	}
}

func TestMaskLineRejectsEmptyRecord(t *testing.T) {
	_, err := NewDefaultMasker().MaskLineString(" \t ")
	if !errors.Is(err, ErrEmptyRecord) {
		t.Fatalf("MaskLineString() error = %v, want ErrEmptyRecord", err)
	}
}

func TestNewMaskerRejectsInvalidValuePattern(t *testing.T) {
	_, err := NewMasker(RuleSet{
		Values: []ValueRule{{Pattern: "(", Category: CategorySecret}},
	})
	if err == nil || !strings.Contains(err.Error(), "compile value rule") {
		t.Fatalf("NewMasker() error = %v, want compile error", err)
	}
}

func TestNewMaskerRejectsEmptyValuePattern(t *testing.T) {
	_, err := NewMasker(RuleSet{
		Values: []ValueRule{{Category: CategorySecret}},
	})
	if err == nil {
		t.Fatal("NewMasker() unexpectedly accepted an empty value pattern")
	}
}

func TestMaskRecordReturnsOriginalOnFailure(t *testing.T) {
	input := `{"email":`
	got, ok := MaskRecord(input)
	if ok {
		t.Fatal("MaskRecord() ok = true, want false")
	}
	if got != input {
		t.Fatalf("MaskRecord() = %q, want original %q", got, input)
	}
}
