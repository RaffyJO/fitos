// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
	"time"
)

// BodyWeightEntry is one weigh-in.
type BodyWeightEntry struct {
	ID         string  `json:"id"`
	MeasuredOn string  `json:"measured_on"`
	WeightKg   float64 `json:"weight_kg"`
	Note       *string `json:"note"`
	Source     string  `json:"source"`
	Version    int     `json:"version"`
}

// ListBodyWeight returns weigh-ins newest first.
func (s *Store) ListBodyWeight(ctx context.Context, userID string, from, to *string) ([]BodyWeightEntry, error) {
	rows, err := s.pool.Query(ctx, `
		select id, measured_on, weight_kg, note, source, version
		from body_weight_entries
		where user_id = $1
		  and ($2::date is null or measured_on >= $2::date)
		  and ($3::date is null or measured_on <= $3::date)
		order by measured_on desc`, userID, from, to)
	if err != nil {
		return nil, fmt.Errorf("store: list bodyweight: %w", err)
	}
	defer rows.Close()

	out := make([]BodyWeightEntry, 0, 64)
	for rows.Next() {
		var e BodyWeightEntry
		var date time.Time
		if err := rows.Scan(&e.ID, &date, &e.WeightKg, &e.Note, &e.Source, &e.Version); err != nil {
			return nil, fmt.Errorf("store: scan bodyweight: %w", err)
		}
		e.MeasuredOn = date.Format("2006-01-02")
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate bodyweight: %w", err)
	}
	return out, nil
}

// SaveBodyWeight records one manual weigh-in per day, replacing an earlier one
// on the same date.
func (s *Store) SaveBodyWeight(ctx context.Context, userID, date string, weightKg float64, note *string) (BodyWeightEntry, error) {
	var out BodyWeightEntry
	var measured time.Time

	err := s.pool.QueryRow(ctx, `
		insert into body_weight_entries (id, user_id, measured_on, weight_kg, note, source)
		values ($1, $2, $3::date, $4, $5, 'manual')
		on conflict (user_id, measured_on) where source = 'manual'
		do update set weight_kg = excluded.weight_kg, note = excluded.note,
		              updated_at = now(), version = body_weight_entries.version + 1
		returning id, measured_on, weight_kg, note, source, version`,
		newID(), userID, date, weightKg, note,
	).Scan(&out.ID, &measured, &out.WeightKg, &out.Note, &out.Source, &out.Version)
	if err != nil {
		return BodyWeightEntry{}, fmt.Errorf("store: save bodyweight: %w", err)
	}
	out.MeasuredOn = measured.Format("2006-01-02")
	return out, nil
}

// DeleteBodyWeight removes a manual weigh-in.
func (s *Store) DeleteBodyWeight(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx,
		`delete from body_weight_entries where id = $1 and user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("store: delete bodyweight: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// GetExercise returns one visible exercise.
func (s *Store) GetExercise(ctx context.Context, userID, exerciseID string) (Exercise, error) {
	rows, err := s.pool.Query(ctx, `
		select e.id, e.slug, e.name, e.category, e.movement_pattern, e.mechanic, e.difficulty,
		       e.is_unilateral, e.is_timed, e.uses_bodyweight, e.instructions_md,
		       e.source, e.license, (e.user_id is not null) as is_custom,
		       coalesce((
		           select array_agg(m.slug order by m.slug)
		           from exercise_muscles em join muscles m on m.id = em.muscle_id
		           where em.exercise_id = e.id and em.role = 'primary'
		       ), '{}') as primary_muscles,
		       coalesce((
		           select array_agg(m.slug order by m.slug)
		           from exercise_muscles em join muscles m on m.id = em.muscle_id
		           where em.exercise_id = e.id and em.role = 'secondary'
		       ), '{}') as secondary_muscles,
		       coalesce((
		           select array_agg(q.slug order by q.slug)
		           from exercise_equipment ee join equipment q on q.id = ee.equipment_id
		           where ee.exercise_id = e.id
		       ), '{}') as equipment
		from exercises e
		where e.id = $1 and e.archived_at is null and (e.user_id is null or e.user_id = $2)`,
		exerciseID, userID)
	if err != nil {
		return Exercise{}, fmt.Errorf("store: get exercise: %w", err)
	}
	defer rows.Close()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Exercise{}, fmt.Errorf("store: get exercise: %w", err)
		}
		return Exercise{}, ErrNotFound
	}

	var e Exercise
	if err := rows.Scan(
		&e.ID, &e.Slug, &e.Name, &e.Category, &e.MovementPattern, &e.Mechanic, &e.Difficulty,
		&e.IsUnilateral, &e.IsTimed, &e.UsesBodyweight, &e.InstructionsMD,
		&e.Source, &e.License, &e.IsCustom,
		&e.PrimaryMuscles, &e.SecondaryMuscles, &e.Equipment,
	); err != nil {
		return Exercise{}, fmt.Errorf("store: scan exercise: %w", err)
	}
	return e, nil
}
