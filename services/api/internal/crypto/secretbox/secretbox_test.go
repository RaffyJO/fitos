// SPDX-License-Identifier: AGPL-3.0-or-later

package secretbox

import (
	"bytes"
	"strings"
	"testing"
)

func testKeyring(t *testing.T) *Keyring {
	t.Helper()
	key := bytes.Repeat([]byte{0x2a}, 32)
	k, err := NewKeyring(key, "test")
	if err != nil {
		t.Fatalf("keyring: %v", err)
	}
	return k
}

func TestSealOpenRoundTrip(t *testing.T) {
	k := testKeyring(t)
	aad := AAD("garmin.api_key", "user-1", "v1")

	sealed, err := k.Seal([]byte("secret-value"), aad)
	if err != nil {
		t.Fatalf("seal: %v", err)
	}
	if bytes.Contains(sealed, []byte("secret-value")) {
		t.Fatal("plaintext appears in the ciphertext")
	}

	plain, err := k.Open(sealed, aad)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if string(plain) != "secret-value" {
		t.Fatalf("plaintext = %q", plain)
	}
}

func TestSealIsNonDeterministic(t *testing.T) {
	k := testKeyring(t)
	a, _ := k.Seal([]byte("same"), "aad")
	b, _ := k.Seal([]byte("same"), "aad")
	if bytes.Equal(a, b) {
		t.Fatal("two seals of the same plaintext must differ (random nonce)")
	}
}

func TestOpenRejectsAnotherUsersCiphertext(t *testing.T) {
	k := testKeyring(t)
	sealed, _ := k.Seal([]byte("key-for-alice"), AAD("garmin.api_key", "alice", "v1"))

	if _, err := k.Open(sealed, AAD("garmin.api_key", "bob", "v1")); err != ErrDecrypt {
		t.Fatalf("cross-user open = %v, want ErrDecrypt", err)
	}
	if _, err := k.Open(sealed, AAD("garmin.api_key", "alice", "v2")); err != ErrDecrypt {
		t.Fatalf("wrong purpose open = %v, want ErrDecrypt", err)
	}
}

func TestOpenRejectsTampering(t *testing.T) {
	k := testKeyring(t)
	sealed, _ := k.Seal([]byte("value"), "aad")

	tampered := append([]byte(nil), sealed...)
	tampered[len(tampered)-1] ^= 0xff
	if _, err := k.Open(tampered, "aad"); err != ErrDecrypt {
		t.Fatalf("tampered open = %v, want ErrDecrypt", err)
	}

	if _, err := k.Open(sealed[:4], "aad"); err != ErrDecrypt {
		t.Fatalf("truncated open = %v, want ErrDecrypt", err)
	}
}

func TestOpenRejectsAnotherKey(t *testing.T) {
	a, _ := NewKeyring(bytes.Repeat([]byte{1}, 32), "a")
	b, _ := NewKeyring(bytes.Repeat([]byte{2}, 32), "b")
	sealed, _ := a.Seal([]byte("value"), "aad")

	if _, err := b.Open(sealed, "aad"); err != ErrDecrypt {
		t.Fatalf("wrong key open = %v, want ErrDecrypt", err)
	}
}

func TestKeyLengthIsEnforced(t *testing.T) {
	if _, err := NewKeyring([]byte("short"), "x"); err == nil {
		t.Fatal("short key must be rejected")
	}
	if _, err := NewKeyring(bytes.Repeat([]byte{1}, 33), "x"); err == nil {
		t.Fatal("long key must be rejected")
	}
}

func TestLoadKeyring(t *testing.T) {
	// base64 of 32 zero bytes
	encoded := strings.Repeat("A", 43) + "="
	k, err := LoadKeyring(encoded, "env")
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if k.KeyID() != "env" {
		t.Fatalf("key id = %q", k.KeyID())
	}
	if _, err := LoadKeyring("", "env"); err == nil {
		t.Fatal("empty key must be rejected")
	}
	if _, err := LoadKeyring("not-base64!!", "env"); err == nil {
		t.Fatal("invalid base64 must be rejected")
	}
}
