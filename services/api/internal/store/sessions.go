// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Session is a server-side login record joined with its account.
type Session struct {
	ID         string
	UserID     string
	ExpiresAt  time.Time
	LastSeenAt time.Time
	User       User
}

// CreateSessionParams describes a new login record.
type CreateSessionParams struct {
	ID        string
	UserID    string
	TokenHash []byte
	UserAgent string
	IPHash    []byte
	ExpiresAt time.Time
}

// CreateSession stores a session. Only the token digest is persisted.
func (s *Store) CreateSession(ctx context.Context, p CreateSessionParams) error {
	_, err := s.pool.Exec(ctx, `
		insert into user_sessions (id, user_id, token_hash, user_agent, ip_hash, expires_at)
		values ($1, $2, $3, $4, $5, $6)`,
		p.ID, p.UserID, p.TokenHash, nullIfEmpty(p.UserAgent), p.IPHash, p.ExpiresAt)
	if err != nil {
		return fmt.Errorf("store: insert session: %w", err)
	}
	return nil
}

// SessionByTokenHash returns a live session for the given digest.
func (s *Store) SessionByTokenHash(ctx context.Context, hash []byte) (Session, error) {
	var ses Session
	err := s.pool.QueryRow(ctx, `
		select s.id, s.user_id, s.expires_at, s.last_seen_at,
		       u.id, u.email, u.display_name, u.password_hash, u.role, u.status, u.created_at
		from user_sessions s
		join users u on u.id = s.user_id
		where s.token_hash = $1
		  and s.revoked_at is null
		  and s.expires_at > now()
		  and u.status = 'active'`, hash).Scan(
		&ses.ID, &ses.UserID, &ses.ExpiresAt, &ses.LastSeenAt,
		&ses.User.ID, &ses.User.Email, &ses.User.DisplayName, &ses.User.PasswordHash,
		&ses.User.Role, &ses.User.Status, &ses.User.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, fmt.Errorf("store: scan session: %w", err)
	}
	return ses, nil
}

// TouchSession records activity on a session.
func (s *Store) TouchSession(ctx context.Context, id string) error {
	if _, err := s.pool.Exec(ctx,
		`update user_sessions set last_seen_at = now() where id = $1`, id); err != nil {
		return fmt.Errorf("store: touch session: %w", err)
	}
	return nil
}

// RevokeSessionByTokenHash signs one session out.
func (s *Store) RevokeSessionByTokenHash(ctx context.Context, hash []byte) error {
	if _, err := s.pool.Exec(ctx,
		`update user_sessions set revoked_at = now() where token_hash = $1 and revoked_at is null`,
		hash); err != nil {
		return fmt.Errorf("store: revoke session: %w", err)
	}
	return nil
}

// RevokeAllSessions signs every session of an account out.
func (s *Store) RevokeAllSessions(ctx context.Context, userID string) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`update user_sessions set revoked_at = now() where user_id = $1 and revoked_at is null`, userID)
	if err != nil {
		return 0, fmt.Errorf("store: revoke all sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

// DeleteExpiredSessions removes records that can no longer authenticate.
func (s *Store) DeleteExpiredSessions(ctx context.Context) (int64, error) {
	tag, err := s.pool.Exec(ctx,
		`delete from user_sessions where expires_at < now() - interval '7 days' or revoked_at < now() - interval '7 days'`)
	if err != nil {
		return 0, fmt.Errorf("store: delete expired sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
