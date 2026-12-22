// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// MuscleVolume is one muscle group's share of a session or a month.
type MuscleVolume struct {
	Muscle   string  `json:"muscle"`
	Sets     int     `json:"sets"`
	VolumeKg float64 `json:"volume_kg"`
	// Share of the total volume, 0..1. Rounded to three decimals so a card can
	// draw a bar without re-deriving it.
	Share float64 `json:"share"`
}

// WorkoutStats is what the summary page and the share cards render. Every number
// is computed here, so the client never reconstructs authoritative totals.
type WorkoutStats struct {
	WorkoutID       string         `json:"workout_id"`
	Name            string         `json:"name"`
	LocalDate       string         `json:"local_date"`
	Status          string         `json:"status"`
	StartedAt       *time.Time     `json:"started_at"`
	EndedAt         *time.Time     `json:"ended_at"`
	DurationSeconds *int64         `json:"duration_seconds"`
	ExerciseCount   int            `json:"exercise_count"`
	SetCount        int            `json:"set_count"`
	WorkingSets     int            `json:"working_sets"`
	RepCount        int            `json:"rep_count"`
	VolumeKg        float64        `json:"volume_kg"`
	Muscles         []MuscleVolume `json:"muscles"`
}

// Qualifying set kinds: warm-ups never count towards volume, matching the rules
// in domain/training.
const qualifyingSets = `s.kind in ('working', 'drop', 'amrap')`

// WorkoutStatsFor computes one session's summary.
func (s *Store) WorkoutStatsFor(ctx context.Context, userID, workoutID string) (WorkoutStats, error) {
	var (
		stats     WorkoutStats
		localDate time.Time
	)

	err := s.pool.QueryRow(ctx, `
		select ws.id, ws.name, ws.local_date, ws.status, ws.started_at, ws.ended_at, ws.duration_seconds
		from workout_sessions ws
		where ws.id = $1 and ws.user_id = $2 and ws.status <> 'discarded'`, workoutID, userID,
	).Scan(&stats.WorkoutID, &stats.Name, &localDate, &stats.Status,
		&stats.StartedAt, &stats.EndedAt, &stats.DurationSeconds)
	if errors.Is(err, pgx.ErrNoRows) {
		return WorkoutStats{}, ErrNotFound
	}
	if err != nil {
		return WorkoutStats{}, fmt.Errorf("store: workout stats: %w", err)
	}
	stats.LocalDate = localDate.Format("2006-01-02")

	// Totals. Completed sets only: a planned set is not work performed. Volume and
	// reps are restricted to qualifying kinds, so a warm-up never inflates either
	// and the two numbers agree with each other.
	if err := s.pool.QueryRow(ctx, `
		select count(distinct we.exercise_id),
		       count(s.id),
		       coalesce(sum(s.reps) filter (where `+qualifyingSets+`), 0)::int,
		       coalesce(sum(s.weight_kg * s.reps) filter (where `+qualifyingSets+`), 0)::float8,
		       count(s.id) filter (where `+qualifyingSets+`)
		from workout_exercises we
		left join workout_sets s on s.workout_exercise_id = we.id and s.is_completed
		where we.workout_session_id = $1`, workoutID,
	).Scan(&stats.ExerciseCount, &stats.SetCount, &stats.RepCount, &stats.VolumeKg, &stats.WorkingSets); err != nil {
		return WorkoutStats{}, fmt.Errorf("store: workout totals: %w", err)
	}

	muscles, err := s.musclesForWorkout(ctx, workoutID)
	if err != nil {
		return WorkoutStats{}, err
	}
	stats.Muscles = muscles
	return stats, nil
}

// musclesForWorkout groups qualifying sets by the exercises' primary muscles,
// falling back to the movement pattern for exercises with no mapping.
func (s *Store) musclesForWorkout(ctx context.Context, workoutID string) ([]MuscleVolume, error) {
	rows, err := s.pool.Query(ctx, `
		select m.muscle,
		       count(*)::int,
		       coalesce(sum(s.weight_kg * s.reps), 0)::float8
		from workout_exercises we
		join exercises e on e.id = we.exercise_id
		join workout_sets s on s.workout_exercise_id = we.id and s.is_completed
		cross join lateral unnest(
			case when cardinality(e.primary_muscles) > 0
				then e.primary_muscles
				else array[coalesce(nullif(e.movement_pattern, ''), 'other')]
			end
		) as m(muscle)
		where we.workout_session_id = $1 and `+qualifyingSets+`
		group by 1
		order by 3 desc, 1`, workoutID)
	if err != nil {
		return nil, fmt.Errorf("store: workout muscles: %w", err)
	}
	defer rows.Close()

	out := make([]MuscleVolume, 0, 8)
	for rows.Next() {
		var m MuscleVolume
		if err := rows.Scan(&m.Muscle, &m.Sets, &m.VolumeKg); err != nil {
			return nil, fmt.Errorf("store: scan muscle: %w", err)
		}
		out = append(out, m)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate muscles: %w", err)
	}
	withShare(out)
	return out, nil
}

// withShare fills the volume share in place.
func withShare(muscles []MuscleVolume) {
	var total float64
	for _, m := range muscles {
		total += m.VolumeKg
	}
	for i := range muscles {
		if total > 0 {
			muscles[i].Share = float64(int64(muscles[i].VolumeKg/total*1000+0.5)) / 1000
		}
	}
}

// MonthlyStats is the month aggregate behind the calendar and recap cards.
type MonthlyStats struct {
	Month           string         `json:"month"`
	Workouts        int            `json:"workouts"`
	ActiveDays      int            `json:"active_days"`
	DurationSeconds int64          `json:"duration_seconds"`
	VolumeKg        float64        `json:"volume_kg"`
	WorkingSets     int            `json:"working_sets"`
	// Days lists the dates with at least one completed session, for the grid.
	Days       []string       `json:"days"`
	TopMuscles []MuscleVolume `json:"top_muscles"`
}

// Monthly work out aggregates one calendar month in the athlete's own time zone,
// so a session that started late at night lands on the right day.
func (s *Store) MonthlyStats(ctx context.Context, userID, month string) (MonthlyStats, error) {
	start, err := time.Parse("2006-01", month)
	if err != nil {
		return MonthlyStats{}, ErrNotFound
	}
	from := start.Format("2006-01-02")
	to := start.AddDate(0, 1, -1).Format("2006-01-02")

	stats := MonthlyStats{Month: month, Days: []string{}}

	if err := s.pool.QueryRow(ctx, `
		select count(*),
		       count(distinct local_date),
		       coalesce(sum(coalesce(duration_seconds, 0)), 0)::bigint,
		       coalesce(sum(volume_kg), 0)::float8,
		       coalesce(sum(working_sets), 0)::int
		from workout_sessions
		where user_id = $1 and status = 'completed'
		  and local_date between $2::date and $3::date`, userID, from, to,
	).Scan(&stats.Workouts, &stats.ActiveDays, &stats.DurationSeconds, &stats.VolumeKg, &stats.WorkingSets); err != nil {
		return MonthlyStats{}, fmt.Errorf("store: monthly totals: %w", err)
	}

	dayRows, err := s.pool.Query(ctx, `
		select distinct local_date
		from workout_sessions
		where user_id = $1 and status = 'completed'
		  and local_date between $2::date and $3::date
		order by 1`, userID, from, to)
	if err != nil {
		return MonthlyStats{}, fmt.Errorf("store: monthly days: %w", err)
	}
	defer dayRows.Close()
	for dayRows.Next() {
		var day time.Time
		if err := dayRows.Scan(&day); err != nil {
			return MonthlyStats{}, fmt.Errorf("store: scan monthly day: %w", err)
		}
		stats.Days = append(stats.Days, day.Format("2006-01-02"))
	}
	if err := dayRows.Err(); err != nil {
		return MonthlyStats{}, fmt.Errorf("store: iterate monthly days: %w", err)
	}

	muscleRows, err := s.pool.Query(ctx, `
		select m.muscle, count(*)::int, coalesce(sum(s.weight_kg * s.reps), 0)::float8
		from workout_sessions ws
		join workout_exercises we on we.workout_session_id = ws.id
		join exercises e on e.id = we.exercise_id
		join workout_sets s on s.workout_exercise_id = we.id and s.is_completed
		cross join lateral unnest(
			case when cardinality(e.primary_muscles) > 0
				then e.primary_muscles
				else array[coalesce(nullif(e.movement_pattern, ''), 'other')]
			end
		) as m(muscle)
		where ws.user_id = $1 and ws.status = 'completed'
		  and ws.local_date between $2::date and $3::date and `+qualifyingSets+`
		group by 1
		order by 3 desc, 1
		limit 6`, userID, from, to)
	if err != nil {
		return MonthlyStats{}, fmt.Errorf("store: monthly muscles: %w", err)
	}
	defer muscleRows.Close()

	stats.TopMuscles = make([]MuscleVolume, 0, 6)
	for muscleRows.Next() {
		var m MuscleVolume
		if err := muscleRows.Scan(&m.Muscle, &m.Sets, &m.VolumeKg); err != nil {
			return MonthlyStats{}, fmt.Errorf("store: scan monthly muscle: %w", err)
		}
		stats.TopMuscles = append(stats.TopMuscles, m)
	}
	if err := muscleRows.Err(); err != nil {
		return MonthlyStats{}, fmt.Errorf("store: iterate monthly muscles: %w", err)
	}
	withShare(stats.TopMuscles)

	return stats, nil
}
