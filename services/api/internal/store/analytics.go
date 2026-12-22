// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
)

// Analytics builds the dashboard snapshot from persisted rows.
//
// Rows are read for the union of the requested week and month ranges and folded
// by the pure functions in domain/analytics, so the arithmetic is testable
// without a database and the timezone policy lives in exactly one place.
//
// There is deliberately no cache: see docs/analytics.md §6.
func (s *Store) Analytics(ctx context.Context, userID string, opts analytics.Options) (analytics.Snapshot, error) {
	today := analytics.StartOfDay(opts.Today)
	if opts.Weeks <= 0 {
		opts.Weeks = 12
	}
	if opts.Months <= 0 {
		opts.Months = 6
	}

	weekFrom := analytics.StartOfWeek(today, opts.WeekStartsOn).AddDate(0, 0, -7*(opts.Weeks-1))
	monthFrom := analytics.StartOfMonth(today).AddDate(0, -(opts.Months - 1), 0)

	from := weekFrom
	if monthFrom.Before(from) {
		from = monthFrom
	}
	to := today

	in := analytics.Input{}

	activities, err := s.activityRows(ctx, userID, from, to)
	if err != nil {
		return analytics.Snapshot{}, err
	}
	in.Activities = activities

	workouts, err := s.workoutRows(ctx, userID, from, to)
	if err != nil {
		return analytics.Snapshot{}, err
	}
	in.Workouts = workouts

	sleep, err := s.sleepRows(ctx, userID, from, to)
	if err != nil {
		return analytics.Snapshot{}, err
	}
	in.Sleep = sleep

	hrv, err := s.hrvRows(ctx, userID, from, to)
	if err != nil {
		return analytics.Snapshot{}, err
	}
	in.HRV = hrv

	weight, err := s.weightRows(ctx, userID, from, to)
	if err != nil {
		return analytics.Snapshot{}, err
	}
	in.Weight = weight

	return analytics.Build(in, opts), nil
}

// AnalyticsInput reads the raw rows for a window. It exists so a caller that
// needs an arbitrary range (the AI tools) still goes through the same readers as
// the dashboard, and therefore the same time zone and classification policy.
func (s *Store) AnalyticsInput(ctx context.Context, userID string, from, to time.Time) (analytics.Input, error) {
	var (
		in  analytics.Input
		err error
	)
	if in.Activities, err = s.activityRows(ctx, userID, from, to); err != nil {
		return analytics.Input{}, err
	}
	if in.Workouts, err = s.workoutRows(ctx, userID, from, to); err != nil {
		return analytics.Input{}, err
	}
	if in.Sleep, err = s.sleepRows(ctx, userID, from, to); err != nil {
		return analytics.Input{}, err
	}
	if in.HRV, err = s.hrvRows(ctx, userID, from, to); err != nil {
		return analytics.Input{}, err
	}
	if in.Weight, err = s.weightRows(ctx, userID, from, to); err != nil {
		return analytics.Input{}, err
	}
	return in, nil
}

// Dashboard builds the snapshot using the athlete's stored time zone and week
// start. Handlers pass only the range; the policy lives in the store.
func (s *Store) Dashboard(ctx context.Context, userID, today string, weeks, months int) (analytics.Snapshot, error) {
	return s.analyticsFor(ctx, userID, today, weeks, months)
}

func (s *Store) activityRows(ctx context.Context, userID string, from, to time.Time) ([]analytics.ActivityRow, error) {
	rows, err := s.pool.Query(ctx, `
		select local_date, coalesce(type_key, ''), distance_m, duration_s, elevation_gain_m, avg_hr
		from garmin_activities
		where user_id = $1 and local_date between $2::date and $3::date
		order by local_date, activity_id`,
		userID, from.Format(analytics.DateLayout), to.Format(analytics.DateLayout))
	if err != nil {
		return nil, fmt.Errorf("store: analytics activities: %w", err)
	}
	defer rows.Close()

	out := make([]analytics.ActivityRow, 0, 64)
	for rows.Next() {
		var (
			date                     time.Time
			typeKey                  string
			distance, duration       *float64
			elevation, avgHR         *float64
		)
		if err := rows.Scan(&date, &typeKey, &distance, &duration, &elevation, &avgHR); err != nil {
			return nil, fmt.Errorf("store: scan analytics activity: %w", err)
		}
		out = append(out, analytics.ActivityRow{
			LocalDate:  analytics.StartOfDay(date),
			TypeKey:    typeKey,
			DistanceM:  distance,
			DurationS:  duration,
			ElevationM: elevation,
			AvgHR:      avgHR,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate analytics activities: %w", err)
	}
	return out, nil
}

func (s *Store) workoutRows(ctx context.Context, userID string, from, to time.Time) ([]analytics.WorkoutRow, error) {
	rows, err := s.pool.Query(ctx, `
		select local_date, volume_kg, working_sets
		from workout_sessions
		where user_id = $1
		  and status = 'completed'
		  and local_date between $2::date and $3::date
		order by local_date`,
		userID, from.Format(analytics.DateLayout), to.Format(analytics.DateLayout))
	if err != nil {
		return nil, fmt.Errorf("store: analytics workouts: %w", err)
	}
	defer rows.Close()

	out := make([]analytics.WorkoutRow, 0, 64)
	for rows.Next() {
		var row analytics.WorkoutRow
		var date time.Time
		if err := rows.Scan(&date, &row.VolumeKg, &row.WorkingSets); err != nil {
			return nil, fmt.Errorf("store: scan analytics workout: %w", err)
		}
		row.LocalDate = analytics.StartOfDay(date)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate analytics workouts: %w", err)
	}
	return out, nil
}

func (s *Store) sleepRows(ctx context.Context, userID string, from, to time.Time) ([]analytics.SleepRow, error) {
	rows, err := s.pool.Query(ctx, `
		select sleep_date, total_s from sleep_sessions
		where user_id = $1 and sleep_date between $2::date and $3::date
		order by sleep_date`,
		userID, from.Format(analytics.DateLayout), to.Format(analytics.DateLayout))
	if err != nil {
		return nil, fmt.Errorf("store: analytics sleep: %w", err)
	}
	defer rows.Close()

	out := make([]analytics.SleepRow, 0, 64)
	for rows.Next() {
		var row analytics.SleepRow
		var date time.Time
		if err := rows.Scan(&date, &row.TotalS); err != nil {
			return nil, fmt.Errorf("store: scan analytics sleep: %w", err)
		}
		row.Date = analytics.StartOfDay(date)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate analytics sleep: %w", err)
	}
	return out, nil
}

func (s *Store) hrvRows(ctx context.Context, userID string, from, to time.Time) ([]analytics.HRVRow, error) {
	rows, err := s.pool.Query(ctx, `
		select hrv_date, last_night_avg from hrv_readings
		where user_id = $1 and hrv_date between $2::date and $3::date
		order by hrv_date`,
		userID, from.Format(analytics.DateLayout), to.Format(analytics.DateLayout))
	if err != nil {
		return nil, fmt.Errorf("store: analytics hrv: %w", err)
	}
	defer rows.Close()

	out := make([]analytics.HRVRow, 0, 64)
	for rows.Next() {
		var row analytics.HRVRow
		var date time.Time
		if err := rows.Scan(&date, &row.LastNightAvg); err != nil {
			return nil, fmt.Errorf("store: scan analytics hrv: %w", err)
		}
		row.Date = analytics.StartOfDay(date)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate analytics hrv: %w", err)
	}
	return out, nil
}

// weightRows collapses multiple weigh-ins on the same date to their mean, so a
// day with both a manual and a Garmin entry counts once against a period mean.
func (s *Store) weightRows(ctx context.Context, userID string, from, to time.Time) ([]analytics.WeightRow, error) {
	rows, err := s.pool.Query(ctx, `
		select measured_on, avg(weight_kg)::float8
		from body_weight_entries
		where user_id = $1 and measured_on between $2::date and $3::date
		group by measured_on
		order by measured_on`,
		userID, from.Format(analytics.DateLayout), to.Format(analytics.DateLayout))
	if err != nil {
		return nil, fmt.Errorf("store: analytics weight: %w", err)
	}
	defer rows.Close()

	out := make([]analytics.WeightRow, 0, 32)
	for rows.Next() {
		var row analytics.WeightRow
		var date time.Time
		if err := rows.Scan(&date, &row.WeightKg); err != nil {
			return nil, fmt.Errorf("store: scan analytics weight: %w", err)
		}
		row.Date = analytics.StartOfDay(date)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate analytics weight: %w", err)
	}
	return out, nil
}
