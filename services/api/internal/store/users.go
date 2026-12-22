// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// User is an account. PasswordHash never leaves the service layer.
type User struct {
	ID           string
	Email        string
	DisplayName  string
	PasswordHash string
	Role         string
	Status       string
	CreatedAt    time.Time
}

// IsOwner reports whether the account administers the instance.
func (u User) IsOwner() bool { return u.Role == "owner" }

// Active reports whether the account may authenticate.
func (u User) Active() bool { return u.Status == "active" }

// Settings holds per-user preferences.
type Settings struct {
	UnitSystem         string
	Timezone           string
	WeekStartsOn       int16
	Locale             string
	DefaultRestSeconds int32
	EffortScale        string
	SexForLoadModel    *string
	Version            int32
}

// RegisterParams describes a new account.
type RegisterParams struct {
	ID           string
	Email        string
	DisplayName  string
	PasswordHash string
	// InviteHash is required when registration is invite-only. It is the
	// SHA-256 of the code the person typed; the code itself is never stored.
	InviteHash []byte
}

// Register creates an account and its default settings atomically.
//
// The first account becomes the instance owner; later ones become members. A
// table lock serialises registration so two simultaneous first sign-ups cannot
// both claim the owner role.
func (s *Store) Register(ctx context.Context, p RegisterParams) (User, error) {
	var u User

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return u, fmt.Errorf("store: begin register: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, "lock table users in exclusive mode"); err != nil {
		return u, fmt.Errorf("store: lock users: %w", err)
	}

	var inviteID *string
	if p.InviteHash != nil {
		var id string
		err := tx.QueryRow(ctx, `
			select id from invites
			where code_hash = $1 and used_at is null and expires_at > now()
			for update`, p.InviteHash).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return u, ErrInviteInvalid
		}
		if err != nil {
			return u, fmt.Errorf("store: lookup invite: %w", err)
		}
		inviteID = &id
	}

	err = tx.QueryRow(ctx, `
		insert into users (id, email, display_name, password_hash, role)
		values ($1, $2, $3, $4, case when exists (select 1 from users) then 'member' else 'owner' end)
		returning id, email, display_name, password_hash, role, status, created_at`,
		p.ID, strings.TrimSpace(p.Email), strings.TrimSpace(p.DisplayName), p.PasswordHash,
	).Scan(&u.ID, &u.Email, &u.DisplayName, &u.PasswordHash, &u.Role, &u.Status, &u.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return u, ErrConflict
		}
		return u, fmt.Errorf("store: insert user: %w", err)
	}

	if _, err := tx.Exec(ctx, `insert into user_settings (user_id) values ($1)`, u.ID); err != nil {
		return u, fmt.Errorf("store: insert settings: %w", err)
	}

	if inviteID != nil {
		tag, err := tx.Exec(ctx,
			`update invites set used_at = now(), used_by = $1 where id = $2 and used_at is null`,
			u.ID, *inviteID)
		if err != nil {
			return u, fmt.Errorf("store: consume invite: %w", err)
		}
		if tag.RowsAffected() != 1 {
			return u, ErrInviteInvalid
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return u, fmt.Errorf("store: commit register: %w", err)
	}
	return u, nil
}

// UserByEmail looks up an account by its unique, case-insensitive email.
func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return s.scanUser(ctx, `
		select id, email, display_name, password_hash, role, status, created_at
		from users where email = $1`, strings.TrimSpace(email))
}

// UserByID looks up an account by id.
func (s *Store) UserByID(ctx context.Context, id string) (User, error) {
	return s.scanUser(ctx, `
		select id, email, display_name, password_hash, role, status, created_at
		from users where id = $1`, id)
}

func (s *Store) scanUser(ctx context.Context, query string, arg any) (User, error) {
	var u User
	err := s.pool.QueryRow(ctx, query, arg).Scan(
		&u.ID, &u.Email, &u.DisplayName, &u.PasswordHash, &u.Role, &u.Status, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("store: scan user: %w", err)
	}
	return u, nil
}

// CountUsers returns the number of accounts. Used to decide whether an
// instance still needs its owner.
func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `select count(*) from users`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count users: %w", err)
	}
	return n, nil
}

// Settings returns a user's preferences.
func (s *Store) Settings(ctx context.Context, userID string) (Settings, error) {
	var st Settings
	err := s.pool.QueryRow(ctx, `
		select unit_system, timezone, week_starts_on, locale,
		       default_rest_seconds, effort_scale, sex_for_load_model, version
		from user_settings where user_id = $1`, userID).Scan(
		&st.UnitSystem, &st.Timezone, &st.WeekStartsOn, &st.Locale,
		&st.DefaultRestSeconds, &st.EffortScale, &st.SexForLoadModel, &st.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{}, ErrNotFound
	}
	if err != nil {
		return Settings{}, fmt.Errorf("store: scan settings: %w", err)
	}
	return st, nil
}

// UpdateSettingsParams is a full replacement of the mutable preference fields.
type UpdateSettingsParams struct {
	UserID             string
	UnitSystem         string
	Timezone           string
	WeekStartsOn       int16
	Locale             string
	DefaultRestSeconds int32
	EffortScale        string
	SexForLoadModel    *string
	ExpectedVersion    int32
}

// UpdateSettings applies a versioned update.
func (s *Store) UpdateSettings(ctx context.Context, p UpdateSettingsParams) (Settings, error) {
	tag, err := s.pool.Exec(ctx, `
		update user_settings set
			unit_system = $2, timezone = $3, week_starts_on = $4, locale = $5,
			default_rest_seconds = $6, effort_scale = $7, sex_for_load_model = $8,
			updated_at = now(), version = version + 1
		where user_id = $1 and version = $9`,
		p.UserID, p.UnitSystem, p.Timezone, p.WeekStartsOn, p.Locale,
		p.DefaultRestSeconds, p.EffortScale, p.SexForLoadModel, p.ExpectedVersion)
	if err != nil {
		return Settings{}, fmt.Errorf("store: update settings: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := s.Settings(ctx, p.UserID); errors.Is(err, ErrNotFound) {
			return Settings{}, ErrNotFound
		}
		return Settings{}, ErrVersionConflict
	}
	return s.Settings(ctx, p.UserID)
}
