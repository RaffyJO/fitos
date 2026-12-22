// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
)

// analyticsFor builds a snapshot using the athlete's stored time zone and week
// start. This is the only place those settings are read for analytics, so every
// endpoint shares one timezone policy.
func (s *Store) analyticsFor(ctx context.Context, userID, today string, weeks, months int) (analytics.Snapshot, error) {
	todayDate, ok := analytics.ParseDate(today)
	if !ok {
		return analytics.Snapshot{}, fmt.Errorf("store: invalid today %q", today)
	}

	// Defaults match the schema: Monday weeks, UTC until the athlete says
	// otherwise.
	opts := analytics.Options{Today: todayDate, Weeks: weeks, Months: months, WeekStartsOn: 1}
	if settings, err := s.Settings(ctx, userID); err == nil {
		opts.WeekStartsOn = int(settings.WeekStartsOn)
		opts.Timezone = settings.Timezone
	}
	return s.Analytics(ctx, userID, opts)
}

// ExerciseRecord is the best estimated 1RM for one exercise.
type ExerciseRecord struct {
	ExerciseID    string  `json:"exercise_id"`
	ExerciseName  string  `json:"exercise_name"`
	E1RMKg        float64 `json:"e1rm_kg"`
	AchievedOn    string  `json:"achieved_on"`
	PreviousE1RM  *float64 `json:"previous_e1rm_kg"`
	PreviousOn    *string  `json:"previous_on"`
}

// ProgressionPoint is one session's summary for one exercise.
type ProgressionPoint struct {
	Date        string   `json:"date"`
	BestE1RMKg  *float64 `json:"best_e1rm_kg"`
	VolumeKg    float64  `json:"volume_kg"`
	Sets        int      `json:"sets"`
	TopWeightKg *float64 `json:"top_weight_kg"`
	TopReps     *int     `json:"top_reps"`
}

// WeekPoint is one week of training.
//
// Sessions, VolumeKg and Sets describe FitOS's own strength log. Running fields
// come from imported Garmin activities. They are kept separate rather than
// merged, so a reader can always tell which source produced a number.
type WeekPoint struct {
	WeekStart    string  `json:"week_start"`
	Sessions     int     `json:"sessions"`
	VolumeKg     float64 `json:"volume_kg"`
	Sets         int     `json:"sets"`
	RunningSessions  int     `json:"running_sessions"`
	RunningDistanceM float64 `json:"running_distance_m"`
	ActiveDays       int     `json:"active_days"`
	Partial          bool    `json:"partial"`
}

// Overview is the dashboard payload.
type Overview struct {
	WeekStart       string            `json:"week_start"`
	SessionsThisWeek int              `json:"sessions_this_week"`
	VolumeThisWeek  float64           `json:"volume_this_week"`
	SetsThisWeek    int               `json:"sets_this_week"`
	TotalSessions   int               `json:"total_sessions"`
	LastWorkoutOn   *string           `json:"last_workout_on"`
	LatestWeightKg  *float64          `json:"latest_weight_kg"`
	WeightChangeKg  *float64          `json:"weight_change_kg"`
	TopRecords      []ExerciseRecord  `json:"top_records"`
	Weekly          []WeekPoint       `json:"weekly"`
}

// Overview assembles the strength-focused summary.
//
// It is a projection of Analytics, not a second implementation: the week
// boundary, the week start day and the "today" reference all come from the same
// builder, so the dashboard and the analytics endpoint cannot disagree.
func (s *Store) Overview(ctx context.Context, userID, today string) (Overview, error) {
	snapshot, err := s.analyticsFor(ctx, userID, today, 12, 1)
	if err != nil {
		return Overview{}, err
	}

	out := Overview{
		WeekStart:        snapshot.CurrentWeek.Start,
		SessionsThisWeek: snapshot.CurrentWeek.StrengthSessions,
		VolumeThisWeek:   snapshot.CurrentWeek.StrengthVolumeKg,
		SetsThisWeek:     snapshot.CurrentWeek.StrengthSets,
		TopRecords:       []ExerciseRecord{},
		Weekly:           []WeekPoint{},
	}

	var lastOn *time.Time
	if err := s.pool.QueryRow(ctx, `
		select count(*), max(local_date) from workout_sessions
		where user_id = $1 and status = 'completed'`, userID,
	).Scan(&out.TotalSessions, &lastOn); err != nil {
		return Overview{}, fmt.Errorf("store: overview totals: %w", err)
	}
	if lastOn != nil {
		formatted := lastOn.Format(analytics.DateLayout)
		out.LastWorkoutOn = &formatted
	}

	var latestOn time.Time
	err = s.pool.QueryRow(ctx, `
		select weight_kg, measured_on from body_weight_entries
		where user_id = $1 order by measured_on desc limit 1`, userID,
	).Scan(&out.LatestWeightKg, &latestOn)
	if err != nil && err.Error() != "no rows in result set" {
		return Overview{}, fmt.Errorf("store: overview weight: %w", err)
	}

	if out.LatestWeightKg != nil {
		var earlier *float64
		_ = s.pool.QueryRow(ctx, `
			select weight_kg from body_weight_entries
			where user_id = $1 and measured_on <= $2::date - 30
			order by measured_on desc limit 1`,
			userID, latestOn.Format(analytics.DateLayout)).Scan(&earlier)
		if earlier != nil {
			delta := round2(*out.LatestWeightKg - *earlier)
			out.WeightChangeKg = &delta
		}
	}

	records, err := s.Records(ctx, userID, 4)
	if err != nil {
		return Overview{}, err
	}
	out.TopRecords = records

	for _, week := range snapshot.Weeks {
		out.Weekly = append(out.Weekly, WeekPoint{
			WeekStart:        week.Start,
			Sessions:         week.StrengthSessions,
			VolumeKg:         week.StrengthVolumeKg,
			Sets:             week.StrengthSets,
			RunningSessions:  week.RunningSessions,
			RunningDistanceM: week.RunningDistanceM,
			ActiveDays:       week.ActiveDays,
			Partial:          week.Partial,
		})
	}

	return out, nil
}

// Records returns each exercise's best estimated 1RM with the previous best.
func (s *Store) Records(ctx context.Context, userID string, limit int) ([]ExerciseRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		with ranked as (
			select we.exercise_id, e.name as exercise_name, s.e1rm_kg, ws.local_date,
			       row_number() over (
			         partition by we.exercise_id
			         order by s.e1rm_kg desc, ws.local_date asc
			       ) as rn
			from workout_sets s
			join workout_exercises we on we.id = s.workout_exercise_id
			join workout_sessions ws on ws.id = we.workout_session_id
			join exercises e on e.id = we.exercise_id
			where ws.user_id = $1 and ws.status = 'completed'
			  and s.e1rm_kg is not null
			  and s.kind in ('working', 'drop', 'amrap')
		),
		best as (
			select exercise_id, exercise_name, e1rm_kg, local_date from ranked where rn = 1
		),
		previous_best as (
			-- The best set from a *strictly earlier* date. Comparing within the
			-- same session would report today's own sets as the previous record.
			select distinct on (we.exercise_id)
			       we.exercise_id, s.e1rm_kg, ws.local_date
			from workout_sets s
			join workout_exercises we on we.id = s.workout_exercise_id
			join workout_sessions ws on ws.id = we.workout_session_id
			join best b on b.exercise_id = we.exercise_id
			where ws.user_id = $1 and ws.status = 'completed'
			  and s.e1rm_kg is not null
			  and s.kind in ('working', 'drop', 'amrap')
			  and ws.local_date < b.local_date
			order by we.exercise_id, s.e1rm_kg desc, ws.local_date asc
		)
		select b.exercise_id, b.exercise_name, b.e1rm_kg, b.local_date,
		       p.e1rm_kg, p.local_date
		from best b
		left join previous_best p on p.exercise_id = b.exercise_id
		order by b.local_date desc, b.e1rm_kg desc
		limit $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: records: %w", err)
	}
	defer rows.Close()

	out := make([]ExerciseRecord, 0, limit)
	for rows.Next() {
		var r ExerciseRecord
		var achieved time.Time
		var previousOn *time.Time
		if err := rows.Scan(&r.ExerciseID, &r.ExerciseName, &r.E1RMKg, &achieved,
			&r.PreviousE1RM, &previousOn); err != nil {
			return nil, fmt.Errorf("store: scan record: %w", err)
		}
		r.AchievedOn = achieved.Format("2006-01-02")
		if previousOn != nil {
			formatted := previousOn.Format("2006-01-02")
			r.PreviousOn = &formatted
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate records: %w", err)
	}
	return out, nil
}

// Progression returns one point per completed session for an exercise.
func (s *Store) Progression(ctx context.Context, userID, exerciseID string, from, to *string) ([]ProgressionPoint, error) {
	// The exercise must be visible to the caller before any data is read.
	if _, err := s.GetExercise(ctx, userID, exerciseID); err != nil {
		return nil, err
	}

	rows, err := s.pool.Query(ctx, `
		with sets as (
			select ws.local_date, s.weight_kg, s.reps, s.e1rm_kg, s.volume_kg,
			       row_number() over (
			         partition by ws.local_date
			         order by s.weight_kg desc nulls last, s.reps desc nulls last
			       ) as rn
			from workout_sets s
			join workout_exercises we on we.id = s.workout_exercise_id
			join workout_sessions ws on ws.id = we.workout_session_id
			where ws.user_id = $1
			  and we.exercise_id = $2
			  and ws.status = 'completed'
			  and ($3::date is null or ws.local_date >= $3::date)
			  and ($4::date is null or ws.local_date <= $4::date)
			  and s.kind in ('working', 'drop', 'amrap')
		)
		select local_date,
		       max(e1rm_kg) as best_e1rm,
		       coalesce(sum(volume_kg), 0) as volume,
		       count(*) as sets,
		       (array_agg(weight_kg order by rn))[1] as top_weight,
		       (array_agg(reps order by rn))[1] as top_reps
		from sets
		group by local_date
		order by local_date`, userID, exerciseID, from, to)
	if err != nil {
		return nil, fmt.Errorf("store: progression: %w", err)
	}
	defer rows.Close()

	out := make([]ProgressionPoint, 0, 64)
	for rows.Next() {
		var p ProgressionPoint
		var date time.Time
		if err := rows.Scan(&date, &p.BestE1RMKg, &p.VolumeKg, &p.Sets, &p.TopWeightKg, &p.TopReps); err != nil {
			return nil, fmt.Errorf("store: scan progression: %w", err)
		}
		p.Date = date.Format("2006-01-02")
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate progression: %w", err)
	}
	return out, nil
}

// Consistency returns a dense weekly series for the last n weeks, oldest first.
// Weeks with no training are present with zeros, so a chart shows the gaps.
//
// It is a projection of Analytics, so it honours the athlete's week start and
// time zone instead of assuming Monday and the server's clock.
func (s *Store) Consistency(ctx context.Context, userID, today string, weeks int) ([]WeekPoint, error) {
	if weeks <= 0 || weeks > 104 {
		weeks = 12
	}

	snapshot, err := s.analyticsFor(ctx, userID, today, weeks, 1)
	if err != nil {
		return nil, err
	}

	out := make([]WeekPoint, 0, len(snapshot.Weeks))
	for _, week := range snapshot.Weeks {
		out = append(out, WeekPoint{
			WeekStart:        week.Start,
			Sessions:         week.StrengthSessions,
			VolumeKg:         week.StrengthVolumeKg,
			Sets:             week.StrengthSets,
			RunningSessions:  week.RunningSessions,
			RunningDistanceM: week.RunningDistanceM,
			ActiveDays:       week.ActiveDays,
			Partial:          week.Partial,
		})
	}
	return out, nil
}

func round2(v float64) float64 {
	return float64(int64(v*100+0.5)) / 100
}
