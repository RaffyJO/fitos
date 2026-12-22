// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fitos-app/fitos/services/api/internal/platform/ids"
)

func newID() string { return ids.New() }

// ErrInvalidExercise means an exercise id is unknown or belongs to someone else.
var ErrInvalidExercise = errors.New("store: invalid exercise")

// RoutineExercise is one planned exercise with its targets.
type RoutineExercise struct {
	ID             string   `json:"id"`
	ExerciseID     string   `json:"exercise_id"`
	ExerciseName   string   `json:"exercise_name"`
	Position       int      `json:"position"`
	SupersetGroup  *int     `json:"superset_group"`
	RestSeconds    *int     `json:"rest_seconds"`
	TargetSets     *int     `json:"target_sets"`
	TargetRepsMin  *int     `json:"target_reps_min"`
	TargetRepsMax  *int     `json:"target_reps_max"`
	TargetWeightKg *float64 `json:"target_weight_kg"`
	TargetRPE      *float64 `json:"target_rpe"`
	Notes          *string  `json:"notes"`
}

// RoutineDay is one training day inside a routine version.
type RoutineDay struct {
	ID        string            `json:"id"`
	Position  int               `json:"position"`
	Name      string            `json:"name"`
	IsDeload  bool              `json:"is_deload"`
	Exercises []RoutineExercise `json:"exercises"`
}

// Routine is a routine with its current version expanded.
type Routine struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Goal       *string   `json:"goal"`
	VersionNo  int       `json:"version_no"`
	UpdatedAt  time.Time `json:"updated_at"`
	Days       []RoutineDay `json:"days"`
	DayCount   int       `json:"day_count"`
	ExerciseCount int    `json:"exercise_count"`
}

// RoutineExerciseInput is the writable shape of a planned exercise.
type RoutineExerciseInput struct {
	ExerciseID     string   `json:"exercise_id"`
	Position       int      `json:"position"`
	SupersetGroup  *int     `json:"superset_group"`
	RestSeconds    *int     `json:"rest_seconds"`
	TargetSets     *int     `json:"target_sets"`
	TargetRepsMin  *int     `json:"target_reps_min"`
	TargetRepsMax  *int     `json:"target_reps_max"`
	TargetWeightKg *float64 `json:"target_weight_kg"`
	TargetRPE      *float64 `json:"target_rpe"`
	Notes          *string  `json:"notes"`
}

// RoutineDayInput is the writable shape of a day.
type RoutineDayInput struct {
	Position  int                    `json:"position"`
	Name      string                 `json:"name"`
	IsDeload  bool                   `json:"is_deload"`
	Exercises []RoutineExerciseInput `json:"exercises"`
}

// RoutineInput is the writable shape of a routine.
type RoutineInput struct {
	Name string           `json:"name"`
	Goal *string          `json:"goal"`
	Days []RoutineDayInput `json:"days"`
}

// ListRoutines returns every active routine with a day summary.
func (s *Store) ListRoutines(ctx context.Context, userID string) ([]Routine, error) {
	rows, err := s.pool.Query(ctx, `
		select r.id, r.name, r.goal, v.version_no, v.created_at,
		       (select count(*) from routine_days d where d.routine_version_id = v.id),
		       (select count(*) from routine_exercises re
		          join routine_days d on d.id = re.routine_day_id
		         where d.routine_version_id = v.id)
		from routines r
		join routine_versions v on v.routine_id = r.id and v.is_current
		where r.user_id = $1 and r.archived_at is null
		order by r.name`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list routines: %w", err)
	}
	defer rows.Close()

	out := make([]Routine, 0, 8)
	for rows.Next() {
		var r Routine
		if err := rows.Scan(&r.ID, &r.Name, &r.Goal, &r.VersionNo, &r.UpdatedAt,
			&r.DayCount, &r.ExerciseCount); err != nil {
			return nil, fmt.Errorf("store: scan routine: %w", err)
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate routines: %w", err)
	}

	// Include a light day summary so list views can show the split without
	// fetching every exercise.
	if len(out) > 0 {
		dayRows, err := s.pool.Query(ctx, `
			select v.routine_id, d.id, d.position, d.name, d.is_deload
			from routine_days d
			join routine_versions v on v.id = d.routine_version_id and v.is_current
			join routines r on r.id = v.routine_id
			where r.user_id = $1 and r.archived_at is null
			order by v.routine_id, d.position`, userID)
		if err != nil {
			return nil, fmt.Errorf("store: list routine days: %w", err)
		}
		defer dayRows.Close()

		index := make(map[string]int, len(out))
		for i := range out {
			out[i].Days = []RoutineDay{}
			index[out[i].ID] = i
		}
		for dayRows.Next() {
			var routineID string
			var day RoutineDay
			if err := dayRows.Scan(&routineID, &day.ID, &day.Position, &day.Name, &day.IsDeload); err != nil {
				return nil, fmt.Errorf("store: scan routine day summary: %w", err)
			}
			day.Exercises = []RoutineExercise{}
			if i, ok := index[routineID]; ok {
				out[i].Days = append(out[i].Days, day)
			}
		}
		if err := dayRows.Err(); err != nil {
			return nil, fmt.Errorf("store: iterate routine day summaries: %w", err)
		}
	}

	return out, nil
}

// GetRoutine returns one routine with the current version's days and exercises.
func (s *Store) GetRoutine(ctx context.Context, userID, routineID string) (Routine, error) {
	var r Routine
	var versionID string

	err := s.pool.QueryRow(ctx, `
		select r.id, r.name, r.goal, v.id, v.version_no, v.created_at
		from routines r
		join routine_versions v on v.routine_id = r.id and v.is_current
		where r.id = $1 and r.user_id = $2 and r.archived_at is null`,
		routineID, userID,
	).Scan(&r.ID, &r.Name, &r.Goal, &versionID, &r.VersionNo, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Routine{}, ErrNotFound
	}
	if err != nil {
		return Routine{}, fmt.Errorf("store: get routine: %w", err)
	}

	rows, err := s.pool.Query(ctx, `
		select d.id, d.position, d.name, d.is_deload,
		       re.id, re.exercise_id, e.name, re.position, re.superset_group, re.rest_seconds,
		       re.target_sets, re.target_reps_min, re.target_reps_max,
		       re.target_weight_kg, re.target_rpe, re.notes
		from routine_days d
		left join routine_exercises re on re.routine_day_id = d.id
		left join exercises e on e.id = re.exercise_id
		where d.routine_version_id = $1
		order by d.position, re.position`, versionID)
	if err != nil {
		return Routine{}, fmt.Errorf("store: get routine days: %w", err)
	}
	defer rows.Close()

	byID := map[string]int{}
	for rows.Next() {
		var (
			dayID, dayName string
			dayPos         int
			isDeload       bool
			reID, exerciseID, exerciseName *string
			rePos          *int
			superset       *int
			rest           *int
			targetSets     *int
			repsMin        *int
			repsMax        *int
			targetWeight   *float64
			targetRPE      *float64
			notes          *string
		)
		if err := rows.Scan(&dayID, &dayPos, &dayName, &isDeload,
			&reID, &exerciseID, &exerciseName, &rePos, &superset, &rest,
			&targetSets, &repsMin, &repsMax, &targetWeight, &targetRPE, &notes); err != nil {
			return Routine{}, fmt.Errorf("store: scan routine day: %w", err)
		}

		idx, ok := byID[dayID]
		if !ok {
			r.Days = append(r.Days, RoutineDay{
				ID: dayID, Position: dayPos, Name: dayName, IsDeload: isDeload,
				Exercises: []RoutineExercise{},
			})
			idx = len(r.Days) - 1
			byID[dayID] = idx
		}
		if reID == nil || exerciseID == nil {
			continue
		}

		position := 0
		if rePos != nil {
			position = *rePos
		}
		name := ""
		if exerciseName != nil {
			name = *exerciseName
		}
		r.Days[idx].Exercises = append(r.Days[idx].Exercises, RoutineExercise{
			ID: *reID, ExerciseID: *exerciseID, ExerciseName: name, Position: position,
			SupersetGroup: superset, RestSeconds: rest, TargetSets: targetSets,
			TargetRepsMin: repsMin, TargetRepsMax: repsMax,
			TargetWeightKg: targetWeight, TargetRPE: targetRPE, Notes: notes,
		})
		r.ExerciseCount++
	}
	if err := rows.Err(); err != nil {
		return Routine{}, fmt.Errorf("store: iterate routine days: %w", err)
	}
	r.DayCount = len(r.Days)
	if r.Days == nil {
		r.Days = []RoutineDay{}
	}
	return r, nil
}

// CreateRoutine inserts a routine with version 1.
func (s *Store) CreateRoutine(ctx context.Context, userID, routineID string, in RoutineInput) (Routine, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Routine{}, fmt.Errorf("store: begin routine: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := assertExercisesVisible(ctx, tx, userID, in); err != nil {
		return Routine{}, err
	}

	if _, err := tx.Exec(ctx,
		`insert into routines (id, user_id, name, goal) values ($1, $2, $3, $4)`,
		routineID, userID, in.Name, in.Goal); err != nil {
		return Routine{}, fmt.Errorf("store: insert routine: %w", err)
	}

	versionID := newID()
	if _, err := tx.Exec(ctx,
		`insert into routine_versions (id, routine_id, version_no, is_current) values ($1, $2, 1, true)`,
		versionID, routineID); err != nil {
		return Routine{}, fmt.Errorf("store: insert routine version: %w", err)
	}

	if err := insertDays(ctx, tx, versionID, in.Days); err != nil {
		return Routine{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Routine{}, fmt.Errorf("store: commit routine: %w", err)
	}
	return s.GetRoutine(ctx, userID, routineID)
}

// UpdateRoutine writes a new version, leaving the previous one intact.
func (s *Store) UpdateRoutine(ctx context.Context, userID, routineID string, in RoutineInput) (Routine, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Routine{}, fmt.Errorf("store: begin routine update: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var exists bool
	if err := tx.QueryRow(ctx,
		`select true from routines where id = $1 and user_id = $2 and archived_at is null for update`,
		routineID, userID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return Routine{}, ErrNotFound
		}
		return Routine{}, fmt.Errorf("store: lock routine: %w", err)
	}

	if err := assertExercisesVisible(ctx, tx, userID, in); err != nil {
		return Routine{}, err
	}

	if _, err := tx.Exec(ctx,
		`update routines set name = $2, goal = $3, updated_at = now() where id = $1`,
		routineID, in.Name, in.Goal); err != nil {
		return Routine{}, fmt.Errorf("store: update routine: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`update routine_versions set is_current = false where routine_id = $1 and is_current`,
		routineID); err != nil {
		return Routine{}, fmt.Errorf("store: retire routine version: %w", err)
	}

	var nextVersion int
	if err := tx.QueryRow(ctx,
		`select coalesce(max(version_no), 0) + 1 from routine_versions where routine_id = $1`,
		routineID).Scan(&nextVersion); err != nil {
		return Routine{}, fmt.Errorf("store: next routine version: %w", err)
	}

	versionID := newID()
	if _, err := tx.Exec(ctx,
		`insert into routine_versions (id, routine_id, version_no, is_current) values ($1, $2, $3, true)`,
		versionID, routineID, nextVersion); err != nil {
		return Routine{}, fmt.Errorf("store: insert routine version: %w", err)
	}

	if err := insertDays(ctx, tx, versionID, in.Days); err != nil {
		return Routine{}, err
	}

	if err := tx.Commit(ctx); err != nil {
		return Routine{}, fmt.Errorf("store: commit routine update: %w", err)
	}
	return s.GetRoutine(ctx, userID, routineID)
}

// ArchiveRoutine hides a routine without touching history.
func (s *Store) ArchiveRoutine(ctx context.Context, userID, routineID string) error {
	tag, err := s.pool.Exec(ctx,
		`update routines set archived_at = now() where id = $1 and user_id = $2 and archived_at is null`,
		routineID, userID)
	if err != nil {
		return fmt.Errorf("store: archive routine: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func insertDays(ctx context.Context, tx pgx.Tx, versionID string, days []RoutineDayInput) error {
	for _, day := range days {
		dayID := newID()
		if _, err := tx.Exec(ctx,
			`insert into routine_days (id, routine_version_id, position, name, is_deload)
			 values ($1, $2, $3, $4, $5)`,
			dayID, versionID, day.Position, day.Name, day.IsDeload); err != nil {
			return fmt.Errorf("store: insert routine day: %w", err)
		}
		for _, ex := range day.Exercises {
			if _, err := tx.Exec(ctx, `
				insert into routine_exercises
					(id, routine_day_id, exercise_id, position, superset_group, rest_seconds,
					 target_sets, target_reps_min, target_reps_max, target_weight_kg, target_rpe, notes)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)`,
				newID(), dayID, ex.ExerciseID, ex.Position, ex.SupersetGroup, ex.RestSeconds,
				ex.TargetSets, ex.TargetRepsMin, ex.TargetRepsMax, ex.TargetWeightKg, ex.TargetRPE, ex.Notes,
			); err != nil {
				return fmt.Errorf("store: insert routine exercise: %w", err)
			}
		}
	}
	return nil
}

// assertExercisesVisible rejects ids the caller cannot see: the shared
// catalogue plus their own custom exercises. Without this, a crafted request
// could attach another account's private exercise to a routine.
func assertExercisesVisible(ctx context.Context, tx pgx.Tx, userID string, in RoutineInput) error {
	seen := map[string]bool{}
	ids := make([]string, 0, 16)
	for _, day := range in.Days {
		for _, ex := range day.Exercises {
			if ex.ExerciseID == "" || seen[ex.ExerciseID] {
				continue
			}
			seen[ex.ExerciseID] = true
			ids = append(ids, ex.ExerciseID)
		}
	}
	if len(ids) == 0 {
		return nil
	}

	var visible int
	if err := tx.QueryRow(ctx, `
		select count(*) from exercises
		where id = any($1::uuid[]) and (user_id is null or user_id = $2)`,
		ids, userID).Scan(&visible); err != nil {
		return fmt.Errorf("store: check exercises: %w", err)
	}
	if visible != len(ids) {
		return ErrInvalidExercise
	}
	return nil
}
