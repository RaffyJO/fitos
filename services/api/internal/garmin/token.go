// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

import (
	"encoding/base64"
	"encoding/json"
	"strings"
	"time"
)

// The token endpoint's response body is **not JSON**. Garmin's own reference
// client (github.com/garmin/connect-personal-api-python, auth.py, linked from the
// Personal API FAQ) reads it as plain text:
//
//	access_token = response.text.strip()
//	token = BearerToken(access_token=access_token, expires_at=_jwt_expiration(access_token))
//
// and sends `Accept: */*` on that call. Requesting `application/json` makes the
// gateway answer 406 Not Acceptable, because it has no JSON representation to
// offer. That is exactly the failure FitOS hit against the real endpoint.
//
// The JSON-envelope branch below is kept as a defensive fallback: if Garmin ever
// wraps the token, we still work, and an unrecognisable body is rejected rather
// than stored.

// parseTokenBody turns a token response body into a Token.
func parseTokenBody(raw []byte, now time.Time) (Token, error) {
	text := strings.TrimSpace(string(raw))
	if text == "" {
		return Token{}, &Error{
			Kind:    KindUnsupported,
			Op:      "token",
			Message: "token endpoint returned an empty body",
		}
	}

	// Fallback: a JSON envelope, if one ever appears. A JSON body that does not
	// carry a token is rejected outright — it must not be mistaken for a token.
	if strings.HasPrefix(text, "{") {
		var parsed tokenResponse
		if err := json.Unmarshal([]byte(text), &parsed); err == nil {
			if value := parsed.token(); value != "" {
				expires := now.Add(24 * time.Hour)
				if ttl, ok := parsed.ttl(); ok && ttl > 0 {
					expires = now.Add(time.Duration(ttl) * time.Second)
				}
				return Token{Value: value, ExpiresAt: expires}, nil
			}
		}
		return Token{}, &Error{
			Kind:    KindUnsupported,
			Op:      "token",
			Message: "token response was JSON without an access token field",
		}
	}

	// The documented shape: the body is the bearer token itself.
	if !looksLikeToken(text) {
		return Token{}, &Error{
			Kind:    KindUnsupported,
			Op:      "token",
			Message: "token response was neither a JWT nor a recognised JSON envelope",
		}
	}

	// The FAQ states a 24-hour lifetime. The JWT's own exp claim is more precise
	// when present; implausible values fall back to the documented 24 hours.
	expires := now.Add(24 * time.Hour)
	if exp, ok := jwtExpiry(text); ok && exp.After(now.Add(time.Minute)) && exp.Before(now.Add(72*time.Hour)) {
		expires = exp
	}
	return Token{Value: text, ExpiresAt: expires}, nil
}

// looksLikeToken rejects an HTML error page or any multi-line body served with a
// 200 status. A bearer token is a single opaque string without markup.
func looksLikeToken(s string) bool {
	if len(s) < 20 || len(s) > 8192 {
		return false
	}
	return !strings.ContainsAny(s, " \t\r\n<>\"{}")
}

// jwtExpiry reads the `exp` claim without verifying the signature. Verification
// is Garmin's job; FitOS only needs to know when to throw the token away.
func jwtExpiry(token string) (time.Time, bool) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return time.Time{}, false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		if payload, err = base64.StdEncoding.DecodeString(parts[1]); err != nil {
			return time.Time{}, false
		}
	}
	var claims struct {
		Exp int64 `json:"exp"`
	}
	if err := json.Unmarshal(payload, &claims); err != nil || claims.Exp <= 0 {
		return time.Time{}, false
	}
	return time.Unix(claims.Exp, 0).UTC(), true
}
