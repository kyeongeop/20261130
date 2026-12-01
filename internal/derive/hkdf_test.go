package derive

import (
	"encoding/hex"
	"testing"
)

// TestHKDFRFC5869Vector uses RFC 5869 Test Case 1 (SHA-256).
func TestHKDFRFC5869Vector(t *testing.T) {
	ikm, _ := hex.DecodeString("0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b0b")
	salt, _ := hex.DecodeString("000102030405060708090a0b0c")
	info, _ := hex.DecodeString("f0f1f2f3f4f5f6f7f8f9")

	got, err := HKDFSHA256(ikm, salt, info, 42)
	if err != nil {
		t.Fatalf("HKDFSHA256: %v", err)
	}
	want := "3cb25f25faacd57a90434f64d0362f2a2d2d0a90cf1a5a4c5db02d56ecc4c5bf34007208d5b887185865"
	if hex.EncodeToString(got) != want {
		t.Fatalf("HKDF mismatch\n got %s\nwant %s", hex.EncodeToString(got), want)
	}
}

func TestFingerprintStable(t *testing.T) {
	a := Fingerprint([]byte("master-signing-key"))
	b := Fingerprint([]byte("master-signing-key"))
	if a != b || len(a) != 64 {
		t.Fatalf("fingerprint not stable or wrong length: %q", a)
	}
	c := Fingerprint([]byte("other-key"))
	if a == c {
		t.Fatal("distinct inputs produced identical fingerprints")
	}
}

func TestHMACFingerprintBindsContext(t *testing.T) {
	key := []byte("master-signing-key")
	a := HMACFingerprint(key, "api-gateway:config")
	b := HMACFingerprint(key, "billing:config")
	if a == b {
		t.Fatal("HMAC fingerprints must differ across contexts")
	}
}
