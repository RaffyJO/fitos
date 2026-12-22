// SPDX-License-Identifier: AGPL-3.0-or-later

// Package service holds business logic. Handlers stay thin; rules live here.
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/password"
	"github.com/fitos-app/fitos/services/api/internal/crypto/token"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Sentinel errors the HTTP layer maps to status codes.
var (
	ErrInvalidCredentials = errors.New("service: invalid credentials")
	ErrRegistrationClosed = errors.New("service: registration closed")
	ErrInviteRequired     = errors.New("service: invite required")
	ErrInviteInvalid      = errors.New("service: invite invalid")
	ErrEmailTaken         = errors.New("service: email taken")
)

// ValidationError carries per-field messages for a 422 response.
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for k, v := range e.Fields {
		parts = append(parts, k+": "+v)
	}
	return "validation: " + strings.Join(parts, "; ")
}

// RequestMeta is the request context recorded with a session.
type RequestMeta struct {
	IP        string
	UserAgent string
}

// Result is a successful authentication.
type Result struct {
	User      store.User
	Token     string
	CSRF      string
	ExpiresAt time.Time
}

// Auth implements registration, login and logout.
type Auth struct {
	store *store.Store
	cfg   *config.Config
	log   *slog.Logger
	now   func() time.Time
}

// NewAuth wires the authentication service.
func NewAuth(st *store.Store, cfg *config.Config, log *slog.Logger) *Auth {
	return &Auth{store: st, cfg: cfg, log: log, now: time.Now}
}

// RegisterInput is the payload of a registration request.
type RegisterInput struct {
	Email       string
	DisplayName string
	Password    string
	InviteCode  string
}

// Register creates an account and signs it in.
func (a *Auth) Register(ctx context.Context, in RegisterInput, meta RequestMeta) (Result, error) {
	in.Email = strings.TrimSpace(in.Email)
	in.DisplayName = strings.TrimSpace(in.DisplayName)

	if err := validateRegistration(in); err != nil {
		return Result{}, err
	}

	count, err := a.store.CountUsers(ctx)
	if err != nil {
		return Result{}, err
	}

	if a.cfg.RegistrationMode == config.RegistrationClosed && count > 0 {
		return Result{}, ErrRegistrationClosed
	}

	// The first account bootstraps the instance and never needs an invite;
	// otherwise an invite-mode instance could never be set up.
	needInvite := a.cfg.RegistrationMode == config.RegistrationInvite && count > 0

	var inviteHash []byte
	if needInvite {
		if strings.TrimSpace(in.InviteCode) == "" {
			return Result{}, ErrInviteRequired
		}
		inviteHash = token.Hash(strings.TrimSpace(in.InviteCode))
	}

	hash, err := password.Hash(in.Password)
	if err != nil {
		return Result{}, fmt.Errorf("service: hash password: %w", err)
	}

	user, err := a.store.Register(ctx, store.RegisterParams{
		ID:           uuid.NewString(),
		Email:        in.Email,
		DisplayName:  in.DisplayName,
		PasswordHash: hash,
		InviteHash:   inviteHash,
	})
	switch {
	case errors.Is(err, store.ErrConflict):
		return Result{}, ErrEmailTaken
	case errors.Is(err, store.ErrInviteInvalid):
		return Result{}, ErrInviteInvalid
	case err != nil:
		return Result{}, err
	}

	a.audit(ctx, &user.ID, "auth.register", "user", user.ID, meta, map[string]any{"role": user.Role})
	return a.startSession(ctx, user, meta)
}

// LoginInput is the payload of a login request.
type LoginInput struct {
	Email    string
	Password string
}

// Login verifies credentials and starts a session.
func (a *Auth) Login(ctx context.Context, in LoginInput, meta RequestMeta) (Result, error) {
	in.Email = strings.TrimSpace(in.Email)

	user, err := a.store.UserByEmail(ctx, in.Email)
	if errors.Is(err, store.ErrNotFound) {
		// Burn the same work as a real check so timing does not reveal
		// whether the address is registered.
		password.VerifyDummy(in.Password)
		a.audit(ctx, nil, "auth.login_failed", "user", "", meta, map[string]any{"reason": "unknown_email"})
		return Result{}, ErrInvalidCredentials
	}
	if err != nil {
		return Result{}, err
	}

	if err := password.Verify(user.PasswordHash, in.Password); err != nil {
		a.audit(ctx, &user.ID, "auth.login_failed", "user", user.ID, meta, map[string]any{"reason": "bad_password"})
		return Result{}, ErrInvalidCredentials
	}
	if !user.Active() {
		a.audit(ctx, &user.ID, "auth.login_failed", "user", user.ID, meta, map[string]any{"reason": "inactive"})
		return Result{}, ErrInvalidCredentials
	}

	return a.startSession(ctx, user, meta)
}

// Logout revokes one session by its raw token.
func (a *Auth) Logout(ctx context.Context, rawToken string, meta RequestMeta) error {
	if rawToken == "" {
		return nil
	}
	if err := a.store.RevokeSessionByTokenHash(ctx, token.Hash(rawToken)); err != nil {
		return err
	}
	a.audit(ctx, nil, "auth.logout", "session", "", meta, nil)
	return nil
}

// LogoutAll revokes every session of an account.
func (a *Auth) LogoutAll(ctx context.Context, userID string, meta RequestMeta) (int64, error) {
	n, err := a.store.RevokeAllSessions(ctx, userID)
	if err != nil {
		return 0, err
	}
	a.audit(ctx, &userID, "auth.logout_all", "user", userID, meta, map[string]any{"revoked": n})
	return n, nil
}

func (a *Auth) startSession(ctx context.Context, user store.User, meta RequestMeta) (Result, error) {
	raw, err := token.Random(32)
	if err != nil {
		return Result{}, err
	}
	expires := a.now().UTC().Add(a.cfg.SessionTTL)

	if err := a.store.CreateSession(ctx, store.CreateSessionParams{
		ID:        uuid.NewString(),
		UserID:    user.ID,
		TokenHash: token.Hash(raw),
		UserAgent: truncate(meta.UserAgent, 512),
		IPHash:    token.MaskIP(a.cfg.SessionSecret, meta.IP),
		ExpiresAt: expires,
	}); err != nil {
		return Result{}, err
	}

	a.audit(ctx, &user.ID, "auth.login", "user", user.ID, meta, nil)

	return Result{
		User:      user,
		Token:     raw,
		CSRF:      token.CSRF(a.cfg.SessionSecret, raw),
		ExpiresAt: expires,
	}, nil
}

func (a *Auth) audit(ctx context.Context, userID *string, action, entity, entityID string, meta RequestMeta, extra map[string]any) {
	if extra == nil {
		extra = map[string]any{}
	}
	extra["ip"] = meta.IP
	err := a.store.Audit(ctx, store.AuditEvent{
		UserID:   userID,
		Action:   action,
		Entity:   entity,
		EntityID: entityID,
		IPHash:   token.MaskIP(a.cfg.SessionSecret, meta.IP),
		Meta:     extra,
	})
	if err != nil {
		// Never fail an authentication flow because the audit insert failed,
		// but make it visible in the log.
		a.log.Error("audit write failed", slog.String("action", action), slog.Any("error", err))
	}
}

func validateRegistration(in RegisterInput) error {
	fields := map[string]string{}

	if _, err := mail.ParseAddress(in.Email); err != nil || strings.ContainsAny(in.Email, " <>") {
		fields["email"] = "enter a valid email address"
	}
	if len(in.Email) > 254 {
		fields["email"] = "email is too long"
	}
	if n := len([]rune(in.DisplayName)); n < 1 || n > 80 {
		fields["display_name"] = "must be between 1 and 80 characters"
	}
	if err := ValidatePassword(in.Password, in.Email, in.DisplayName); err != nil {
		fields["password"] = err.Error()
	}
	if len(fields) > 0 {
		return &ValidationError{Fields: fields}
	}
	return nil
}

// MinPasswordLength is the enforced minimum.
const MinPasswordLength = 12

// ValidatePassword applies the documented policy.
func ValidatePassword(pw, email, displayName string) error {
	if len(pw) < MinPasswordLength {
		return fmt.Errorf("must be at least %d characters", MinPasswordLength)
	}
	if len(pw) > 256 {
		return errors.New("must be at most 256 characters")
	}
	lower := strings.ToLower(pw)
	normalized := strings.ReplaceAll(lower, " ", "")
	if email != "" && normalized == strings.ToLower(strings.ReplaceAll(email, " ", "")) {
		return errors.New("must not be your email address")
	}
	if displayName != "" && normalized == strings.ToLower(strings.ReplaceAll(displayName, " ", "")) {
		return errors.New("must not be your display name")
	}
	if isSingleRepeatedRune(pw) {
		return errors.New("must not repeat a single character")
	}
	return nil
}

func isSingleRepeatedRune(s string) bool {
	runes := []rune(s)
	if len(runes) == 0 {
		return false
	}
	for _, r := range runes {
		if r != runes[0] {
			return false
		}
	}
	return true
}

func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max]
}
