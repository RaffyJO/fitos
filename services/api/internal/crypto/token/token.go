// SPDX-License-Identifier: AGPL-3.0-or-later

// Package token creates and compares opaque secrets: session tokens, CSRF
// tokens, invite codes and request ids.
package token

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
)

// ErrRand is returned when the system entropy source fails.
var ErrRand = errors.New("token: random source failed")

// Random returns n bytes of entropy, base64url-encoded without padding.
func Random(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("%w: %v", ErrRand, err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// RandomHex returns n bytes of entropy, lower-case hex-encoded.
func RandomHex(n int) (string, error) {
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("%w: %v", ErrRand, err)
	}
	return fmt.Sprintf("%x", b), nil
}

// Hash returns the SHA-256 digest of s. Only digests are ever stored.
func Hash(s string) []byte {
	sum := sha256.Sum256([]byte(s))
	return sum[:]
}

// Equal compares two byte slices in constant time.
func Equal(a, b []byte) bool { return subtle.ConstantTimeCompare(a, b) == 1 }

// EqualString compares two strings in constant time.
func EqualString(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// CSRF derives a token bound to a session token, so the double-submit value
// needs no storage: the server recomputes it from the session cookie.
func CSRF(secret []byte, sessionToken string) string {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("csrf:v1:"))
	m.Write([]byte(sessionToken))
	return base64.RawURLEncoding.EncodeToString(m.Sum(nil))
}

// VerifyCSRF compares a presented token with the derived one.
func VerifyCSRF(secret []byte, sessionToken, presented string) bool {
	if presented == "" {
		return false
	}
	return EqualString(CSRF(secret, sessionToken), presented)
}

// MaskIP hashes an address with a server secret so audit logs can correlate
// requests without storing a person's IP address.
func MaskIP(secret []byte, ip string) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("ip:v1:"))
	m.Write([]byte(ip))
	return m.Sum(nil)[:16]
}
