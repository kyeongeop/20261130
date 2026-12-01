package rotation

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

const (
	keyMaterialBytes = 32
	masterKeyBytes   = 32
)

// Sealer encrypts key material at rest with AES-256-GCM.
type Sealer struct {
	aead cipher.AEAD
}

func NewSealer(masterKey []byte) (*Sealer, error) {
	if len(masterKey) != masterKeyBytes {
		return nil, fmt.Errorf("rotation: master key must be %d bytes", masterKeyBytes)
	}
	block, err := aes.NewCipher(masterKey)
	if err != nil {
		return nil, fmt.Errorf("rotation: initialize cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("rotation: initialize GCM: %w", err)
	}
	return &Sealer{aead: aead}, nil
}

func LoadOrCreateMasterKey(path string) ([]byte, error) {
	_, statErr := os.Stat(filepath.Dir(path))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, fmt.Errorf("rotation: create master key directory: %w", err)
	}
	if os.IsNotExist(statErr) {
		if err := os.Chmod(filepath.Dir(path), 0o700); err != nil {
			return nil, fmt.Errorf("rotation: secure master key directory: %w", err)
		}
	}
	raw, err := os.ReadFile(path)
	if err == nil {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, fmt.Errorf("rotation: secure master key: %w", err)
		}
		key := make([]byte, masterKeyBytes)
		if n, decodeErr := hex.Decode(key, raw); decodeErr != nil || n != masterKeyBytes {
			return nil, errors.New("rotation: malformed master key")
		}
		return key, nil
	}
	if !os.IsNotExist(err) {
		return nil, fmt.Errorf("rotation: read master key: %w", err)
	}
	key := make([]byte, masterKeyBytes)
	if _, err := rand.Read(key); err != nil {
		return nil, fmt.Errorf("rotation: generate master key: %w", err)
	}
	encoded := make([]byte, hex.EncodedLen(len(key)))
	hex.Encode(encoded, key)
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return nil, fmt.Errorf("rotation: write master key: %w", err)
	}
	return key, nil
}

func (s *Sealer) seal(material []byte) (string, error) {
	nonce := make([]byte, s.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", fmt.Errorf("rotation: generate nonce: %w", err)
	}
	sealed := s.aead.Seal(nonce, nonce, material, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

func fingerprint(material []byte) string {
	sum := sha256.Sum256(material)
	return hex.EncodeToString(sum[:])
}

func newKeyMaterial() ([]byte, error) {
	material := make([]byte, keyMaterialBytes)
	if _, err := rand.Read(material); err != nil {
		return nil, fmt.Errorf("rotation: generate key material: %w", err)
	}
	return material, nil
}
