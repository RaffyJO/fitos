// SPDX-License-Identifier: AGPL-3.0-or-later

// Package migrate applies forward-only, versioned SQL migrations.
//
// Design notes:
//   - One advisory lock means two API replicas starting at once cannot race.
//   - Every migration runs in its own transaction, so a failure leaves no
//     partially applied schema.
//   - Checksums are recorded and verified: editing an applied migration is an
//     error, not a silent divergence.
package migrate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"log/slog"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// advisoryLockKey is an arbitrary constant that identifies FitOS migrations.
const advisoryLockKey int64 = 0x6669_746F_7301

// Migration is one versioned SQL file.
type Migration struct {
	Version  int
	Name     string
	SQL      string
	Checksum string
}

// Load reads and validates every *.sql file in fsys.
func Load(fsys fs.FS) ([]Migration, error) {
	entries, err := fs.Glob(fsys, "*.sql")
	if err != nil {
		return nil, fmt.Errorf("migrate: list: %w", err)
	}
	if len(entries) == 0 {
		return nil, fmt.Errorf("migrate: no migrations found")
	}
	seen := make(map[int]string, len(entries))
	out := make([]Migration, 0, len(entries))
	for _, name := range entries {
		version, label, err := parseName(name)
		if err != nil {
			return nil, err
		}
		if prev, dup := seen[version]; dup {
			return nil, fmt.Errorf("migrate: duplicate version %d in %q and %q", version, prev, name)
		}
		seen[version] = name

		body, err := fs.ReadFile(fsys, name)
		if err != nil {
			return nil, fmt.Errorf("migrate: read %s: %w", name, err)
		}
		if strings.TrimSpace(string(body)) == "" {
			return nil, fmt.Errorf("migrate: %s is empty", name)
		}
		sum := sha256.Sum256(body)
		out = append(out, Migration{
			Version:  version,
			Name:     label,
			SQL:      string(body),
			Checksum: hex.EncodeToString(sum[:]),
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Version < out[j].Version })
	return out, nil
}

func parseName(name string) (int, string, error) {
	base := strings.TrimSuffix(name, ".sql")
	prefix, label, ok := strings.Cut(base, "_")
	if !ok || label == "" {
		return 0, "", fmt.Errorf("migrate: %q must be named NNNN_description.sql", name)
	}
	v, err := strconv.Atoi(prefix)
	if err != nil || v <= 0 {
		return 0, "", fmt.Errorf("migrate: %q has a non-numeric version", name)
	}
	return v, strings.ReplaceAll(label, "_", " "), nil
}

// Result reports what a run did.
type Result struct {
	Applied []int
	Skipped []int
}

// Up applies every pending migration. It is safe to call concurrently.
func Up(ctx context.Context, pool *pgxpool.Pool, fsys fs.FS, log *slog.Logger) (Result, error) {
	var res Result

	migrations, err := Load(fsys)
	if err != nil {
		return res, err
	}

	conn, err := pool.Acquire(ctx)
	if err != nil {
		return res, fmt.Errorf("migrate: acquire connection: %w", err)
	}
	defer conn.Release()

	if _, err := conn.Exec(ctx, "select pg_advisory_lock($1)", advisoryLockKey); err != nil {
		return res, fmt.Errorf("migrate: acquire advisory lock: %w", err)
	}
	defer func() {
		// Best effort: the lock is released when the session ends anyway.
		if _, err := conn.Exec(context.WithoutCancel(ctx), "select pg_advisory_unlock($1)", advisoryLockKey); err != nil {
			log.Warn("migrate: releasing advisory lock failed", slog.Any("error", err))
		}
	}()

	if _, err := conn.Exec(ctx, `
		create table if not exists schema_migrations (
			version    integer primary key,
			name       text not null,
			checksum   text not null,
			applied_at timestamptz not null default now()
		)`); err != nil {
		return res, fmt.Errorf("migrate: create schema_migrations: %w", err)
	}

	applied, err := appliedChecksums(ctx, conn)
	if err != nil {
		return res, err
	}

	for _, m := range migrations {
		if existing, ok := applied[m.Version]; ok {
			if existing != m.Checksum {
				return res, fmt.Errorf(
					"migrate: migration %04d_%s was modified after being applied (checksum %s, expected %s)",
					m.Version, m.Name, m.Checksum, existing)
			}
			res.Skipped = append(res.Skipped, m.Version)
			continue
		}

		tx, err := conn.Begin(ctx)
		if err != nil {
			return res, fmt.Errorf("migrate: begin %04d: %w", m.Version, err)
		}
		if _, err := tx.Exec(ctx, m.SQL); err != nil {
			_ = tx.Rollback(ctx)
			return res, fmt.Errorf("migrate: apply %04d_%s: %w", m.Version, m.Name, err)
		}
		if _, err := tx.Exec(ctx,
			"insert into schema_migrations (version, name, checksum) values ($1, $2, $3)",
			m.Version, m.Name, m.Checksum); err != nil {
			_ = tx.Rollback(ctx)
			return res, fmt.Errorf("migrate: record %04d: %w", m.Version, err)
		}
		if err := tx.Commit(ctx); err != nil {
			return res, fmt.Errorf("migrate: commit %04d: %w", m.Version, err)
		}
		res.Applied = append(res.Applied, m.Version)
		log.Info("migration applied", slog.Int("version", m.Version), slog.String("name", m.Name))
	}

	return res, nil
}

func appliedChecksums(ctx context.Context, conn *pgxpool.Conn) (map[int]string, error) {
	rows, err := conn.Query(ctx, "select version, checksum from schema_migrations")
	if err != nil {
		return nil, fmt.Errorf("migrate: read schema_migrations: %w", err)
	}
	defer rows.Close()

	out := make(map[int]string)
	for rows.Next() {
		var version int
		var checksum string
		if err := rows.Scan(&version, &checksum); err != nil {
			return nil, fmt.Errorf("migrate: scan schema_migrations: %w", err)
		}
		out[version] = checksum
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("migrate: iterate schema_migrations: %w", err)
	}
	return out, nil
}
