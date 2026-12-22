// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/secretbox"
	"github.com/fitos-app/fitos/services/api/internal/crypto/token"
	"github.com/fitos-app/fitos/services/api/internal/migrate"
	"github.com/fitos-app/fitos/services/api/internal/platform/logging"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
	"github.com/fitos-app/fitos/services/api/migrations"
)

const (
	testOrigin    = "http://localhost:5173"
	testPassword  = "correct-horse-battery"
	testCookie    = "fitos_session"
	testCSRFName  = "fitos_csrf"
	testSecret    = "test-secret-that-is-at-least-32-bytes!!"
)

type harness struct {
	t      *testing.T
	store  *store.Store
	cfg    *config.Config
	http   *gin.Engine
	garmin *service.GarminService
	ai     *service.AIService
}

// newHarness connects to TEST_DATABASE_URL, migrates and clears user data.
// Tests are skipped (not failed) when no database is configured.
func newHarness(t *testing.T, mode config.RegistrationMode) *harness {
	t.Helper()
	return newHarnessWith(t, mode, nil)
}

// newHarnessWith lets a test adjust configuration before the router is built.
func newHarnessWith(t *testing.T, mode config.RegistrationMode, mutate func(*config.Config)) *harness {
	t.Helper()

	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL is not set; skipping database-backed test")
	}

	ctx := context.Background()
	st, err := store.Open(ctx, dsn)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(st.Close)

	log := logging.New(io.Discard, slog.LevelError)
	if _, err := migrate.Up(ctx, st.Pool(), migrations.FS, log); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Users cascade to every user-owned row (settings, sessions, invites,
	// custom exercises, routines, sessions, sets, body weight). The shared
	// seed catalogue has user_id = null and survives.
	if _, err := st.Pool().Exec(ctx, `delete from audit_log`); err != nil {
		t.Fatalf("reset audit_log: %v", err)
	}
	// Jobs are cross-test state: they have no user foreign key.
	if _, err := st.Pool().Exec(ctx, `delete from jobs`); err != nil {
		t.Fatalf("reset jobs: %v", err)
	}
	if _, err := st.Pool().Exec(ctx, `delete from users`); err != nil {
		t.Fatalf("reset users: %v", err)
	}

	cfg := &config.Config{
		AppEnv:           "test",
		HTTPAddr:         ":0",
		PublicURL:        testOrigin,
		DatabaseURL:      dsn,
		SessionSecret:    []byte(testSecret),
		SessionTTL:       time.Hour,
		RegistrationMode: mode,
		LogLevel:         slog.LevelError,
		ShutdownTimeout:  time.Second,
		AuthRateLimit:    1000,
		SecureCookies:    false,
		CookieName:       testCookie,
		CSRFCookieName:   testCSRFName,
	}

	if mutate != nil {
		mutate(cfg)
	}

	auth := service.NewAuth(st, cfg, log)

	var keys *secretbox.Keyring
	if cfg.GarminEnabled || cfg.AIEnabled {
		keys, err = secretbox.LoadKeyring(cfg.EncryptionKey, cfg.EncryptionKeyID)
		if err != nil {
			t.Fatalf("keyring: %v", err)
		}
	}
	garminService := service.NewGarminService(st, cfg, log, keys)
	aiService := service.NewAIService(st, cfg, log, keys, Version)

	router, err := NewRouter(cfg, log, st, auth, garminService, aiService)
	if err != nil {
		t.Fatalf("router: %v", err)
	}

	return &harness{t: t, store: st, cfg: cfg, http: router, garmin: garminService, ai: aiService}
}

// ---------------------------------------------------------------- client

type client struct {
	t        *testing.T
	h        http.Handler
	cookies  map[string]string
	csrf     string
	omitCSRF bool
	origin   string
}

func (h *harness) client() *client {
	return &client{t: h.t, h: h.http, cookies: map[string]string{}, origin: testOrigin}
}

func (c *client) do(method, path string, body any) *httptest.ResponseRecorder {
	c.t.Helper()

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			c.t.Fatalf("marshal body: %v", err)
		}
		reader = bytes.NewReader(raw)
	}

	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	for name, value := range c.cookies {
		req.AddCookie(&http.Cookie{Name: name, Value: value})
	}
	if isUnsafeMethod(method) && !c.omitCSRF && c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}

	rec := httptest.NewRecorder()
	c.h.ServeHTTP(rec, req)

	for _, cookie := range rec.Result().Cookies() {
		if cookie.MaxAge < 0 {
			delete(c.cookies, cookie.Name)
			continue
		}
		c.cookies[cookie.Name] = cookie.Value
		if cookie.Name == testCSRFName {
			c.csrf = cookie.Value
		}
	}
	return rec
}

func (c *client) register(email, displayName string) *httptest.ResponseRecorder {
	return c.do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":        email,
		"display_name": displayName,
		"password":     testPassword,
	})
}

func (c *client) login(email, password string) *httptest.ResponseRecorder {
	return c.do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    email,
		"password": password,
	})
}

func (c *client) me() *httptest.ResponseRecorder {
	return c.do(http.MethodGet, "/api/v1/auth/me", nil)
}

// ---------------------------------------------------------------- helpers

func decode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var out T
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %q: %v", rec.Body.String(), err)
	}
	return out
}

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, want, rec.Body.String())
	}
}

func problemCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	return decode[Problem](t, rec).Code
}

// ---------------------------------------------------------------- tests

func TestHealthAndReadiness(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := h.client()

	rec := c.do(http.MethodGet, "/healthz", nil)
	wantStatus(t, rec, http.StatusOK)

	rec = c.do(http.MethodGet, "/readyz", nil)
	wantStatus(t, rec, http.StatusOK)
	if got := decode[map[string]any](t, rec); got["database"] != "ok" {
		t.Fatalf("readyz body = %v", got)
	}
}

func TestMigrationsAreIdempotent(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	res, err := migrate.Up(context.Background(), h.store.Pool(), migrations.FS,
		logging.New(io.Discard, slog.LevelError))
	if err != nil {
		t.Fatalf("second migration run: %v", err)
	}
	if len(res.Applied) != 0 {
		t.Fatalf("second run applied %v, want nothing", res.Applied)
	}
	if len(res.Skipped) == 0 {
		t.Fatal("expected the existing migrations to be reported as skipped")
	}
}

func TestFirstUserBecomesOwnerSecondBecomesMember(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	first := h.client()
	wantStatus(t, first.register("owner@example.com", "Owner"), http.StatusCreated)
	if got := decode[struct {
		User userDTO `json:"user"`
	}](t, first.do(http.MethodGet, "/api/v1/auth/me", nil)); got.User.Role != "owner" {
		t.Fatalf("first user role = %q, want owner", got.User.Role)
	}

	second := h.client()
	wantStatus(t, second.register("member@example.com", "Member"), http.StatusCreated)
	me := decode[meResponse](t, second.me())
	wantStatus(t, second.me(), http.StatusOK)
	if me.User.Role != "member" {
		t.Fatalf("second user role = %q, want member", me.User.Role)
	}
	if me.Settings.Version != 1 {
		t.Fatalf("settings version = %d, want 1", me.Settings.Version)
	}
}

func TestRegistrationRejectsDuplicateEmail(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	wantStatus(t, c.register("dup@example.com", "Dup"), http.StatusCreated)

	other := h.client()
	rec := other.register("DUP@example.com", "Dup Two") // case-insensitive
	wantStatus(t, rec, http.StatusConflict)
	if code := problemCode(t, rec); code != "email_taken" {
		t.Fatalf("code = %q", code)
	}
}

func TestRegistrationValidatesInput(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	rec := h.client().do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":        "not-an-email",
		"display_name": "",
		"password":     "short",
	})
	wantStatus(t, rec, http.StatusUnprocessableEntity)

	problem := decode[Problem](t, rec)
	if problem.Code != "validation_failed" {
		t.Fatalf("code = %q", problem.Code)
	}
	if len(problem.Errors) < 3 {
		t.Fatalf("expected at least 3 field errors, got %v", problem.Errors)
	}
}

func TestLoginRejectsWrongPassword(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	wantStatus(t, h.client().register("login@example.com", "Login"), http.StatusCreated)

	rec := h.client().login("login@example.com", "definitely-not-it")
	wantStatus(t, rec, http.StatusUnauthorized)
	if code := problemCode(t, rec); code != "invalid_credentials" {
		t.Fatalf("code = %q", code)
	}

	rec = h.client().login("nobody@example.com", "definitely-not-it")
	wantStatus(t, rec, http.StatusUnauthorized)
	if code := problemCode(t, rec); code != "invalid_credentials" {
		t.Fatalf("unknown account must return the same error, got %q", code)
	}
}

func TestLoginSucceedsAndSessionCookieIsHttpOnly(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	wantStatus(t, h.client().register("cookie@example.com", "Cookie"), http.StatusCreated)

	c := h.client()
	rec := c.login("cookie@example.com", testPassword)
	wantStatus(t, rec, http.StatusOK)

	var session, csrf *http.Cookie
	for _, cookie := range rec.Result().Cookies() {
		switch cookie.Name {
		case testCookie:
			session = cookie
		case testCSRFName:
			csrf = cookie
		}
	}
	if session == nil || csrf == nil {
		t.Fatalf("expected both cookies, got %v", rec.Result().Cookies())
	}
	if !session.HttpOnly {
		t.Error("the session cookie must be HttpOnly")
	}
	if session.SameSite != http.SameSiteLaxMode {
		t.Errorf("session SameSite = %v, want Lax", session.SameSite)
	}
	if csrf.HttpOnly {
		t.Error("the CSRF cookie must be readable by the SPA")
	}
	if session.Path != "/" {
		t.Errorf("cookie path = %q, want /", session.Path)
	}
}

func TestMeRequiresAuthentication(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	rec := h.client().me()
	wantStatus(t, rec, http.StatusUnauthorized)
	if code := problemCode(t, rec); code != "authentication_required" {
		t.Fatalf("code = %q", code)
	}
}

func TestForgedSessionCookieIsRejected(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	c.cookies[testCookie] = "not-a-real-token"
	wantStatus(t, c.me(), http.StatusUnauthorized)
}

func TestExpiredSessionIsRejected(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	wantStatus(t, c.register("expired@example.com", "Expired"), http.StatusCreated)
	user := decode[meResponse](t, c.me()).User

	raw := "expired-session-token"
	if err := h.store.CreateSession(context.Background(), store.CreateSessionParams{
		ID:        "11111111-1111-1111-1111-111111111111",
		UserID:    user.ID,
		TokenHash: token.Hash(raw),
		ExpiresAt: time.Now().Add(-time.Minute),
	}); err != nil {
		t.Fatalf("insert expired session: %v", err)
	}

	expired := h.client()
	expired.cookies[testCookie] = raw
	wantStatus(t, expired.me(), http.StatusUnauthorized)
}

func TestLogoutRevokesTheSession(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	wantStatus(t, c.register("logout@example.com", "Logout"), http.StatusCreated)
	wantStatus(t, c.me(), http.StatusOK)

	wantStatus(t, c.do(http.MethodPost, "/api/v1/auth/logout", nil), http.StatusNoContent)
	wantStatus(t, c.me(), http.StatusUnauthorized)
}

func TestLogoutAllRevokesEverySession(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	first := h.client()
	wantStatus(t, first.register("both@example.com", "Both"), http.StatusCreated)

	second := h.client()
	wantStatus(t, second.login("both@example.com", testPassword), http.StatusOK)
	wantStatus(t, first.me(), http.StatusOK)
	wantStatus(t, second.me(), http.StatusOK)

	wantStatus(t, first.do(http.MethodPost, "/api/v1/auth/logout-all", nil), http.StatusNoContent)
	wantStatus(t, first.me(), http.StatusUnauthorized)
	wantStatus(t, second.me(), http.StatusUnauthorized)
}

func TestCSRFIsRequiredForAuthenticatedWrites(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	wantStatus(t, c.register("csrf@example.com", "CSRF"), http.StatusCreated)
	me := decode[meResponse](t, c.me())

	c.omitCSRF = true
	rec := c.do(http.MethodPatch, "/api/v1/me/settings", map[string]any{
		"unit_system": "imperial",
		"version":     me.Settings.Version,
	})
	wantStatus(t, rec, http.StatusForbidden)
	if code := problemCode(t, rec); code != "csrf_failed" {
		t.Fatalf("code = %q", code)
	}

	c.omitCSRF = false
	rec = c.do(http.MethodPatch, "/api/v1/me/settings", map[string]any{
		"unit_system": "imperial",
		"version":     me.Settings.Version,
	})
	wantStatus(t, rec, http.StatusOK)
}

func TestCrossOriginWriteIsRejected(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	c.origin = "https://evil.example"
	rec := c.register("cross@example.com", "Cross")
	wantStatus(t, rec, http.StatusForbidden)
	if code := problemCode(t, rec); code != "origin_rejected" {
		t.Fatalf("code = %q", code)
	}
}

func TestSettingsUpdateIsVersioned(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	wantStatus(t, c.register("version@example.com", "Version"), http.StatusCreated)
	me := decode[meResponse](t, c.me())

	rec := c.do(http.MethodPatch, "/api/v1/me/settings", map[string]any{
		"unit_system": "imperial",
		"version":     me.Settings.Version,
	})
	wantStatus(t, rec, http.StatusOK)
	updated := decode[settingsDTO](t, rec)
	if updated.UnitSystem != "imperial" || updated.Version != me.Settings.Version+1 {
		t.Fatalf("unexpected settings after update: %+v", updated)
	}

	// Replaying the old version must conflict rather than overwrite.
	rec = c.do(http.MethodPatch, "/api/v1/me/settings", map[string]any{
		"unit_system": "metric",
		"version":     me.Settings.Version,
	})
	wantStatus(t, rec, http.StatusConflict)
	if code := problemCode(t, rec); code != "version_conflict" {
		t.Fatalf("code = %q", code)
	}
}

func TestSettingsRejectInvalidTimezone(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	c := h.client()
	wantStatus(t, c.register("tz@example.com", "TZ"), http.StatusCreated)
	me := decode[meResponse](t, c.me())

	rec := c.do(http.MethodPatch, "/api/v1/me/settings", map[string]any{
		"timezone": "Mars/Olympus_Mons",
		"version":  me.Settings.Version,
	})
	wantStatus(t, rec, http.StatusUnprocessableEntity)

	rec = c.do(http.MethodPatch, "/api/v1/me/settings", map[string]any{
		"timezone": "Asia/Jakarta",
		"version":  me.Settings.Version,
	})
	wantStatus(t, rec, http.StatusOK)
}

func TestInviteModeRequiresAValidSingleUseCode(t *testing.T) {
	h := newHarness(t, config.RegistrationInvite)

	owner := h.client()
	wantStatus(t, owner.register("owner@example.com", "Owner"), http.StatusCreated) // bootstrap needs no invite

	stranger := h.client()
	rec := stranger.register("stranger@example.com", "Stranger")
	wantStatus(t, rec, http.StatusForbidden)
	if code := problemCode(t, rec); code != "invite_required" {
		t.Fatalf("code = %q", code)
	}

	rec = owner.do(http.MethodPost, "/api/v1/admin/invites", map[string]any{
		"label":           "for Sam",
		"expires_in_days": 7,
	})
	wantStatus(t, rec, http.StatusCreated)
	created := decode[struct {
		Invite inviteDTO `json:"invite"`
		Code   string    `json:"code"`
	}](t, rec)
	if len(created.Code) != 32 {
		t.Fatalf("invite code length = %d, want 32 hex characters", len(created.Code))
	}
	// The plaintext code must never be stored.
	var stored []byte
	if err := h.store.Pool().QueryRow(context.Background(),
		`select code_hash from invites where id = $1`, created.Invite.ID).Scan(&stored); err != nil {
		t.Fatalf("read invite hash: %v", err)
	}
	if bytes.Contains(stored, []byte(created.Code)) {
		t.Fatal("the invite code must be stored hashed, not in plain text")
	}

	rec = stranger.do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":        "stranger@example.com",
		"display_name": "Stranger",
		"password":     testPassword,
		"invite_code":  created.Code,
	})
	wantStatus(t, rec, http.StatusCreated)

	// The same code cannot be redeemed twice.
	reuse := h.client().do(http.MethodPost, "/api/v1/auth/register", map[string]string{
		"email":        "third@example.com",
		"display_name": "Third",
		"password":     testPassword,
		"invite_code":  created.Code,
	})
	wantStatus(t, reuse, http.StatusForbidden)
	if code := problemCode(t, reuse); code != "invite_invalid" {
		t.Fatalf("code = %q", code)
	}
}

func TestClosedRegistrationRefusesNewAccountsButAllowsBootstrap(t *testing.T) {
	h := newHarness(t, config.RegistrationClosed)

	wantStatus(t, h.client().register("first@example.com", "First"), http.StatusCreated)

	rec := h.client().register("second@example.com", "Second")
	wantStatus(t, rec, http.StatusForbidden)
	if code := problemCode(t, rec); code != "registration_closed" {
		t.Fatalf("code = %q", code)
	}
}

func TestMembersCannotReachAdminRoutes(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	owner := h.client()
	wantStatus(t, owner.register("owner@example.com", "Owner"), http.StatusCreated)

	member := h.client()
	wantStatus(t, member.register("member@example.com", "Member"), http.StatusCreated)

	for _, route := range []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/api/v1/admin/invites"},
		{http.MethodPost, "/api/v1/admin/invites"},
		{http.MethodDelete, "/api/v1/admin/invites/11111111-1111-1111-1111-111111111111"},
	} {
		rec := member.do(route.method, route.path, map[string]any{})
		if rec.Code != http.StatusNotFound {
			t.Errorf("%s %s as member = %d, want 404", route.method, route.path, rec.Code)
		}
	}
}

func TestCustomExercisesAreIsolatedBetweenAccounts(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	alice := h.client()
	wantStatus(t, alice.register("alice@example.com", "Alice"), http.StatusCreated)
	aliceUser := decode[meResponse](t, alice.me()).User

	if _, err := h.store.Pool().Exec(context.Background(), `
		insert into exercises (user_id, slug, name, category, source, license)
		values ($1, 'alice-secret-lift', 'Alice Secret Lift', 'strength', 'custom', 'AGPL-3.0-or-later')`,
		aliceUser.ID); err != nil {
		t.Fatalf("insert custom exercise: %v", err)
	}

	bob := h.client()
	wantStatus(t, bob.register("bob@example.com", "Bob"), http.StatusCreated)

	listFor := func(c *client) []store.Exercise {
		rec := c.do(http.MethodGet, "/api/v1/exercises?q=alice", nil)
		wantStatus(t, rec, http.StatusOK)
		return decode[struct {
			Exercises []store.Exercise `json:"exercises"`
		}](t, rec).Exercises
	}

	if got := listFor(alice); len(got) != 1 {
		t.Fatalf("alice sees %d of her own exercises, want 1", len(got))
	}
	if got := listFor(bob); len(got) != 0 {
		t.Fatalf("bob sees %d of alice's exercises, want 0", len(got))
	}

	// The shared catalogue is visible to both.
	rec := bob.do(http.MethodGet, "/api/v1/exercises?q=squat", nil)
	wantStatus(t, rec, http.StatusOK)
	shared := decode[struct {
		Count int `json:"count"`
	}](t, rec)
	if shared.Count == 0 {
		t.Fatal("the shared catalogue must be visible to every account")
	}
}

func TestUnknownRouteAndMethodUseProblemDocuments(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := h.client()

	rec := c.do(http.MethodGet, "/api/v1/does-not-exist", nil)
	wantStatus(t, rec, http.StatusNotFound)

	rec = c.do(http.MethodDelete, "/api/v1/config", nil)
	wantStatus(t, rec, http.StatusMethodNotAllowed)
}

func TestPublicConfigExposesFlagsButNoSecrets(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	rec := h.client().do(http.MethodGet, "/api/v1/config", nil)
	wantStatus(t, rec, http.StatusOK)

	body := rec.Body.String()
	for _, forbidden := range []string{"secret", "password", "database"} {
		if bytes.Contains(bytes.ToLower(rec.Body.Bytes()), []byte(forbidden)) {
			t.Errorf("public config leaked %q: %s", forbidden, body)
		}
	}

	cfgPayload := decode[map[string]any](t, rec)
	if cfgPayload["garmin_enabled"] != false || cfgPayload["ai_enabled"] != false {
		t.Fatalf("feature flags must default to false, got %v", cfgPayload)
	}
}

func TestUnknownJSONFieldsAreRejected(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	rec := h.client().do(http.MethodPost, "/api/v1/auth/login", map[string]string{
		"email":    "a@b.co",
		"password": "whatever",
		"admin":    "true", // typo or probe: must not be ignored
	})
	wantStatus(t, rec, http.StatusBadRequest)
	if code := problemCode(t, rec); code != "invalid_json" {
		t.Fatalf("code = %q", code)
	}
}
