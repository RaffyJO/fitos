// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"fmt"
)

// Exercise is a catalogue entry as the API returns it.
type Exercise struct {
	ID               string   `json:"id"`
	Slug             string   `json:"slug"`
	Name             string   `json:"name"`
	Category         string   `json:"category"`
	MovementPattern  *string  `json:"movement_pattern"`
	Mechanic         *string  `json:"mechanic"`
	Difficulty       *string  `json:"difficulty"`
	IsUnilateral     bool     `json:"is_unilateral"`
	IsTimed          bool     `json:"is_timed"`
	UsesBodyweight   bool     `json:"uses_bodyweight"`
	InstructionsMD   string   `json:"instructions_md"`
	Source           string   `json:"source"`
	License          string   `json:"license"`
	PrimaryMuscles   []string `json:"primary_muscles"`
	SecondaryMuscles []string `json:"secondary_muscles"`
	Equipment        []string `json:"equipment"`
	IsCustom         bool     `json:"is_custom"`
}

// ListExercises returns the shared catalogue plus the caller's own exercises.
//
// The ownership predicate is part of the query, not a post-filter: a custom
// exercise belonging to someone else is simply not visible.
func (s *Store) ListExercises(ctx context.Context, userID, search string, limit int) ([]Exercise, error) {
	if limit <= 0 || limit > 200 {
		limit = 100
	}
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
		where e.archived_at is null
		  and (e.user_id is null or e.user_id = $1)
		  and (
		        $2 = ''
		     or e.name ilike '%' || $2 || '%'
		     or e.slug ilike '%' || $2 || '%'
		     or exists (
		          select 1 from exercise_aliases a
		          where a.exercise_id = e.id and a.alias ilike '%' || $2 || '%'
		        )
		      )
		order by (e.user_id is not null) desc, e.name asc
		limit $3`, userID, search, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list exercises: %w", err)
	}
	defer rows.Close()

	out := make([]Exercise, 0, 32)
	for rows.Next() {
		var e Exercise
		if err := rows.Scan(
			&e.ID, &e.Slug, &e.Name, &e.Category, &e.MovementPattern, &e.Mechanic, &e.Difficulty,
			&e.IsUnilateral, &e.IsTimed, &e.UsesBodyweight, &e.InstructionsMD,
			&e.Source, &e.License, &e.IsCustom,
			&e.PrimaryMuscles, &e.SecondaryMuscles, &e.Equipment,
		); err != nil {
			return nil, fmt.Errorf("store: scan exercise: %w", err)
		}
		out = append(out, e)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate exercises: %w", err)
	}
	return out, nil
}

// CountExercisesVisible returns how many exercises the caller can see. Used by
// the readiness endpoint and tests.
func (s *Store) CountExercisesVisible(ctx context.Context, userID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx,
		`select count(*) from exercises where archived_at is null and (user_id is null or user_id = $1)`,
		userID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("store: count exercises: %w", err)
	}
	return n, nil
}
