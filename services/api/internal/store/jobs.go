// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Job is a claimed unit of background work.
type Job struct {
	ID          string
	Kind        string
	Payload     map[string]any
	Attempts    int
	MaxAttempts int
}

// EnqueueJobs adds a job unless an equivalent one is already queued or running.
// payloadKey is the field used for that equality check (for example user_id), so
// ten clicks on "sync now" produce one job.
func (s *Store) EnqueueJob(ctx context.Context, kind string, payload map[string]any, runAfter time.Time, payloadKey string) (string, error) {
	if payload == nil {
		payload = map[string]any{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("store: marshal job payload: %w", err)
	}

	var id string
	err = s.pool.QueryRow(ctx, `
		insert into jobs (kind, payload, run_after)
		select $1, $2::jsonb, $3
		where not exists (
			select 1 from jobs
			where kind = $1
			  and status in ('queued', 'running')
			  and ($4 = '' or payload->>$4 = $2::jsonb->>$4)
		)
		returning id`, kind, raw, runAfter, payloadKey).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		// Already queued: report the existing one.
		err = s.pool.QueryRow(ctx, `
			select id from jobs
			where kind = $1 and status in ('queued', 'running')
			  and ($2 = '' or payload->>$2 = $3::jsonb->>$2)
			order by created_at desc limit 1`, kind, payloadKey, raw).Scan(&id)
		if err != nil {
			return "", fmt.Errorf("store: find existing job: %w", err)
		}
		return id, nil
	}
	if err != nil {
		return "", fmt.Errorf("store: enqueue job: %w", err)
	}
	return id, nil
}

// ClaimJob takes the next ready job. SKIP LOCKED means two workers never take
// the same row.
func (s *Store) ClaimJob(ctx context.Context, workerID string) (*Job, error) {
	var job Job
	var payload []byte

	err := s.pool.QueryRow(ctx, `
		update jobs set
			status = 'running',
			locked_at = now(),
			locked_by = $1,
			attempts = attempts + 1,
			updated_at = now()
		where id = (
			select id from jobs
			where status = 'queued' and run_after <= now()
			order by run_after
			limit 1
			for update skip locked
		)
		returning id, kind, payload, attempts, max_attempts`, workerID,
	).Scan(&job.ID, &job.Kind, &payload, &job.Attempts, &job.MaxAttempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("store: claim job: %w", err)
	}

	if err := json.Unmarshal(payload, &job.Payload); err != nil {
		job.Payload = map[string]any{}
	}
	return &job, nil
}

// CompleteJob marks a job succeeded.
func (s *Store) CompleteJob(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `
		update jobs set status = 'succeeded', updated_at = now(), last_error = null
		where id = $1`, id)
	if err != nil {
		return fmt.Errorf("store: complete job: %w", err)
	}
	return nil
}

// FailJob re-queues a job with a delay, or gives up after max_attempts.
func (s *Store) FailJob(ctx context.Context, id, message string, retryAfter time.Duration) error {
	if retryAfter <= 0 {
		retryAfter = time.Minute
	}
	_, err := s.pool.Exec(ctx, `
		update jobs set
			status = case when attempts >= max_attempts then 'failed' else 'queued' end,
			run_after = case when attempts >= max_attempts then run_after else now() + $3::interval end,
			locked_at = null,
			locked_by = null,
			last_error = $2,
			updated_at = now()
		where id = $1`, id, message, retryAfter.String())
	if err != nil {
		return fmt.Errorf("store: fail job: %w", err)
	}
	return nil
}

// RequeueStaleJobs releases jobs whose worker died holding them.
func (s *Store) RequeueStaleJobs(ctx context.Context, olderThan time.Duration) (int64, error) {
	tag, err := s.pool.Exec(ctx, `
		update jobs set status = 'queued', locked_at = null, locked_by = null, updated_at = now()
		where status = 'running' and locked_at < now() - $1::interval`, olderThan.String())
	if err != nil {
		return 0, fmt.Errorf("store: requeue stale jobs: %w", err)
	}
	return tag.RowsAffected(), nil
}

// ConnectionsDueForSync returns connections the scheduler should refresh.
func (s *Store) ConnectionsDueForSync(ctx context.Context, olderThan time.Duration) ([]GarminConnection, error) {
	rows, err := s.pool.Query(ctx, `
		select id, user_id, status
		from garmin_connections
		where is_active
		  and status in ('connected', 'error')
		  and (last_synced_at is null or last_synced_at < now() - $1::interval)
		order by last_synced_at nulls first
		limit 100`, olderThan.String())
	if err != nil {
		return nil, fmt.Errorf("store: connections due: %w", err)
	}
	defer rows.Close()

	var out []GarminConnection
	for rows.Next() {
		var c GarminConnection
		if err := rows.Scan(&c.ID, &c.UserID, &c.Status); err != nil {
			return nil, fmt.Errorf("store: scan due connection: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
