// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"fmt"
)

// AuditEvent is one entry in the operator-visible activity log.
type AuditEvent struct {
	UserID   *string
	Action   string
	Entity   string
	EntityID string
	IPHash   []byte
	Meta     map[string]any
}

// Audit appends an event. Audit failures are returned so callers can decide
// whether they matter; authentication paths log and continue rather than fail
// a login because the log insert failed.
func (s *Store) Audit(ctx context.Context, e AuditEvent) error {
	meta := e.Meta
	if meta == nil {
		meta = map[string]any{}
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return fmt.Errorf("store: marshal audit meta: %w", err)
	}
	if _, err := s.pool.Exec(ctx, `
		insert into audit_log (user_id, action, entity, entity_id, ip_hash, meta)
		values ($1, $2, $3, $4, $5, $6::jsonb)`,
		e.UserID, e.Action, nullIfEmpty(e.Entity), nullIfEmpty(e.EntityID), e.IPHash, raw); err != nil {
		return fmt.Errorf("store: insert audit: %w", err)
	}
	return nil
}
