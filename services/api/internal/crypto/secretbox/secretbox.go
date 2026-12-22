// SPDX-License-Identifier: AGPL-3.0-or-later

// Package secretbox wraps credentials with AES-256-GCM.
//
// Every ciphertext is bound to a purpose string (the AAD) that includes the
// owning user id, so moving a row between accounts makes it undecryptable rather
// than silently readable.
package secretbox

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
)

// ErrDecrypt covers every failure mode of Open. Callers treat all of them the
// same way: the stored credential is unusable.
var ErrDecrypt = errors.New("secretbox: cannot decrypt")

// Keyring seals and opens secrets with one key.
type Keyring struct {
	aead    cipher.AEAD
	keyID   string
	version byte
}

// NewKeyring builds a keyring from a 32-byte key.
func NewKeyring(key []byte, keyID string) (*Keyring, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("secretbox: key must be 32 bytes, got %d", len(key))
	}
	if keyID == "" {
		keyID = "v1"
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, fmt.Errorf("secretbox: cipher: %w", err)
	}
	aead, err := cipher.NewGCM(block)
	if err != nil {
		return nil, fmt.Errorf("secretbox: gcm: %w", err)
	}
	return &Keyring{aead: aead, keyID: keyID, version: 1}, nil
}

// LoadKeyring decodes a base64 (standard or URL) 32-byte key.
func LoadKeyring(encoded, keyID string) (*Keyring, error) {
	raw := strings.TrimSpace(encoded)
	if raw == "" {
		return nil, errors.New("secretbox: key is empty")
	}
	key, err := base64.StdEncoding.DecodeString(raw)
	if err != nil {
		key, err = base64.RawURLEncoding.DecodeString(raw)
	}
	if err != nil {
		return nil, errors.New("secretbox: key is not valid base64")
	}
	return NewKeyring(key, keyID)
}

// KeyID names the key that produced a ciphertext, so a rotation can be done
// without guessing.
func (k *Keyring) KeyID() string { return k.keyID }

// Seal returns version || nonce || ciphertext.
func (k *Keyring) Seal(plaintext []byte, aad string) ([]byte, error) {
	nonce := make([]byte, k.aead.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, fmt.Errorf("secretbox: nonce: %w", err)
	}
	out := make([]byte, 0, 1+len(nonce)+len(plaintext)+k.aead.Overhead())
	out = append(out, k.version)
	out = append(out, nonce...)
	return k.aead.Seal(out, nonce, plaintext, []byte(aad)), nil
}

// Open reverses Seal.
func (k *Keyring) Open(sealed []byte, aad string) ([]byte, error) {
	if len(sealed) < 1+k.aead.NonceSize() {
		return nil, ErrDecrypt
	}
	if sealed[0] != k.version {
		return nil, ErrDecrypt
	}
	nonce := sealed[1 : 1+k.aead.NonceSize()]
	body := sealed[1+k.aead.NonceSize():]
	plain, err := k.aead.Open(nil, nonce, body, []byte(aad))
	if err != nil {
		return nil, ErrDecrypt
	}
	return plain, nil
}

// AAD builds the bound purpose string used by FitOS call sites.
func AAD(purpose, userID, extra string) string {
	parts := []string{purpose, "user:" + userID}
	if extra != "" {
		parts = append(parts, extra)
	}
	return strings.Join(parts, "|")
}
