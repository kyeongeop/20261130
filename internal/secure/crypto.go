// Package secure wraps the standard-library crypto primitives used by the
// console: AES-GCM encryption for key material at rest, random secret
// generation and HMAC owner tokens for acknowledgment requests.
package secure

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"os"
)

// Cipher encrypts and decrypts secret material with AES-256-GCM.
type Cipher struct {
	aead cipher.AEAD
}

// NewCipher builds a cipher from a 32-byte key.
func NewCipher(key []byte) (*Cipher, error) {
	if len(key) != 32 {
		return nil, errors.New("secure: encryption key must be 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	return &Cipher{aead: aead}, nil
}

// LoadOrCreateKey reads the master key from path, creating a random one
// with 0600 permissions when the file does not exist yet.
func LoadOrCreateKey(path string) ([]byte, error) {
	if raw, err := os.ReadFile(path); err == nil {
		key := make([]byte, 32)
		if n, err := hex.Decode(key, raw); err != nil || n != 32 {
			return nil, errors.New("secure: malformed master key file")
		}
		return key, nil
	} else if !os.IsNotExist(err) {
		return nil, err
	}

	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	encoded := make([]byte, hex.EncodedLen(len(key)))
	hex.Encode(encoded, key)
	if err := os.WriteFile(path, encoded, 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

// Encrypt seals plaintext and returns a base64 nonce||ciphertext blob.
func (c *Cipher) Encrypt(plaintext []byte) (string, error) {
	nonce := make([]byte, c.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := c.aead.Seal(nonce, nonce, plaintext, nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// Decrypt opens a blob produced by Encrypt.
func (c *Cipher) Decrypt(blob string) ([]byte, error) {
	raw, err := base64.StdEncoding.DecodeString(blob)
	if err != nil {
		return nil, err
	}
	nonceSize := c.aead.NonceSize()
	if len(raw) < nonceSize {
		return nil, errors.New("secure: ciphertext too short")
	}
	return c.aead.Open(nil, raw[:nonceSize], raw[nonceSize:], nil)
}

// RandomSecret returns a URL-safe random secret of n raw bytes.
func RandomSecret(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// OwnerToken signs the key/owner pair with HMAC-SHA256. The token proves
// the requester holds the owner credential returned at key creation.
func OwnerToken(masterKey []byte, keyID, owner string) string {
	mac := hmac.New(sha256.New, masterKey)
	mac.Write([]byte("owner-token:"))
	mac.Write([]byte(keyID))
	mac.Write([]byte{':'})
	mac.Write([]byte(owner))
	return hex.EncodeToString(mac.Sum(nil))
}

// ValidOwnerToken compares a presented token in constant time.
func ValidOwnerToken(masterKey []byte, keyID, owner, presented string) bool {
	expected := OwnerToken(masterKey, keyID, owner)
	return hmac.Equal([]byte(expected), []byte(presented))
}
