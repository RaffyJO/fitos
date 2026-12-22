// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"
)

// This file holds the row-level reads the AI tools use. They live next to the
// aggregates because they read the same tables, and they return plain values so
// the tool layer can decide what a model is allowed to see.

// ActivitySummary is one imported activity at row granularity.
type ActivitySummary struct {
	LocalDate  time.Time `json:"date"`
	Name       string    `json:"name"`
	TypeKey    string    `json:"type"`
	DistanceM  float64   `json:"distance_m"`
	DurationS  float64   `json:"duration_s"`
	ElevationM *float64  `json:"elevation_m,omitempty"`
	AvgHR      *float64  `json:"avg_hr,omitempty"`
}

// ListActivities returns imported activities in a window, newest first.
func (s *Store) ListActivities(ctx context.Context, userID string, from, to time.Time, limit int) ([]ActivitySummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		select local_date, coalesce(name, ''), coalesce(type_key, ''),
		       coalesce(distance_m, 0), coalesce(duration_s, 0), elevation_gain_m, avg_hr
		from garmin_activities
		where user_id = $1 and local_date between $2::date and $3::date
		order by local_date desc, activity_id desc
		limit $4`,
		userID, from.Format("2006-01-02"), to.Format("2006-01-02"), limit)
	if err != nil {
		return nil, fmt.Errorf("store: list activities: %w", err)
	}
	defer rows.Close()

	out := make([]ActivitySummary, 0, limit)
	for rows.Next() {
		var (
			a   ActivitySummary
			day time.Time
		)
		if err := rows.Scan(&day, &a.Name, &a.TypeKey, &a.DistanceM, &a.DurationS, &a.ElevationM, &a.AvgHR); err != nil {
			return nil, fmt.Errorf("store: scan activity: %w", err)
		}
		a.LocalDate = day
		out = append(out, a)
	}
	return out, rows.Err()
}

// NightRecovery is one night's sleep and HRV, either of which may be absent.
type NightRecovery struct {
	Date       time.Time `json:"date"`
	SleepHours *float64  `json:"sleep_hours"`
	HRV        *float64  `json:"hrv_last_night"`
}

// ListNights returns a dense daily recovery series, so a gap is visible as a
// missing value rather than as a shorter array the model might misread.
func (s *Store) ListNights(ctx context.Context, userID string, from, to time.Time) ([]NightRecovery, error) {
	rows, err := s.pool.Query(ctx, `
		select d::date,
		       (select s.total_s from sleep_sessions s
		         where s.user_id = $1 and s.sleep_date = d::date) as total_s,
		       (select h.last_night_avg from hrv_readings h
		         where h.user_id = $1 and h.hrv_date = d::date) as hrv
		from generate_series($2::date, $3::date, interval '1 day') as d
		order by d`,
		userID, from.Format("2006-01-02"), to.Format("2006-01-02"))
	if err != nil {
		return nil, fmt.Errorf("store: list nights: %w", err)
	}
	defer rows.Close()

	out := make([]NightRecovery, 0, 64)
	for rows.Next() {
		var (
			day     time.Time
			totalS  *int64
			hrv     *float64
		)
		if err := rows.Scan(&day, &totalS, &hrv); err != nil {
			return nil, fmt.Errorf("store: scan night: %w", err)
		}
		night := NightRecovery{Date: day, HRV: hrv}
		if totalS != nil {
			hours := float64(*totalS) / 3600
			night.SleepHours = &hours
		}
		out = append(out, night)
	}
	return out, rows.Err()
}
