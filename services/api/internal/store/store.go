// SPDX-License-Identifier: AGPL-3.0-or-later

// Package store is the only place that talks SQL. Every method that returns
// user-owned data takes an explicit user id and includes it in the predicate
// (docs/decisions.md D1, docs/security.md §3.4).
package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Sentinel errors mapped to HTTP responses by the service layer.
var (
	// ErrNotFound means the row does not exist, or does not belong to the caller.
	// The two cases are deliberately indistinguishable.
	ErrNotFound = errors.New("store: not found")

	// ErrConflict means a uniqueness constraint was violated.
	ErrConflict = errors.New("store: conflict")

	// ErrInviteInvalid means the invite code is unknown, used or expired.
	ErrInviteInvalid = errors.New("store: invite invalid")

	// ErrVersionConflict means an optimistic-lock precondition failed.
	ErrVersionConflict = errors.New("store: version conflict")
)

// Store wraps a pgx connection pool.
type Store struct {
	pool *pgxpool.Pool
}

// Open creates a pool and verifies connectivity.
func Open(ctx context.Context, dsn string) (*Store, error) {
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("store: parse database url: %w", err)
	}
	cfg.MaxConns = 10
	cfg.MinConns = 1
	cfg.MaxConnLifetime = time.Hour
	cfg.MaxConnIdleTime = 15 * time.Minute

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: connect: %w", err)
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("store: ping: %w", err)
	}
	return &Store{pool: pool}, nil
}

// Close releases all connections.
func (s *Store) Close() { s.pool.Close() }

// Ping verifies the database is reachable. Used by /readyz.
func (s *Store) Ping(ctx context.Context) error { return s.pool.Ping(ctx) }

// Pool exposes the pool for migrations and tests.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }
