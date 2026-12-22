// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"
)

// makeJWT builds an unsigned JWT-shaped token with the given exp claim, which is
// all FitOS ever reads from one.
func makeJWT(t *testing.T, exp int64) string {
	t.Helper()
	header := base64.RawURLEncoding.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`))
	payload, err := json.Marshal(map[string]any{"exp": exp, "sub": "athlete"})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return header + "." + base64.RawURLEncoding.EncodeToString(payload) + ".signature-part"
}

func TestParseTokenBodyReadsABareJWT(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)
	exp := now.Add(20 * time.Hour).Unix()

	// Garmin returns the token as the response body, possibly with a newline.
	token, err := parseTokenBody([]byte(makeJWT(t, exp)+"\n"), now)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if !strings.HasPrefix(token.Value, "eyJ") {
		t.Fatalf("token = %q, want the raw JWT", token.Value)
	}
	if !token.ExpiresAt.Equal(time.Unix(exp, 0).UTC()) {
		t.Fatalf("expiry = %v, want the JWT exp claim %v", token.ExpiresAt, time.Unix(exp, 0).UTC())
	}
}

func TestParseTokenBodyFallsBackToTwentyFourHours(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)

	// An opaque token without a JWT structure is still usable; the FAQ's 24h
	// lifetime applies.
	token, err := parseTokenBody([]byte("opaque-bearer-token-value-1234567890"), now)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if token.Value != "opaque-bearer-token-value-1234567890" {
		t.Fatalf("token = %q", token.Value)
	}
	if got := token.ExpiresAt.Sub(now); got != 24*time.Hour {
		t.Fatalf("lifetime = %v, want 24h", got)
	}
}

func TestParseTokenBodyIgnoresImplausibleExpiry(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)

	// A claim far in the future must not be trusted.
	future, err := parseTokenBody([]byte(makeJWT(t, now.Add(365*24*time.Hour).Unix())), now)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := future.ExpiresAt.Sub(now); got != 24*time.Hour {
		t.Fatalf("lifetime = %v, want the 24h fallback", got)
	}

	// Nor must one in the past.
	past, err := parseTokenBody([]byte(makeJWT(t, now.Add(-time.Hour).Unix())), now)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if got := past.ExpiresAt.Sub(now); got != 24*time.Hour {
		t.Fatalf("lifetime = %v, want the 24h fallback", got)
	}
}

func TestParseTokenBodyAcceptsAJSONEnvelope(t *testing.T) {
	now := time.Date(2026, 10, 27, 9, 0, 0, 0, time.UTC)

	token, err := parseTokenBody([]byte(`{"access_token":"wrapped-token-value-123456","expires_in":3600}`), now)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if token.Value != "wrapped-token-value-123456" {
		t.Fatalf("token = %q", token.Value)
	}
	if got := token.ExpiresAt.Sub(now); got != time.Hour {
		t.Fatalf("lifetime = %v, want 1h", got)
	}
}

func TestParseTokenBodyRejectsNonTokens(t *testing.T) {
	now := time.Now()

	cases := map[string]string{
		"empty":       "",
		"whitespace":  "   \n\t ",
		"html error":  "<html><body>Not Found</body></html>",
		"prose":       "Your request could not be processed at this time",
		"too short":   "abc",
		"json no key": `{"message":"nope"}`,
	}

	for name, body := range cases {
		if _, err := parseTokenBody([]byte(body), now); err == nil {
			t.Errorf("%s: expected an error", name)
		} else if !IsUnsupported(err) {
			t.Errorf("%s: err = %v, want unsupported", name, err)
		}
	}
}

func TestJWTExpiryIgnoresMalformedPayloads(t *testing.T) {
	if _, ok := jwtExpiry("not-a-jwt"); ok {
		t.Fatal("a non-JWT must not yield an expiry")
	}
	if _, ok := jwtExpiry("aaa.!!!not-base64!!!.ccc"); ok {
		t.Fatal("an undecodable payload must not yield an expiry")
	}
	if _, ok := jwtExpiry("aaa." + base64.RawURLEncoding.EncodeToString([]byte(`{"sub":"x"}`)) + ".ccc"); ok {
		t.Fatal("a payload without exp must not yield an expiry")
	}
}
