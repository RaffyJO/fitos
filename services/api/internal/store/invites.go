// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"
)

// Invite is a single-use registration code. The code itself is never stored.
type Invite struct {
	ID        string
	Label     string
	CreatedAt time.Time
	ExpiresAt time.Time
	UsedAt    *time.Time
}

// CreateInviteParams describes a new invite.
type CreateInviteParams struct {
	ID        string
	CodeHash  []byte
	Label     string
	CreatedBy string
	ExpiresAt time.Time
}

// CreateInvite stores an invite scoped to its creator.
func (s *Store) CreateInvite(ctx context.Context, p CreateInviteParams) (Invite, error) {
	var inv Invite
	err := s.pool.QueryRow(ctx, `
		insert into invites (id, code_hash, label, created_by, expires_at)
		values ($1, $2, $3, $4, $5)
		returning id, coalesce(label, ''), created_at, expires_at, used_at`,
		p.ID, p.CodeHash, nullIfEmpty(p.Label), p.CreatedBy, p.ExpiresAt,
	).Scan(&inv.ID, &inv.Label, &inv.CreatedAt, &inv.ExpiresAt, &inv.UsedAt)
	if err != nil {
		return Invite{}, fmt.Errorf("store: insert invite: %w", err)
	}
	return inv, nil
}

// ListInvites returns the invites created by one account, newest first.
func (s *Store) ListInvites(ctx context.Context, createdBy string) ([]Invite, error) {
	rows, err := s.pool.Query(ctx, `
		select id, coalesce(label, ''), created_at, expires_at, used_at
		from invites where created_by = $1
		order by created_at desc limit 200`, createdBy)
	if err != nil {
		return nil, fmt.Errorf("store: list invites: %w", err)
	}
	defer rows.Close()

	out := make([]Invite, 0, 8)
	for rows.Next() {
		var inv Invite
		if err := rows.Scan(&inv.ID, &inv.Label, &inv.CreatedAt, &inv.ExpiresAt, &inv.UsedAt); err != nil {
			return nil, fmt.Errorf("store: scan invite: %w", err)
		}
		out = append(out, inv)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate invites: %w", err)
	}
	return out, nil
}

// DeleteInvite revokes an unused invite. It is owner-scoped: an invite created
// by someone else is reported as not found.
func (s *Store) DeleteInvite(ctx context.Context, createdBy, inviteID string) error {
	tag, err := s.pool.Exec(ctx,
		`delete from invites where id = $1 and created_by = $2 and used_at is null`,
		inviteID, createdBy)
	if err != nil {
		return fmt.Errorf("store: delete invite: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// InviteValid reports whether a code digest is currently redeemable. It exists
// so the UI can fail fast; Register re-checks under a lock.
func (s *Store) InviteValid(ctx context.Context, codeHash []byte) (bool, error) {
	var ok bool
	err := s.pool.QueryRow(ctx, `
		select exists (
			select 1 from invites
			where code_hash = $1 and used_at is null and expires_at > now()
		)`, codeHash).Scan(&ok)
	if err != nil {
		return false, fmt.Errorf("store: check invite: %w", err)
	}
	return ok, nil
}

// CountOpenInvites returns how many unused, unexpired invites exist.
func (s *Store) CountOpenInvites(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`select count(*) from invites where used_at is null and expires_at > now()`).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count invites: %w", err)
	}
	return n, nil
}
