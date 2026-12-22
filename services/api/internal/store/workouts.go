// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fitos-app/fitos/services/api/internal/domain/training"
)

// WorkoutSet is one recorded set.
type WorkoutSet struct {
	ID          string   `json:"id"`
	Position    int      `json:"position"`
	Kind        string   `json:"kind"`
	WeightKg    *float64 `json:"weight_kg"`
	AddedLoadKg *float64 `json:"added_load_kg"`
	Reps        *int     `json:"reps"`
	RepsPerSide bool     `json:"reps_per_side"`
	DurationS   *int     `json:"duration_s"`
	DistanceM   *float64 `json:"distance_m"`
	RIR         *int     `json:"rir"`
	RPE         *float64 `json:"rpe"`
	IsCompleted bool     `json:"is_completed"`
	E1RMKg      *float64 `json:"e1rm_kg"`
	VolumeKg    *float64 `json:"volume_kg"`
}

// PreviousPerformance is the last time this exercise was trained, for prefilling
// the logging screen. It is read-only context, never persisted into the session.
type PreviousPerformance struct {
	Date string       `json:"date"`
	Sets []WorkoutSet `json:"sets"`
}

// WorkoutExercise is one exercise inside a session, with its snapshot of targets.
type WorkoutExercise struct {
	ID             string               `json:"id"`
	ExerciseID     string               `json:"exercise_id"`
	ExerciseName   string               `json:"exercise_name"`
	UsesBodyweight bool                 `json:"uses_bodyweight"`
	IsTimed        bool                 `json:"is_timed"`
	Position       int                  `json:"position"`
	RestSeconds    *int                 `json:"rest_seconds"`
	TargetSets     *int                 `json:"target_sets"`
	TargetRepsMin  *int                 `json:"target_reps_min"`
	TargetRepsMax  *int                 `json:"target_reps_max"`
	TargetWeightKg *float64             `json:"target_weight_kg"`
	Notes          *string              `json:"notes"`
	Sets           []WorkoutSet         `json:"sets"`
	Previous       *PreviousPerformance `json:"previous,omitempty"`
}

// Workout is a logged session.
type Workout struct {
	ID                 string            `json:"id"`
	Name               string            `json:"name"`
	LocalDate          string            `json:"local_date"`
	Status             string            `json:"status"`
	StartedAt          *time.Time        `json:"started_at"`
	EndedAt            *time.Time        `json:"ended_at"`
	RoutineID          *string           `json:"routine_id"`
	RoutineName        *string           `json:"routine_name"`
	RoutineDayPosition *int              `json:"routine_day_position"`
	Notes              *string           `json:"notes"`
	SessionRPE         *float64          `json:"session_rpe"`
	BodyweightKg       *float64          `json:"bodyweight_kg"`
	VolumeKg           float64           `json:"volume_kg"`
	WorkingSets        int               `json:"working_sets"`
	Version            int               `json:"version"`
	CreatedAt          time.Time         `json:"created_at"`
	UpdatedAt          time.Time         `json:"updated_at"`
	Exercises          []WorkoutExercise `json:"exercises"`

	// Timer projection. ElapsedSeconds is what the client renders, projected
	// forward from ServerNow; DurationSeconds is the frozen value once finished.
	PausedAt         *time.Time `json:"paused_at"`
	DurationSeconds  *int64     `json:"duration_seconds"`
	ElapsedSeconds   int64      `json:"elapsed_seconds"`
	ServerNow        time.Time  `json:"server_now"`
	AccumulatedActiveSeconds int64 `json:"accumulated_active_seconds"`
}

// WorkoutSummary is the list view of a session.
type WorkoutSummary struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	LocalDate      string     `json:"local_date"`
	Status         string     `json:"status"`
	StartedAt      *time.Time `json:"started_at"`
	EndedAt        *time.Time `json:"ended_at"`
	RoutineID      *string    `json:"routine_id"`
	RoutineName    *string    `json:"routine_name"`
	VolumeKg       float64    `json:"volume_kg"`
	WorkingSets    int        `json:"working_sets"`
	ExerciseCount  int        `json:"exercise_count"`
	Version        int        `json:"version"`

	// DurationSeconds is nil for a session logged before the timer existed, or
	// still running; the list shows "not recorded" rather than a fake zero.
	DurationSeconds *int64     `json:"duration_seconds"`
	ElapsedSeconds  int64      `json:"elapsed_seconds"`
	ServerNow       time.Time  `json:"server_now"`
}

// SetInput is the writable shape of a set.
type SetInput struct {
	Position    int      `json:"position"`
	Kind        string   `json:"kind"`
	WeightKg    *float64 `json:"weight_kg"`
	AddedLoadKg *float64 `json:"added_load_kg"`
	Reps        *int     `json:"reps"`
	RepsPerSide bool     `json:"reps_per_side"`
	DurationS   *int     `json:"duration_s"`
	DistanceM   *float64 `json:"distance_m"`
	RIR         *int     `json:"rir"`
	RPE         *float64 `json:"rpe"`
	IsCompleted bool     `json:"is_completed"`
}

// ExerciseInput is the writable shape of an exercise inside a session.
type ExerciseInput struct {
	ExerciseID  string     `json:"exercise_id"`
	Position    int        `json:"position"`
	RestSeconds *int       `json:"rest_seconds"`
	Notes       *string    `json:"notes"`
	Sets        []SetInput `json:"sets"`
}

// WorkoutInput replaces a session's contents in one write.
type WorkoutInput struct {
	Version      int             `json:"version"`
	Name         string          `json:"name"`
	LocalDate    string          `json:"local_date"`
	Status       string          `json:"status"`
	StartedAt    *time.Time      `json:"started_at"`
	EndedAt      *time.Time      `json:"ended_at"`
	SessionRPE   *float64        `json:"session_rpe"`
	Notes        *string         `json:"notes"`
	BodyweightKg *float64        `json:"bodyweight_kg"`
	Exercises    []ExerciseInput `json:"exercises"`
}

// StartWorkoutParams describes a new session.
type StartWorkoutParams struct {
	ID                 string
	Name               string
	LocalDate          string
	RoutineID          *string
	RoutineDayPosition *int
	BodyweightKg       *float64
}

// StartWorkout creates a draft session, copying the planned exercises when a
// routine day is supplied. Planned and actual data stay separate: only the
// targets are copied, never any sets.
func (s *Store) StartWorkout(ctx context.Context, userID string, p StartWorkoutParams) (Workout, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Workout{}, fmt.Errorf("store: begin workout: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	name := p.Name
	dayPos := p.RoutineDayPosition

	if p.RoutineID != nil {
		var dayName string
		var pos int
		err := tx.QueryRow(ctx, `
			select d.id, d.name, d.position
			from routine_days d
			join routine_versions v on v.id = d.routine_version_id and v.is_current
			join routines r on r.id = v.routine_id
			where r.id = $1 and r.user_id = $2 and r.archived_at is null and d.position = $3`,
			*p.RoutineID, userID, derefInt(p.RoutineDayPosition),
		).Scan(new(string), &dayName, &pos)
		if errors.Is(err, pgx.ErrNoRows) {
			return Workout{}, ErrNotFound
		}
		if err != nil {
			return Workout{}, fmt.Errorf("store: resolve routine day: %w", err)
		}
		if name == "" {
			name = dayName
		}
		dayPos = &pos
	}
	if name == "" {
		name = "Workout"
	}

	if _, err := tx.Exec(ctx, `
		insert into workout_sessions
			(id, user_id, local_date, status, routine_id, routine_day_position, name, bodyweight_kg,
			 started_at, active_segment_started_at)
		values ($1, $2, $3::date, 'in_progress', $4, $5, $6, $7, now(), now())`,
		p.ID, userID, p.LocalDate, p.RoutineID, dayPos, name, p.BodyweightKg); err != nil {
		// The partial unique index is the one-active-session rule. Report the
		// session that is already running so the client can resume it.
		if isUniqueViolation(err, "workout_sessions_one_live") {
			var existing ActiveWorkoutConflict
			if findErr := s.pool.QueryRow(ctx, `
				select id, status from workout_sessions
				where user_id = $1 and status in ('in_progress', 'paused')`, userID,
			).Scan(&existing.WorkoutID, &existing.Status); findErr != nil {
				return Workout{}, fmt.Errorf("store: insert workout: %w", err)
			}
			return Workout{}, &existing
		}
		return Workout{}, fmt.Errorf("store: insert workout: %w", err)
	}

	if p.RoutineID != nil {
		if _, err := tx.Exec(ctx, `
			insert into workout_exercises
				(id, workout_session_id, exercise_id, position, rest_seconds,
				 target_sets, target_reps_min, target_reps_max, target_weight_kg, notes)
			select gen_random_uuid(), $1, re.exercise_id, re.position, re.rest_seconds,
			       re.target_sets, re.target_reps_min, re.target_reps_max, re.target_weight_kg, re.notes
			from routine_exercises re
			join routine_days d on d.id = re.routine_day_id
			join routine_versions v on v.id = d.routine_version_id and v.is_current
			where v.routine_id = $2 and d.position = $3
			order by re.position`,
			p.ID, *p.RoutineID, derefInt(dayPos)); err != nil {
			return Workout{}, fmt.Errorf("store: copy planned exercises: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return Workout{}, fmt.Errorf("store: commit workout: %w", err)
	}
	return s.GetWorkout(ctx, userID, p.ID)
}

// GetWorkout returns a session with exercises, sets, and last-time context.
func (s *Store) GetWorkout(ctx context.Context, userID, workoutID string) (Workout, error) {
	var w Workout
	var localDate time.Time
	var accumulated int64
	var segmentStart *time.Time

	err := s.pool.QueryRow(ctx, `
		select ws.id, ws.name, ws.local_date, ws.status, ws.started_at, ws.ended_at,
		       ws.routine_id, r.name, ws.routine_day_position, ws.notes, ws.session_rpe,
		       ws.bodyweight_kg, ws.volume_kg, ws.working_sets, ws.version, ws.created_at, ws.updated_at,
		       ws.paused_at, ws.duration_seconds, ws.accumulated_active_seconds, ws.active_segment_started_at
		from workout_sessions ws
		left join routines r on r.id = ws.routine_id
		where ws.id = $1 and ws.user_id = $2`, workoutID, userID,
	).Scan(&w.ID, &w.Name, &localDate, &w.Status, &w.StartedAt, &w.EndedAt,
		&w.RoutineID, &w.RoutineName, &w.RoutineDayPosition, &w.Notes, &w.SessionRPE,
		&w.BodyweightKg, &w.VolumeKg, &w.WorkingSets, &w.Version, &w.CreatedAt, &w.UpdatedAt,
		&w.PausedAt, &w.DurationSeconds, &accumulated, &segmentStart)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workout{}, ErrNotFound
	}
	if err != nil {
		return Workout{}, fmt.Errorf("store: get workout: %w", err)
	}
	w.LocalDate = localDate.Format("2006-01-02")
	w.AccumulatedActiveSeconds = accumulated
	w.ElapsedSeconds, w.ServerNow = timerFields(w.Status, accumulated, segmentStart, w.DurationSeconds, time.Now().UTC())

	rows, err := s.pool.Query(ctx, `
		select we.id, we.exercise_id, e.name, e.uses_bodyweight, e.is_timed, we.position,
		       we.rest_seconds, we.target_sets, we.target_reps_min, we.target_reps_max,
		       we.target_weight_kg, we.notes
		from workout_exercises we
		join exercises e on e.id = we.exercise_id
		where we.workout_session_id = $1
		order by we.position`, workoutID)
	if err != nil {
		return Workout{}, fmt.Errorf("store: get workout exercises: %w", err)
	}
	defer rows.Close()

	byID := map[string]int{}
	for rows.Next() {
		var we WorkoutExercise
		if err := rows.Scan(&we.ID, &we.ExerciseID, &we.ExerciseName, &we.UsesBodyweight, &we.IsTimed,
			&we.Position, &we.RestSeconds, &we.TargetSets, &we.TargetRepsMin, &we.TargetRepsMax,
			&we.TargetWeightKg, &we.Notes); err != nil {
			return Workout{}, fmt.Errorf("store: scan workout exercise: %w", err)
		}
		we.Sets = []WorkoutSet{}
		w.Exercises = append(w.Exercises, we)
		byID[we.ID] = len(w.Exercises) - 1
	}
	if err := rows.Err(); err != nil {
		return Workout{}, fmt.Errorf("store: iterate workout exercises: %w", err)
	}
	if w.Exercises == nil {
		w.Exercises = []WorkoutExercise{}
	}

	setRows, err := s.pool.Query(ctx, `
		select s.id, s.workout_exercise_id, s.position, s.kind, s.weight_kg, s.added_load_kg,
		       s.reps, s.reps_per_side, s.duration_s, s.distance_m, s.rir, s.rpe,
		       s.is_completed, s.e1rm_kg, s.volume_kg
		from workout_sets s
		join workout_exercises we on we.id = s.workout_exercise_id
		where we.workout_session_id = $1
		order by we.position, s.position`, workoutID)
	if err != nil {
		return Workout{}, fmt.Errorf("store: get workout sets: %w", err)
	}
	defer setRows.Close()

	for setRows.Next() {
		var set WorkoutSet
		var owner string
		if err := setRows.Scan(&set.ID, &owner, &set.Position, &set.Kind, &set.WeightKg, &set.AddedLoadKg,
			&set.Reps, &set.RepsPerSide, &set.DurationS, &set.DistanceM, &set.RIR, &set.RPE,
			&set.IsCompleted, &set.E1RMKg, &set.VolumeKg); err != nil {
			return Workout{}, fmt.Errorf("store: scan workout set: %w", err)
		}
		if idx, ok := byID[owner]; ok {
			w.Exercises[idx].Sets = append(w.Exercises[idx].Sets, set)
		}
	}
	if err := setRows.Err(); err != nil {
		return Workout{}, fmt.Errorf("store: iterate workout sets: %w", err)
	}

	if err := s.attachPrevious(ctx, userID, workoutID, w.LocalDate, w.Exercises); err != nil {
		return Workout{}, err
	}
	return w, nil
}

// attachPrevious fills each exercise with the most recent earlier performance.
func (s *Store) attachPrevious(ctx context.Context, userID, workoutID, beforeDate string, exercises []WorkoutExercise) error {
	if len(exercises) == 0 {
		return nil
	}

	rows, err := s.pool.Query(ctx, `
		with last_sessions as (
			select distinct on (we.exercise_id) we.exercise_id, ws.id as session_id, ws.local_date
			from workout_exercises we
			join workout_sessions ws on ws.id = we.workout_session_id
			where we.exercise_id in (
				select exercise_id from workout_exercises where workout_session_id = $1
			)
			and ws.user_id = $2
			and ws.status = 'completed'
			and ws.id <> $1
			and ws.local_date <= $3::date
			order by we.exercise_id, ws.local_date desc, ws.started_at desc nulls last
		)
		select ls.exercise_id, ls.local_date, s.position, s.kind, s.weight_kg, s.added_load_kg,
		       s.reps, s.reps_per_side, s.duration_s, s.distance_m, s.rir, s.rpe, s.is_completed
		from last_sessions ls
		join workout_exercises we2
		  on we2.workout_session_id = ls.session_id and we2.exercise_id = ls.exercise_id
		join workout_sets s on s.workout_exercise_id = we2.id
		order by ls.exercise_id, s.position`,
		workoutID, userID, beforeDate)
	if err != nil {
		return fmt.Errorf("store: previous performances: %w", err)
	}
	defer rows.Close()

	index := map[string]int{}
	for i := range exercises {
		index[exercises[i].ExerciseID] = i
	}

	for rows.Next() {
		var exerciseID string
		var date time.Time
		var set WorkoutSet
		if err := rows.Scan(&exerciseID, &date, &set.Position, &set.Kind, &set.WeightKg, &set.AddedLoadKg,
			&set.Reps, &set.RepsPerSide, &set.DurationS, &set.DistanceM, &set.RIR, &set.RPE,
			&set.IsCompleted); err != nil {
			return fmt.Errorf("store: scan previous set: %w", err)
		}
		idx, ok := index[exerciseID]
		if !ok {
			continue
		}
		if exercises[idx].Previous == nil {
			exercises[idx].Previous = &PreviousPerformance{Date: date.Format("2006-01-02"), Sets: []WorkoutSet{}}
		}
		exercises[idx].Previous.Sets = append(exercises[idx].Previous.Sets, set)
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("store: iterate previous sets: %w", err)
	}
	return nil
}

// SaveWorkout replaces a session's contents, recomputes derived values, and
// bumps the version. It is the single write path for logging, finishing and
// editing past sessions.
func (s *Store) SaveWorkout(ctx context.Context, userID, workoutID string, in WorkoutInput) (Workout, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return Workout{}, fmt.Errorf("store: begin save workout: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var currentVersion int
	var existingBodyweight *float64
	err = tx.QueryRow(ctx,
		`select version, bodyweight_kg from workout_sessions where id = $1 and user_id = $2 for update`,
		workoutID, userID).Scan(&currentVersion, &existingBodyweight)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workout{}, ErrNotFound
	}
	if err != nil {
		return Workout{}, fmt.Errorf("store: lock workout: %w", err)
	}
	if currentVersion != in.Version {
		return Workout{}, ErrVersionConflict
	}

	bodyweight := in.BodyweightKg
	if bodyweight == nil {
		bodyweight = existingBodyweight
	}

	// Read the plan snapshot before the rows are replaced.
	targets, err := loadTargets(ctx, tx, workoutID)
	if err != nil {
		return Workout{}, err
	}

	// Exercise visibility and bodyweight flags are needed for the volume math.
	exerciseMeta := map[string]struct {
		bodyweight bool
	}{
	}
	for _, ex := range in.Exercises {
		if ex.ExerciseID == "" {
			return Workout{}, ErrInvalidExercise
		}
		if _, seen := exerciseMeta[ex.ExerciseID]; seen {
			continue
		}
		var usesBodyweight bool
		err := tx.QueryRow(ctx, `
			select uses_bodyweight from exercises
			where id = $1 and (user_id is null or user_id = $2)`,
			ex.ExerciseID, userID).Scan(&usesBodyweight)
		if errors.Is(err, pgx.ErrNoRows) {
			return Workout{}, ErrInvalidExercise
		}
		if err != nil {
			return Workout{}, fmt.Errorf("store: check exercise: %w", err)
		}
		exerciseMeta[ex.ExerciseID] = struct {
			bodyweight bool
		}{bodyweight: usesBodyweight}
	}

	if _, err := tx.Exec(ctx, `delete from workout_exercises where workout_session_id = $1`, workoutID); err != nil {
		return Workout{}, fmt.Errorf("store: clear workout exercises: %w", err)
	}

	var totalVolume float64
	var workingSets int
	var inputs []training.SetInput

	for _, ex := range in.Exercises {
		exerciseID := newID()
		// Preserve the plan snapshot the session was started from. Targets are
		// server-owned: a client edit must not rewrite what the athlete was
		// asked to do. Exercises added later have no plan and stay null.
		if _, err := tx.Exec(ctx, `
			insert into workout_exercises
				(id, workout_session_id, exercise_id, position, rest_seconds, notes,
				 target_sets, target_reps_min, target_reps_max, target_weight_kg)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
			exerciseID, workoutID, ex.ExerciseID, ex.Position, ex.RestSeconds, ex.Notes,
			targets[ex.ExerciseID].sets, targets[ex.ExerciseID].repsMin,
			targets[ex.ExerciseID].repsMax, targets[ex.ExerciseID].weightKg,
		); err != nil {
			return Workout{}, fmt.Errorf("store: insert workout exercise: %w", err)
		}

		usesBodyweight := exerciseMeta[ex.ExerciseID].bodyweight
		inputs = inputs[:0]

		for _, set := range ex.Sets {
			if !training.ValidKind(set.Kind) {
				return Workout{}, fmt.Errorf("store: invalid set kind %q", set.Kind)
			}
			input := training.SetInput{
				Kind:           set.Kind,
				WeightKg:       derefFloat(set.WeightKg),
				AddedLoadKg:    derefFloat(set.AddedLoadKg),
				BodyweightKg:   derefFloat(bodyweight),
				Reps:           derefInt(set.Reps),
				UsesBodyweight: usesBodyweight,
			}
			inputs = append(inputs, input)

			volume := training.SetVolume(input)
			e1rm, reliable := training.Estimate1RM(
				derefFloat(set.WeightKg)+derefFloat(set.AddedLoadKg), derefInt(set.Reps))
			if !reliable || !training.IsWorkingSet(set.Kind) {
				e1rm = 0
			}

			var e1rmPtr *float64
			if e1rm > 0 {
				e1rmPtr = &e1rm
			}
			volumePtr := volume

			if _, err := tx.Exec(ctx, `
				insert into workout_sets
					(id, workout_exercise_id, position, kind, weight_kg, added_load_kg, reps, reps_per_side,
					 duration_s, distance_m, rir, rpe, is_completed, e1rm_kg, volume_kg)
				values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
				newID(), exerciseID, set.Position, set.Kind, set.WeightKg, set.AddedLoadKg,
				set.Reps, set.RepsPerSide, set.DurationS, set.DistanceM, set.RIR, set.RPE,
				set.IsCompleted, e1rmPtr, volumePtr,
			); err != nil {
				return Workout{}, fmt.Errorf("store: insert workout set: %w", err)
			}
		}

		totals := training.SumSets(inputs)
		totalVolume += totals.VolumeKg
		workingSets += totals.WorkingSets
	}

	if _, err := tx.Exec(ctx, `
		update workout_sessions set
			name = $2, local_date = $3::date, status = $4, started_at = $5, ended_at = $6,
			session_rpe = $7, notes = $8, bodyweight_kg = $9,
			volume_kg = $10, working_sets = $11, version = version + 1, updated_at = now()
		where id = $1`,
		workoutID, in.Name, in.LocalDate, in.Status, in.StartedAt, in.EndedAt,
		in.SessionRPE, in.Notes, bodyweight, totalVolume, workingSets); err != nil {
		return Workout{}, fmt.Errorf("store: update workout: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return Workout{}, fmt.Errorf("store: commit workout: %w", err)
	}
	return s.GetWorkout(ctx, userID, workoutID)
}

// ListWorkouts returns sessions newest first.
func (s *Store) ListWorkouts(ctx context.Context, userID string, from, to *string, limit int) ([]WorkoutSummary, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.pool.Query(ctx, `
		select ws.id, ws.name, ws.local_date, ws.status, ws.started_at, ws.ended_at,
		       ws.routine_id, r.name, ws.volume_kg, ws.working_sets, ws.version,
		       ws.duration_seconds, ws.accumulated_active_seconds, ws.active_segment_started_at,
		       (select count(distinct we.exercise_id) from workout_exercises we
		         where we.workout_session_id = ws.id)
		from workout_sessions ws
		left join routines r on r.id = ws.routine_id
		where ws.user_id = $1
		  and ws.status <> 'discarded'
		  and ($2::date is null or ws.local_date >= $2::date)
		  and ($3::date is null or ws.local_date <= $3::date)
		order by ws.local_date desc, ws.started_at desc nulls last
		limit $4`, userID, from, to, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list workouts: %w", err)
	}
	defer rows.Close()

	out := make([]WorkoutSummary, 0, 32)
	for rows.Next() {
		var w WorkoutSummary
		var localDate time.Time
		var accumulated int64
		var segmentStart *time.Time
		if err := rows.Scan(&w.ID, &w.Name, &localDate, &w.Status, &w.StartedAt, &w.EndedAt,
			&w.RoutineID, &w.RoutineName, &w.VolumeKg, &w.WorkingSets, &w.Version,
			&w.DurationSeconds, &accumulated, &segmentStart, &w.ExerciseCount); err != nil {
			return nil, fmt.Errorf("store: scan workout summary: %w", err)
		}
		w.LocalDate = localDate.Format("2006-01-02")
		w.ElapsedSeconds, w.ServerNow = timerFields(w.Status, accumulated, segmentStart, w.DurationSeconds, time.Now().UTC())
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate workouts: %w", err)
	}
	return out, nil
}

// DeleteWorkout removes a session and everything that hangs off it.
func (s *Store) DeleteWorkout(ctx context.Context, userID, workoutID string) error {
	tag, err := s.pool.Exec(ctx,
		`delete from workout_sessions where id = $1 and user_id = $2`, workoutID, userID)
	if err != nil {
		return fmt.Errorf("store: delete workout: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func derefInt(v *int) int {
	if v == nil {
		return 0
	}
	return *v
}

// targetSnapshot is the planned target copied into a session when it starts.
type targetSnapshot struct {
	sets    *int
	repsMin *int
	repsMax *int
	weightKg *float64
}

func loadTargets(ctx context.Context, tx pgx.Tx, workoutID string) (map[string]targetSnapshot, error) {
	rows, err := tx.Query(ctx, `
		select exercise_id, target_sets, target_reps_min, target_reps_max, target_weight_kg
		from workout_exercises where workout_session_id = $1`, workoutID)
	if err != nil {
		return nil, fmt.Errorf("store: load plan snapshot: %w", err)
	}
	defer rows.Close()

	out := map[string]targetSnapshot{}
	for rows.Next() {
		var exerciseID string
		var snapshot targetSnapshot
		if err := rows.Scan(&exerciseID, &snapshot.sets, &snapshot.repsMin, &snapshot.repsMax, &snapshot.weightKg); err != nil {
			return nil, fmt.Errorf("store: scan plan snapshot: %w", err)
		}
		out[exerciseID] = snapshot
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate plan snapshot: %w", err)
	}
	return out, nil
}

func derefFloat(v *float64) float64 {
	if v == nil {
		return 0
	}
	return *v
}
