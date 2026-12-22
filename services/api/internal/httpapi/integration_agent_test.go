// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Personal access tokens are how an external agent (Hermes, a script, a phone
// shortcut) reads an account without a database credential or a browser session.
// The tests below are about the boundaries: scope, ownership, revocation and the
// rule that a token can never mint another token.

// doBearer performs a request the way a server-side agent would: no cookies, no
// Origin header, an Authorization header and nothing else.
func doBearer(t *testing.T, h http.Handler, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()

	var reader *bytes.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}

	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// issueToken creates a token through the browser session and returns the clear
// value, which is only ever returned once.
func issueToken(t *testing.T, c *client, name string, scopes []string) string {
	t.Helper()

	rec := c.do(http.MethodPost, "/api/v1/tokens", map[string]any{"name": name, "scopes": scopes})
	wantStatus(t, rec, http.StatusCreated)

	created := decode[service.CreatedAPIToken](t, rec)
	if !strings.HasPrefix(created.Token, "fitos_") {
		t.Fatalf("token = %q, want a fitos_ prefix", created.Token)
	}
	if len(created.Token) < 20 {
		t.Fatalf("token is too short: %d chars", len(created.Token))
	}
	return created.Token
}

func TestReadOnlyTokenCanReadButNotWrite(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	token := issueToken(t, c, "hermes (read)", []string{"read"})

	rec := doBearer(t, h.http, http.MethodGet, "/api/v1/stats/analytics?weeks=4", token, nil)
	wantStatus(t, rec, http.StatusOK)

	// A read token must not be able to change anything.
	rec = doBearer(t, h.http, http.MethodPost, "/api/v1/bodyweight", token, map[string]any{
		"weight_kg": 80,
	})
	wantStatus(t, rec, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), "insufficient_scope") {
		t.Fatalf("body = %s", rec.Body.String())
	}

	// It also must not be able to log a workout.
	rec = doBearer(t, h.http, http.MethodPost, "/api/v1/workouts", token, map[string]any{"name": "token session"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("workout create = %d, want 403", rec.Code)
	}
}

func TestWriteTokenCanWriteAndRead(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	// Write implies read, so the token can do both.
	token := issueToken(t, c, "hermes (write)", []string{"write"})

	rec := doBearer(t, h.http, http.MethodPost, "/api/v1/bodyweight", token, map[string]any{
		"weight_kg": 78.4,
	})
	wantStatus(t, rec, http.StatusCreated)

	rec = doBearer(t, h.http, http.MethodGet, "/api/v1/bodyweight", token, nil)
	wantStatus(t, rec, http.StatusOK)
	entries := decode[struct {
		Entries []store.BodyWeightEntry `json:"entries"`
	}](t, rec)
	if len(entries.Entries) != 1 {
		t.Fatalf("entries = %d, want the one the token wrote", len(entries.Entries))
	}
}

func TestTokenIsOnlyShownOnceAndRevocationIsImmediate(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	token := issueToken(t, c, "laptop", []string{"read"})

	// The list never contains the secret.
	rec := c.do(http.MethodGet, "/api/v1/tokens", nil)
	wantStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), token) {
		t.Fatal("the token list leaked the clear token")
	}
	list := decode[struct {
		Tokens []store.APIToken `json:"tokens"`
	}](t, rec)
	if len(list.Tokens) != 1 {
		t.Fatalf("tokens = %d, want 1", len(list.Tokens))
	}
	if len(list.Tokens[0].TokenLast4) != 4 {
		t.Fatalf("token_last4 = %q", list.Tokens[0].TokenLast4)
	}

	wantStatus(t, doBearer(t, h.http, http.MethodGet, "/api/v1/exercises", token, nil), http.StatusOK)

	rec = c.do(http.MethodDelete, "/api/v1/tokens/"+list.Tokens[0].ID, nil)
	wantStatus(t, rec, http.StatusNoContent)

	rec = doBearer(t, h.http, http.MethodGet, "/api/v1/exercises", token, nil)
	wantStatus(t, rec, http.StatusUnauthorized)
}

func TestTokensCannotManageTokens(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	// A write token passes the scope guard, so the refusal under test is the
	// session-only rule and not a missing scope.
	writeToken := issueToken(t, c, "agent (write)", []string{"write"})

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/tokens"},
		{http.MethodPost, "/api/v1/tokens"},
		{http.MethodDelete, "/api/v1/tokens/00000000-0000-0000-0000-000000000000"},
	} {
		rec := doBearer(t, h.http, route.method, route.path, writeToken, map[string]any{"name": "escalate"})
		wantStatus(t, rec, http.StatusForbidden)
		if !strings.Contains(rec.Body.String(), "session_required") {
			t.Fatalf("%s %s body = %s", route.method, route.path, rec.Body.String())
		}
	}

	// A read-only token is refused even earlier, by the scope guard.
	readToken := issueToken(t, c, "agent (read)", []string{"read"})
	wantStatus(t, doBearer(t, h.http, http.MethodPost, "/api/v1/tokens", readToken,
		map[string]any{"name": "escalate"}), http.StatusForbidden)
}

func TestTokenCannotReachAnotherAccount(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	owner := registerOwner(t, h)
	ownerToken := issueToken(t, owner, "owner agent", []string{"write"})
	wantStatus(t, doBearer(t, h.http, http.MethodPost, "/api/v1/bodyweight", ownerToken,
		map[string]any{"weight_kg": 91}), http.StatusCreated)
	wantStatus(t, doBearer(t, h.http, http.MethodPost, "/api/v1/goals", ownerToken,
		map[string]any{"kind": "strength", "title": "Owner goal"}), http.StatusCreated)

	other := h.client()
	other.register("agent-other@example.com", "Other")
	otherToken := issueToken(t, other, "other agent", []string{"write"})

	rec := doBearer(t, h.http, http.MethodGet, "/api/v1/bodyweight", otherToken, nil)
	wantStatus(t, rec, http.StatusOK)
	if entries := decode[struct {
		Entries []store.BodyWeightEntry `json:"entries"`
	}](t, rec); len(entries.Entries) != 0 {
		t.Fatalf("another account's token saw %d of the owner's entries", len(entries.Entries))
	}

	rec = doBearer(t, h.http, http.MethodGet, "/api/v1/goals", otherToken, nil)
	wantStatus(t, rec, http.StatusOK)
	goals := decode[struct {
		Goals []goalDTO `json:"goals"`
	}](t, rec)
	if len(goals.Goals) != 0 {
		t.Fatalf("another account's token saw %d of the owner's goals", len(goals.Goals))
	}
	if strings.Contains(rec.Body.String(), "Owner goal") {
		t.Fatal("another account's token read the owner's goal title")
	}

	// Writing through the other token lands in the other account, not the owner's.
	wantStatus(t, doBearer(t, h.http, http.MethodPost, "/api/v1/bodyweight", otherToken,
		map[string]any{"weight_kg": 60}), http.StatusCreated)
	rec = doBearer(t, h.http, http.MethodGet, "/api/v1/bodyweight", ownerToken, nil)
	wantStatus(t, rec, http.StatusOK)
	if entries := decode[struct {
		Entries []store.BodyWeightEntry `json:"entries"`
	}](t, rec); len(entries.Entries) != 1 {
		t.Fatalf("the owner sees %d entries, want only the one written with their own token", len(entries.Entries))
	}
}

func TestInvalidOrMalformedTokensAreRefused(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	registerOwner(t, h)

	cases := []struct {
		name   string
		header string
	}{
		{"not a fitos token", "Bearer sk-something-else"},
		{"unknown token", "Bearer fitos_000000000000000000000000000000000000000000000000"},
		{"wrong scheme", "Basic fitos_abc"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/api/v1/exercises", nil)
			req.Header.Set("Authorization", tc.header)
			rec := httptest.NewRecorder()
			h.http.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized {
				t.Fatalf("status = %d, want 401 (%s)", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestTokenCreationValidatesItsInput(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	cases := []struct{ name string; body map[string]any }{
		{"no name", map[string]any{"scopes": []string{"read"}}},
		{"unknown scope", map[string]any{"name": "x", "scopes": []string{"admin"}}},
		{"silly expiry", map[string]any{"name": "x", "expires_in_days": 4000}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := c.do(http.MethodPost, "/api/v1/tokens", tc.body)
			wantStatus(t, rec, http.StatusUnprocessableEntity)
		})
	}

	// Default scope is read-only: the safe default.
	rec := c.do(http.MethodPost, "/api/v1/tokens", map[string]any{"name": "default"})
	wantStatus(t, rec, http.StatusCreated)
	created := decode[service.CreatedAPIToken](t, rec)
	if len(created.Scopes) != 1 || created.Scopes[0] != "read" {
		t.Fatalf("default scopes = %v, want [read]", created.Scopes)
	}
}

func TestExpiredTokenIsRefused(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	token := issueToken(t, c, "short lived", []string{"read"})

	userID := mustUserID(t, c)
	if _, err := h.store.Pool().Exec(t.Context(),
		`update api_tokens set expires_at = now() - interval '1 minute' where user_id = $1`, userID); err != nil {
		t.Fatalf("expire token: %v", err)
	}

	wantStatus(t, doBearer(t, h.http, http.MethodGet, "/api/v1/exercises", token, nil), http.StatusUnauthorized)
}
