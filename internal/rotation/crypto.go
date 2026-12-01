package rotation

import (
	"crypto/aes"
	"crypto/rand"
	"encoding/base64"
	"fmt"
)

// KeySize is the AES-256 key length in bytes.
const KeySize = 32

// KeyVersion identifies one generation of key material.
type KeyVersion struct {
	Version   int
	Material  []byte
	Active    bool
	ReadOpen  bool
	Destroyed bool
}

// GenerateKey creates cryptographically random AES-256 key material.
func GenerateKey() ([]byte, error) {
	material := make([]byte, KeySize)
	if _, err := rand.Read(material); err != nil {
		return nil, fmt.Errorf("rotation: generate key: %w", err)
	}
	return material, nil
}

// validateKey ensures the material can initialise an AES cipher, which guards
// against corrupt or truncated stored keys.
func validateKey(material []byte) error {
	if len(material) != KeySize {
		return fmt.Errorf("rotation: key material must be %d bytes, got %d", KeySize, len(material))
	}
	if _, err := aes.NewCipher(material); err != nil {
		return fmt.Errorf("rotation: invalid key material: %w", err)
	}
	return nil
}

// encodeKey renders key material for display and API payloads. The raw key is
// never logged; callers only surface this base64 form when explicitly asked.
func encodeKey(material []byte) string {
	return base64.StdEncoding.EncodeToString(material)
}
