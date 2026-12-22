// SPDX-License-Identifier: AGPL-3.0-or-later

package token

import (
	"strings"
	"testing"
)

func TestRandomIsUnpredictableLength(t *testing.T) {
	seen := make(map[string]bool, 100)
	for i := 0; i < 100; i++ {
		s, err := Random(32)
		if err != nil {
			t.Fatalf("random: %v", err)
		}
		// 32 bytes base64url without padding = 43 characters.
		if len(s) != 43 {
			t.Fatalf("len(%q) = %d, want 43", s, len(s))
		}
		if seen[s] {
			t.Fatal("Random produced a duplicate")
		}
		seen[s] = true
	}
}

func TestRandomHexLength(t *testing.T) {
	s, err := RandomHex(16)
	if err != nil {
		t.Fatalf("random hex: %v", err)
	}
	if len(s) != 32 {
		t.Fatalf("len = %d, want 32", len(s))
	}
	if strings.ToLower(s) != s {
		t.Fatal("hex must be lower case")
	}
}

func TestHashIsStableAndSized(t *testing.T) {
	a := Hash("token")
	b := Hash("token")
	if !Equal(a, b) {
		t.Fatal("Hash must be deterministic")
	}
	if len(a) != 32 {
		t.Fatalf("sha256 length = %d", len(a))
	}
	if Equal(a, Hash("other")) {
		t.Fatal("different inputs must produce different digests")
	}
}

func TestCSRFIsBoundToTheSession(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))

	tok := CSRF(secret, "session-one")
	if tok == "" {
		t.Fatal("csrf token must not be empty")
	}
	if !VerifyCSRF(secret, "session-one", tok) {
		t.Fatal("token must verify for its own session")
	}
	if VerifyCSRF(secret, "session-two", tok) {
		t.Fatal("token must not verify for another session")
	}
	if VerifyCSRF(secret, "session-one", "") {
		t.Fatal("empty token must not verify")
	}
	if VerifyCSRF([]byte(strings.Repeat("z", 32)), "session-one", tok) {
		t.Fatal("token must not verify under another secret")
	}
}

func TestMaskIPIsStableAndNotReversibleLooking(t *testing.T) {
	secret := []byte(strings.Repeat("k", 32))
	a := MaskIP(secret, "203.0.113.7")
	b := MaskIP(secret, "203.0.113.7")
	if !Equal(a, b) {
		t.Fatal("masking must be deterministic")
	}
	if len(a) != 16 {
		t.Fatalf("mask length = %d, want 16", len(a))
	}
	if Equal(a, MaskIP(secret, "203.0.113.8")) {
		t.Fatal("different addresses must mask differently")
	}
}
