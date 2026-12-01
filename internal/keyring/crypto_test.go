package keyring

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCipherRoundTripAndAADBinding(t *testing.T) {
	master := make([]byte, masterBytes)
	for index := range master {
		master[index] = byte(index + 1)
	}
	cipher, err := NewCipher(master)
	if err != nil {
		t.Fatalf("new cipher: %v", err)
	}
	secret, err := GenerateSecret()
	if err != nil {
		t.Fatalf("generate secret: %v", err)
	}
	ciphertext, err := cipher.Encrypt(secret, "kv_abc")
	if err != nil {
		t.Fatalf("encrypt: %v", err)
	}
	plaintext, err := cipher.Decrypt(ciphertext, "kv_abc")
	if err != nil {
		t.Fatalf("decrypt: %v", err)
	}
	if plaintext != secret {
		t.Fatalf("decrypt = %q, want original secret", plaintext)
	}
	if _, err := cipher.Decrypt(ciphertext, "kv_other"); err == nil {
		t.Fatal("decrypt with wrong AAD succeeded")
	}
}

func TestMasterKeyIsCreatedWithRestrictedPermissions(t *testing.T) {
	t.Setenv("ROTATION_MASTER_KEY", "")
	path := filepath.Join(t.TempDir(), "nested", "master.key")
	first, err := LoadOrCreateMasterKey(path)
	if err != nil {
		t.Fatalf("create master key: %v", err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat master key: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("master key mode = %o, want 600", info.Mode().Perm())
	}
	second, err := LoadOrCreateMasterKey(path)
	if err != nil {
		t.Fatalf("load master key: %v", err)
	}
	if string(first) != string(second) {
		t.Fatal("master key changed after reload")
	}
}
