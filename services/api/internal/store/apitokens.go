// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// APIToken is a scoped personal access token. The token itself is never stored,
// only its SHA-256 digest and the last four characters for recognition.
type APIToken struct {
	ID         string     `json:"id"`
	Name       string     `json:"name"`
	TokenLast4 string     `json:"token_last4"`
	Scopes     []string   `json:"scopes"`
	CreatedAt  time.Time  `json:"created_at"`
	LastUsedAt *time.Time `json:"last_used_at"`
	ExpiresAt  *time.Time `json:"expires_at"`
	RevokedAt  *time.Time `json:"revoked_at"`
}

// CreateAPIToken stores a hashed token.
func (s *Store) CreateAPIToken(ctx context.Context, userID, name string, hash []byte, last4 string, scopes []string, expiresAt *time.Time) (APIToken, error) {
	var out APIToken
	err := s.pool.QueryRow(ctx, `
		insert into api_tokens (user_id, name, token_hash, token_last4, scopes, expires_at)
		values ($1, $2, $3, $4, $5, $6)
		returning id, name, token_last4, scopes, created_at, last_used_at, expires_at, revoked_at`,
		userID, name, hash, last4, scopes, expiresAt,
	).Scan(&out.ID, &out.Name, &out.TokenLast4, &out.Scopes, &out.CreatedAt,
		&out.LastUsedAt, &out.ExpiresAt, &out.RevokedAt)
	if err != nil {
		return APIToken{}, fmt.Errorf("store: create api token: %w", err)
	}
	return out, nil
}

// ListAPITokens returns an account's tokens, newest first. Revoked tokens are
// included so the list doubles as an audit trail.
func (s *Store) ListAPITokens(ctx context.Context, userID string) ([]APIToken, error) {
	rows, err := s.pool.Query(ctx, `
		select id, name, token_last4, scopes, created_at, last_used_at, expires_at, revoked_at
		from api_tokens where user_id = $1
		order by created_at desc`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list api tokens: %w", err)
	}
	defer rows.Close()

	out := make([]APIToken, 0, 8)
	for rows.Next() {
		var t APIToken
		if err := rows.Scan(&t.ID, &t.Name, &t.TokenLast4, &t.Scopes, &t.CreatedAt,
			&t.LastUsedAt, &t.ExpiresAt, &t.RevokedAt); err != nil {
			return nil, fmt.Errorf("store: scan api token: %w", err)
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// CountActiveAPITokens is used to enforce a per-account cap.
func (s *Store) CountActiveAPITokens(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `
		select count(*) from api_tokens
		where user_id = $1 and revoked_at is null
		  and (expires_at is null or expires_at > now())`, userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count api tokens: %w", err)
	}
	return n, nil
}

// RevokeAPIToken marks a token unusable. The row stays for the audit trail.
func (s *Store) RevokeAPIToken(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx, `
		update api_tokens set revoked_at = now()
		where id = $1 and user_id = $2 and revoked_at is null`, id, userID)
	if err != nil {
		return fmt.Errorf("store: revoke api token: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// APITokenByHash resolves a presented token to its owner. Revoked, expired and
// disabled-account tokens are reported as not found: the caller turns that into a
// single 401 so the response does not distinguish the cases.
func (s *Store) APITokenByHash(ctx context.Context, hash []byte) (APIToken, User, error) {
	var (
		t    APIToken
		user User
	)
	err := s.pool.QueryRow(ctx, `
		select t.id, t.name, t.token_last4, t.scopes, t.created_at, t.last_used_at, t.expires_at, t.revoked_at,
		       u.id, u.email, u.display_name, u.password_hash, u.role, u.status, u.created_at
		from api_tokens t
		join users u on u.id = t.user_id
		where t.token_hash = $1
		  and t.revoked_at is null
		  and (t.expires_at is null or t.expires_at > now())
		  and u.status = 'active'`, hash,
	).Scan(&t.ID, &t.Name, &t.TokenLast4, &t.Scopes, &t.CreatedAt, &t.LastUsedAt, &t.ExpiresAt, &t.RevokedAt,
		&user.ID, &user.Email, &user.DisplayName, &user.PasswordHash, &user.Role, &user.Status, &user.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIToken{}, User{}, ErrNotFound
	}
	if err != nil {
		return APIToken{}, User{}, fmt.Errorf("store: api token lookup: %w", err)
	}
	return t, user, nil
}

// TouchAPIToken records use of a token.
func (s *Store) TouchAPIToken(ctx context.Context, id string) error {
	if _, err := s.pool.Exec(ctx, `update api_tokens set last_used_at = now() where id = $1`, id); err != nil {
		return fmt.Errorf("store: touch api token: %w", err)
	}
	return nil
}
