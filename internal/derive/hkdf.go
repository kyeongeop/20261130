// Package derive implements key derivation and fingerprint helpers used to
// model derived secret usage without ever storing raw secret material.
package derive

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"io"
)

const hkdfSHA256Size = sha256.Size

// HKDFSHA256 implements RFC 5869 HKDF with SHA-256.
func HKDFSHA256(secret, salt, info []byte, length int) ([]byte, error) {
	if salt == nil {
		salt = make([]byte, hkdfSHA256Size)
	}
	extractor := hmac.New(sha256.New, salt)
	if _, err := extractor.Write(secret); err != nil {
		return nil, err
	}
	prk := extractor.Sum(nil)

	if length <= 0 {
		length = hkdfSHA256Size
	}
	out := make([]byte, 0, length)
	var previous []byte
	counter := byte(1)
	for len(out) < length {
		expander := hmac.New(sha256.New, prk)
		if _, err := expander.Write(previous); err != nil {
			return nil, err
		}
		if _, err := expander.Write(info); err != nil {
			return nil, err
		}
		if _, err := expander.Write([]byte{counter}); err != nil {
			return nil, err
		}
		previous = expander.Sum(nil)
		take := len(previous)
		if remaining := length - len(out); take > remaining {
			take = remaining
		}
		out = append(out, previous[:take]...)
		counter++
	}
	return out, nil
}

// Fingerprint returns a stable hex SHA-256 fingerprint of key material.
func Fingerprint(material []byte) string {
	sum := sha256.Sum256(material)
	return hex.EncodeToString(sum[:])
}

// HMACFingerprint binds context (e.g. service name + secret name) with an HMAC
// so evidence can be correlated without retaining raw values.
func HMACFingerprint(key []byte, context string) string {
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte(context))
	return hex.EncodeToString(mac.Sum(nil))
}

// RandomID returns a hex-encoded random identifier.
func RandomID() string {
	buf := make([]byte, 16)
	if _, err := io.ReadFull(rand.Reader, buf); err != nil {
		panic(err)
	}
	return hex.EncodeToString(buf)
}
