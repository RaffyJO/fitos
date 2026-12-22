// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// ErrWorkoutTransition means the requested state change is not allowed from the
// session's current status (e.g. pausing a finished workout).
var ErrWorkoutTransition = errors.New("store: invalid workout state transition")

// ErrActiveWorkoutExists means the account already has a live session. It is
// returned with the existing session so the client can resume it instead.
var ErrActiveWorkoutExists = errors.New("store: a workout is already in progress")

// ActiveWorkoutConflict carries the session that blocked a start.
type ActiveWorkoutConflict struct {
	WorkoutID string
	Status    string
}

func (e *ActiveWorkoutConflict) Error() string {
	return fmt.Sprintf("store: a workout is already %s (%s)", e.Status, e.WorkoutID)
}

func (e *ActiveWorkoutConflict) Is(target error) bool { return target == ErrActiveWorkoutExists }

// timerFields completes a session's clock projection.
//
// The database keeps the truth; this is arithmetic on values it already holds.
// Segment start comes from the database clock and the comparison uses the same
// clock as `server_now`, so a client only has to add its own tick.
func timerFields(status string, accumulated int64, segmentStart *time.Time, durationSeconds *int64, now time.Time) (int64, time.Time) {
	elapsed := accumulated

	switch status {
	case "in_progress":
		if segmentStart != nil {
			if extra := now.Sub(*segmentStart); extra > 0 {
				elapsed += int64(extra / time.Second)
			}
		}
	case "completed":
		if durationSeconds != nil {
			elapsed = *durationSeconds
		}
	}
	if elapsed < 0 {
		elapsed = 0
	}
	return elapsed, now
}

// ActiveWorkout returns the live session, if there is one. ErrNotFound means the
// account is not training right now.
func (s *Store) ActiveWorkout(ctx context.Context, userID string) (Workout, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		select id from workout_sessions
		where user_id = $1 and status in ('in_progress', 'paused')
		limit 1`, userID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workout{}, ErrNotFound
	}
	if err != nil {
		return Workout{}, fmt.Errorf("store: find active workout: %w", err)
	}
	return s.GetWorkout(ctx, userID, id)
}

// PauseWorkout stops the clock. It is a single statement, so two concurrent
// pauses cannot both add time.
func (s *Store) PauseWorkout(ctx context.Context, userID, workoutID string) (Workout, error) {
	_, err := s.pool.Exec(ctx, `
		update workout_sessions
		set status = 'paused',
		    accumulated_active_seconds = accumulated_active_seconds
		      + greatest(0, floor(extract(epoch from (now() - active_segment_started_at))))::bigint,
		    paused_at = now(),
		    active_segment_started_at = null,
		    updated_at = now(),
		    version = version + 1
		where id = $1 and user_id = $2 and status = 'in_progress'
		  and active_segment_started_at is not null`, workoutID, userID)
	if err != nil {
		return Workout{}, fmt.Errorf("store: pause workout: %w", err)
	}
	return s.afterTransition(ctx, userID, workoutID, "paused")
}

// ResumeWorkout starts a new active segment.
func (s *Store) ResumeWorkout(ctx context.Context, userID, workoutID string) (Workout, error) {
	_, err := s.pool.Exec(ctx, `
		update workout_sessions
		set status = 'in_progress',
		    active_segment_started_at = now(),
		    paused_at = null,
		    updated_at = now(),
		    version = version + 1
		where id = $1 and user_id = $2 and status = 'paused'`, workoutID, userID)
	if err != nil {
		return Workout{}, fmt.Errorf("store: resume workout: %w", err)
	}
	return s.afterTransition(ctx, userID, workoutID, "in_progress")
}

// FinishWorkout closes the session and freezes its duration.
//
// Idempotent: finishing an already completed workout returns it unchanged, so a
// double click or a retried request cannot double-count or move the end time.
func (s *Store) FinishWorkout(ctx context.Context, userID, workoutID string) (Workout, error) {
	_, err := s.pool.Exec(ctx, `
		update workout_sessions
		set duration_seconds = accumulated_active_seconds
		      + case
		          when status = 'in_progress' and active_segment_started_at is not null
		            then greatest(0, floor(extract(epoch from (now() - active_segment_started_at))))::bigint
		          else 0
		        end,
		    ended_at = now(),
		    status = 'completed',
		    paused_at = null,
		    active_segment_started_at = null,
		    updated_at = now(),
		    version = version + 1
		where id = $1 and user_id = $2 and status in ('in_progress', 'paused')`, workoutID, userID)
	if err != nil {
		return Workout{}, fmt.Errorf("store: finish workout: %w", err)
	}

	workout, err := s.GetWorkout(ctx, userID, workoutID)
	if err != nil {
		return Workout{}, err
	}
	if workout.Status == "completed" {
		return workout, nil
	}
	return Workout{}, ErrWorkoutTransition
}

// DiscardWorkout abandons a live session. The row is kept with status
// 'discarded' so its history stays auditable, and it stops counting anywhere.
func (s *Store) DiscardWorkout(ctx context.Context, userID, workoutID string) (Workout, error) {
	_, err := s.pool.Exec(ctx, `
		update workout_sessions
		set status = 'discarded',
		    duration_seconds = accumulated_active_seconds
		      + case
		          when status = 'in_progress' and active_segment_started_at is not null
		            then greatest(0, floor(extract(epoch from (now() - active_segment_started_at))))::bigint
		          else 0
		        end,
		    ended_at = now(),
		    paused_at = null,
		    active_segment_started_at = null,
		    updated_at = now(),
		    version = version + 1
		where id = $1 and user_id = $2 and status in ('in_progress', 'paused')`, workoutID, userID)
	if err != nil {
		return Workout{}, fmt.Errorf("store: discard workout: %w", err)
	}
	return s.afterTransition(ctx, userID, workoutID, "discarded")
}

// afterTransition reloads the row and reports whether the expected status was
// actually reached. A no-op update means the session was in another state.
func (s *Store) afterTransition(ctx context.Context, userID, workoutID, want string) (Workout, error) {
	workout, err := s.GetWorkout(ctx, userID, workoutID)
	if err != nil {
		return Workout{}, err
	}
	if workout.Status != want {
		return Workout{}, ErrWorkoutTransition
	}
	return workout, nil
}

// isUniqueViolation reports a duplicate key error on the given constraint.
func isUniqueViolation(err error, constraint string) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == constraint
}
