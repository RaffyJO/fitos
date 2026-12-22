// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/domain/training"
)

// ScheduleEntry assigns a routine day to a weekday or a rotation slot.
type ScheduleEntry struct {
	Weekday     int    `json:"weekday,omitempty"`
	Position    int    `json:"position,omitempty"`
	RoutineID   string `json:"routine_id"`
	DayPosition int    `json:"day_position"`
}

// Schedule is the caller's planning mode.
type Schedule struct {
	Mode     string          `json:"mode"`
	Week     []ScheduleEntry `json:"week"`
	Rotation []ScheduleEntry `json:"rotation"`
}

// GetSchedule returns the plan, defaulting to an empty weekly schedule.
func (s *Store) GetSchedule(ctx context.Context, userID string) (Schedule, error) {
	out := Schedule{Mode: "weekly", Week: []ScheduleEntry{}, Rotation: []ScheduleEntry{}}

	err := s.pool.QueryRow(ctx, `select mode from schedules where user_id = $1`, userID).Scan(&out.Mode)
	if err != nil {
		// No row yet is not an error: the athlete has not planned anything.
		if err.Error() != "no rows in result set" {
			return Schedule{}, fmt.Errorf("store: get schedule: %w", err)
		}
		return out, nil
	}

	weekRows, err := s.pool.Query(ctx, `
		select weekday, routine_id, day_position from schedule_week
		where user_id = $1 order by weekday`, userID)
	if err != nil {
		return Schedule{}, fmt.Errorf("store: get week plan: %w", err)
	}
	defer weekRows.Close()
	for weekRows.Next() {
		var e ScheduleEntry
		if err := weekRows.Scan(&e.Weekday, &e.RoutineID, &e.DayPosition); err != nil {
			return Schedule{}, fmt.Errorf("store: scan week plan: %w", err)
		}
		out.Week = append(out.Week, e)
	}
	if err := weekRows.Err(); err != nil {
		return Schedule{}, fmt.Errorf("store: iterate week plan: %w", err)
	}

	rotRows, err := s.pool.Query(ctx, `
		select position, routine_id, day_position from schedule_rotation
		where user_id = $1 order by position`, userID)
	if err != nil {
		return Schedule{}, fmt.Errorf("store: get rotation: %w", err)
	}
	defer rotRows.Close()
	for rotRows.Next() {
		var e ScheduleEntry
		if err := rotRows.Scan(&e.Position, &e.RoutineID, &e.DayPosition); err != nil {
			return Schedule{}, fmt.Errorf("store: scan rotation: %w", err)
		}
		out.Rotation = append(out.Rotation, e)
	}
	if err := rotRows.Err(); err != nil {
		return Schedule{}, fmt.Errorf("store: iterate rotation: %w", err)
	}
	return out, nil
}

// SaveSchedule replaces the whole plan atomically.
func (s *Store) SaveSchedule(ctx context.Context, userID string, in Schedule) error {
	if in.Mode != "weekly" && in.Mode != "rotation" {
		return fmt.Errorf("store: invalid schedule mode %q", in.Mode)
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin schedule: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if _, err := tx.Exec(ctx, `
		insert into schedules (user_id, mode) values ($1, $2)
		on conflict (user_id) do update set mode = excluded.mode, updated_at = now()`,
		userID, in.Mode); err != nil {
		return fmt.Errorf("store: upsert schedule: %w", err)
	}

	if _, err := tx.Exec(ctx, `delete from schedule_week where user_id = $1`, userID); err != nil {
		return fmt.Errorf("store: clear week plan: %w", err)
	}
	for _, e := range in.Week {
		if e.Weekday < 0 || e.Weekday > 6 {
			return fmt.Errorf("store: invalid weekday %d", e.Weekday)
		}
		if _, err := tx.Exec(ctx, `
			insert into schedule_week (user_id, weekday, routine_id, day_position)
			values ($1, $2, $3, $4)`, userID, e.Weekday, e.RoutineID, e.DayPosition); err != nil {
			return fmt.Errorf("store: insert week plan: %w", err)
		}
	}

	if _, err := tx.Exec(ctx, `delete from schedule_rotation where user_id = $1`, userID); err != nil {
		return fmt.Errorf("store: clear rotation: %w", err)
	}
	for i, e := range in.Rotation {
		if _, err := tx.Exec(ctx, `
			insert into schedule_rotation (user_id, position, routine_id, day_position)
			values ($1, $2, $3, $4)`, userID, i, e.RoutineID, e.DayPosition); err != nil {
			return fmt.Errorf("store: insert rotation: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit schedule: %w", err)
	}
	return nil
}

// Calendar returns resolved days for a range.
func (s *Store) Calendar(ctx context.Context, userID, from, to, today string) ([]training.CalendarDay, error) {
	schedule, err := s.GetSchedule(ctx, userID)
	if err != nil {
		return nil, err
	}

	names, err := s.planNames(ctx, userID)
	if err != nil {
		return nil, err
	}

	in := training.CalendarInput{
		Mode:      schedule.Mode,
		Week:      map[int]training.PlanRef{},
		Overrides: map[string]training.Override{},
		Workouts:  map[string][]training.WorkoutRef{},
	}
	for _, e := range schedule.Week {
		if ref, ok := names[planKey(e.RoutineID, e.DayPosition)]; ok {
			in.Week[e.Weekday] = ref
		}
	}
	for _, e := range schedule.Rotation {
		if ref, ok := names[planKey(e.RoutineID, e.DayPosition)]; ok {
			in.Rotation = append(in.Rotation, ref)
		}
	}

	fromDate, err := time.Parse("2006-01-02", from)
	if err != nil {
		return nil, fmt.Errorf("store: invalid from date")
	}
	toDate, err := time.Parse("2006-01-02", to)
	if err != nil {
		return nil, fmt.Errorf("store: invalid to date")
	}
	todayDate, err := time.Parse("2006-01-02", today)
	if err != nil {
		return nil, fmt.Errorf("store: invalid today")
	}
	in.From, in.To, in.Today = fromDate, toDate, todayDate

	overrideRows, err := s.pool.Query(ctx, `
		select on_date, kind, routine_id, day_position, coalesce(label, '') from schedule_overrides
		where user_id = $1 and on_date between $2::date and $3::date`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("store: calendar overrides: %w", err)
	}
	defer overrideRows.Close()
	for overrideRows.Next() {
		var date time.Time
		var kind string
		var routineID *string
		var dayPos *int
		var label string
		if err := overrideRows.Scan(&date, &kind, &routineID, &dayPos, &label); err != nil {
			return nil, fmt.Errorf("store: scan override: %w", err)
		}
		o := training.Override{Kind: kind, Label: label}
		if routineID != nil {
			if ref, ok := names[planKey(*routineID, derefInt(dayPos))]; ok {
				o.Plan = &ref
			}
		}
		in.Overrides[date.Format("2006-01-02")] = o
	}
	if err := overrideRows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate overrides: %w", err)
	}

	workoutRows, err := s.pool.Query(ctx, `
		select id, name, status, volume_kg, working_sets, local_date from workout_sessions
		where user_id = $1 and local_date between $2::date and $3::date`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("store: calendar workouts: %w", err)
	}
	defer workoutRows.Close()
	for workoutRows.Next() {
		var ref training.WorkoutRef
		var date time.Time
		if err := workoutRows.Scan(&ref.ID, &ref.Name, &ref.Status, &ref.VolumeKg, &ref.WorkingSets, &date); err != nil {
			return nil, fmt.Errorf("store: scan calendar workout: %w", err)
		}
		key := date.Format("2006-01-02")
		in.Workouts[key] = append(in.Workouts[key], ref)
	}
	if err := workoutRows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate calendar workouts: %w", err)
	}

	if err := s.pool.QueryRow(ctx, `
		select count(*) from workout_sessions
		where user_id = $1 and status = 'completed' and local_date < $2::date`,
		userID, from).Scan(&in.CompletedBefore); err != nil {
		return nil, fmt.Errorf("store: rotation cursor: %w", err)
	}

	return training.ResolveCalendar(in), nil
}

// SetOverride pins one date to a routine day, to rest, or to a labelled run day.
func (s *Store) SetOverride(ctx context.Context, userID, date, kind string, routineID *string, dayPosition *int, label string) error {
	if kind == "run" {
		_, err := s.pool.Exec(ctx, `
			insert into schedule_overrides (user_id, on_date, kind, label)
			values ($1, $2::date, 'run', $3)
			on conflict (user_id, on_date) do update
			set kind = 'run', label = excluded.label, routine_id = null, day_position = null`,
			userID, date, label)
		if err != nil {
			return fmt.Errorf("store: set run override: %w", err)
		}
		return nil
	}
	if kind == "rest" {
		_, err := s.pool.Exec(ctx, `
			insert into schedule_overrides (user_id, on_date, kind)
			values ($1, $2::date, 'rest')
			on conflict (user_id, on_date) do update set kind = 'rest', routine_id = null, day_position = null, label = null`,
			userID, date)
		if err != nil {
			return fmt.Errorf("store: set rest override: %w", err)
		}
		return nil
	}
	if routineID == nil {
		return fmt.Errorf("store: workout override needs a routine")
	}
	_, err := s.pool.Exec(ctx, `
		insert into schedule_overrides (user_id, on_date, kind, routine_id, day_position)
		values ($1, $2::date, 'workout', $3, $4)
		on conflict (user_id, on_date) do update
		set kind = 'workout', routine_id = excluded.routine_id, day_position = excluded.day_position, label = null`,
		userID, date, *routineID, derefInt(dayPosition))
	if err != nil {
		return fmt.Errorf("store: set workout override: %w", err)
	}
	return nil
}

// DeleteOverride removes a pin, restoring the schedule.
func (s *Store) DeleteOverride(ctx context.Context, userID, date string) error {
	tag, err := s.pool.Exec(ctx,
		`delete from schedule_overrides where user_id = $1 and on_date = $2::date`, userID, date)
	if err != nil {
		return fmt.Errorf("store: delete override: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func planKey(routineID string, dayPosition int) string {
	return fmt.Sprintf("%s#%d", routineID, dayPosition)
}

// planNames maps every current routine day to its display names.
func (s *Store) planNames(ctx context.Context, userID string) (map[string]training.PlanRef, error) {
	rows, err := s.pool.Query(ctx, `
		select r.id, r.name, d.position, d.name
		from routines r
		join routine_versions v on v.routine_id = r.id and v.is_current
		join routine_days d on d.routine_version_id = v.id
		where r.user_id = $1 and r.archived_at is null`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: plan names: %w", err)
	}
	defer rows.Close()

	out := map[string]training.PlanRef{}
	for rows.Next() {
		var ref training.PlanRef
		if err := rows.Scan(&ref.RoutineID, &ref.RoutineName, &ref.DayPosition, &ref.DayName); err != nil {
			return nil, fmt.Errorf("store: scan plan name: %w", err)
		}
		out[planKey(ref.RoutineID, ref.DayPosition)] = ref
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate plan names: %w", err)
	}
	return out, nil
}
