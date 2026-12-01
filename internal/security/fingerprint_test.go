package security

import "testing"

func TestFingerprintIsShortAndStable(t *testing.T) {
	secret := "FAKE-SECRET-payment-signing-v3-do-not-use"

	first := Fingerprint(secret)
	second := Fingerprint(secret)

	if first != second {
		t.Fatalf("fingerprint not stable: %q vs %q", first, second)
	}
	if len(first) != len("SHA256:")+shortFingerprintLength {
		t.Fatalf("unexpected fingerprint length: %d (%q)", len(first), first)
	}
	if first == "SHA256:" {
		t.Fatal("fingerprint body is empty")
	}
	if Fingerprint("other-secret") == first {
		t.Fatal("different secrets produced the same fingerprint")
	}
}

func TestStableIDIsDeterministic(t *testing.T) {
	idA := StableID("payment-service", "ps-signing")
	idB := StableID("payment-service", "ps-signing")
	idC := StableID("payment-service", "ps-encryption")

	if idA != idB {
		t.Fatal("stable ID changed between calls")
	}
	if idA == idC {
		t.Fatal("distinct keys share a stable ID")
	}
	if len(idA) != 16 {
		t.Fatalf("unexpected stable ID length: %d", len(idA))
	}
}
