// Package secrets seals credentials stored at rest.
package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

const (
	prefix  = "v1:"
	info    = "armadarr credentials v1"
	keySize = 32
)

// ErrUndecryptable reports a stored credential that cannot be decrypted.
var ErrUndecryptable = errors.New("stored credential cannot be decrypted")

// Cipher seals and opens credentials with AES-256-GCM.
type Cipher struct {
	aead cipher.AEAD
}

// New derives an AES-256-GCM key from key; key must be at least 32 bytes.
func New(key []byte) (*Cipher, error) {
	if len(key) < keySize {
		return nil, fmt.Errorf("encryption key must be at least %d bytes, got %d", keySize, len(key))
	}

	derived, err := hkdf.Key(sha256.New, key, nil, info, keySize)
	if err != nil {
		return nil, fmt.Errorf("derive encryption key: %w", err)
	}

	block, err := aes.NewCipher(derived)
	if err != nil {
		return nil, fmt.Errorf("create cipher: %w", err)
	}

	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("create gcm: %w", err)
	}

	return &Cipher{aead: aead}, nil
}

// Seal encrypts plaintext bound to aad and returns a versioned base64 value.
func (c *Cipher) Seal(plaintext []byte, aad string) string {
	return prefix + base64.StdEncoding.EncodeToString(c.aead.Seal(nil, nil, plaintext, []byte(aad))) //nolint:gosec // random-nonce GCM generates the nonce
}

// Open decrypts a value produced by Seal with the same aad.
func (c *Cipher) Open(sealed, aad string) ([]byte, error) {
	encoded, ok := strings.CutPrefix(sealed, prefix)
	if !ok {
		return nil, ErrUndecryptable
	}

	raw, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		return nil, ErrUndecryptable
	}

	plaintext, err := c.aead.Open(nil, nil, raw, []byte(aad))
	if err != nil {
		return nil, ErrUndecryptable
	}

	return plaintext, nil
}
