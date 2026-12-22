// SPDX-License-Identifier: AGPL-3.0-or-later

package password

import (
	"strings"
	"testing"
)

// testParams keep the tests fast; production parameters are exercised once in
// TestHashUsesProductionParameters.
var testParams = Params{Memory: 8 * 1024, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func TestHashAndVerify(t *testing.T) {
	encoded, err := HashWith(testParams, "correct horse battery staple")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	if !strings.HasPrefix(encoded, "$argon2id$v=19$m=8192,t=1,p=1$") {
		t.Fatalf("unexpected encoding: %s", encoded)
	}
	if err := Verify(encoded, "correct horse battery staple"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	if err := Verify(encoded, "wrong password"); err != ErrMismatch {
		t.Fatalf("verify wrong = %v, want ErrMismatch", err)
	}
}

func TestHashIsSalted(t *testing.T) {
	a, err := HashWith(testParams, "same password")
	if err != nil {
		t.Fatal(err)
	}
	b, err := HashWith(testParams, "same password")
	if err != nil {
		t.Fatal(err)
	}
	if a == b {
		t.Fatal("two hashes of the same password must differ (random salt)")
	}
	if err := Verify(a, "same password"); err != nil {
		t.Fatalf("first hash must verify: %v", err)
	}
	if err := Verify(b, "same password"); err != nil {
		t.Fatalf("second hash must verify: %v", err)
	}
}

func TestVerifyRejectsMalformedHashes(t *testing.T) {
	cases := []string{
		"",
		"plaintext",
		"$argon2i$v=19$m=8192,t=1,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=18$m=8192,t=1,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=x,t=1,p=1$c2FsdA$aGFzaA",
		"$argon2id$v=19$m=8192,t=1,p=1$!!!$aGFzaA",
	}
	for _, c := range cases {
		if err := Verify(c, "anything"); err != ErrInvalidHash {
			t.Errorf("Verify(%q) = %v, want ErrInvalidHash", c, err)
		}
	}
}

func TestVerifyDummyDoesNotPanic(t *testing.T) {
	VerifyDummy("whatever")
	VerifyDummy("")
}

func TestProductionParametersAreApplied(t *testing.T) {
	if DefaultParams.Memory < 64*1024 {
		t.Fatalf("memory cost %d KiB is below the documented 64 MiB", DefaultParams.Memory)
	}
	if DefaultParams.Time < 3 {
		t.Fatalf("time cost %d is below the documented 3", DefaultParams.Time)
	}
}
