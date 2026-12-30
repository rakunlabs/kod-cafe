// Package seal encrypts what others keep for the server: secrets in the
// database, and cookies.
package seal

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
)

// ErrOpen means that the text was changed, or sealed for something else or
// with another key.
var ErrOpen = errors.New("can't decrypt this with the key of the server")

// Box seals and opens.
type Box struct {
	aead cipher.AEAD
}

// New makes a box from any secret with enough randomness.
func New(secret string) (*Box, error) {
	if secret == "" {
		return nil, errors.New("no key to encrypt with")
	}

	key, err := hkdf.Key(sha256.New, []byte(secret), nil, "kod-cafe seal", 32)
	if err != nil {
		return nil, fmt.Errorf("derive key; %w", err)
	}

	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("new cipher; %w", err)
	}

	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, fmt.Errorf("new cipher; %w", err)
	}

	return &Box{aead: aead}, nil
}

// Seal encrypts text. Only Open with the same purpose reads it.
func (b *Box) Seal(purpose string, text []byte) string {
	return base64.RawURLEncoding.EncodeToString(b.aead.Seal(nil, nil, text, []byte(purpose)))
}

// Open returns what was sealed for this purpose.
func (b *Box) Open(purpose, sealed string) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(sealed)
	if err != nil {
		return nil, ErrOpen
	}

	text, err := b.aead.Open(nil, nil, raw, []byte(purpose))
	if err != nil {
		return nil, ErrOpen
	}

	return text, nil
}
