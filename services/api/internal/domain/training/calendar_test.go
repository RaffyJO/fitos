// SPDX-License-Identifier: AGPL-3.0-or-later

package training

import (
	"testing"
	"time"
)

func d(s string) time.Time {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		panic(err)
	}
	return t
}

func plan(name string, day int) PlanRef {
	return PlanRef{RoutineID: "r-" + name, DayPosition: day, RoutineName: name, DayName: name}
}

func TestResolveWeeklyPlan(t *testing.T) {
	// 2026-10-26 is a Monday.
	in := CalendarInput{
		From: d("2026-10-26"),
		To:   d("2026-11-01"),
		Today: d("2026-10-28"),
		Mode: "weekly",
		Week: map[int]PlanRef{
			1: plan("Push", 0), // Monday
			3: plan("Pull", 0), // Wednesday
		},
		Workouts: map[string][]WorkoutRef{},
	}

	days := ResolveCalendar(in)
	if len(days) != 7 {
		t.Fatalf("got %d days", len(days))
	}
	if days[0].Kind != DayMissed || days[0].Planned == nil {
		t.Fatalf("Monday should be a missed planned day, got %+v", days[0])
	}
	if days[1].Kind != DayRest {
		t.Fatalf("Tuesday should be rest, got %q", days[1].Kind)
	}
	if days[2].Kind != DayPlanned {
		t.Fatalf("Wednesday should be planned, got %q", days[2].Kind)
	}
}

func TestResolveMarksCompleted(t *testing.T) {
	in := CalendarInput{
		From:  d("2026-10-26"),
		To:    d("2026-10-26"),
		Today: d("2026-10-27"),
		Mode:  "weekly",
		Week:  map[int]PlanRef{1: plan("Push", 0)},
		Workouts: map[string][]WorkoutRef{
			"2026-10-26": {{ID: "w1", Status: "completed", VolumeKg: 1200}},
		},
	}

	days := ResolveCalendar(in)
	if days[0].Kind != DayCompleted {
		t.Fatalf("kind = %q, want completed", days[0].Kind)
	}
	if len(days[0].Workouts) != 1 {
		t.Fatalf("workouts = %v", days[0].Workouts)
	}
}

func TestResolveRotationAdvances(t *testing.T) {
	rotation := []PlanRef{plan("A", 0), plan("B", 0), plan("C", 0)}
	in := CalendarInput{
		From:            d("2026-10-26"),
		To:              d("2026-10-28"),
		Today:           d("2026-10-26"),
		Mode:            "rotation",
		Rotation:        rotation,
		CompletedBefore: 1, // last completed was A, so the next is B
		Workouts:        map[string][]WorkoutRef{},
	}

	days := ResolveCalendar(in)
	if days[0].Planned == nil || days[0].Planned.RoutineName != "B" {
		t.Fatalf("first day = %+v, want B", days[0].Planned)
	}
	if days[1].Planned == nil || days[1].Planned.RoutineName != "C" {
		t.Fatalf("second day = %+v, want C", days[1].Planned)
	}
	if days[2].Planned == nil || days[2].Planned.RoutineName != "A" {
		t.Fatalf("third day = %+v, want A (wrapped)", days[2].Planned)
	}
}

func TestOverrideWinsAndDoesNotAdvanceRotation(t *testing.T) {
	in := CalendarInput{
		From:     d("2026-10-26"),
		To:       d("2026-10-27"),
		Today:    d("2026-10-26"),
		Mode:     "rotation",
		Rotation: []PlanRef{plan("A", 0), plan("B", 0)},
		Overrides: map[string]Override{
			"2026-10-26": {Kind: "workout", Plan: ptr(plan("Solo", 0))},
		},
		Workouts: map[string][]WorkoutRef{},
	}

	days := ResolveCalendar(in)
	if days[0].Planned == nil || days[0].Planned.RoutineName != "Solo" {
		t.Fatalf("override not applied: %+v", days[0].Planned)
	}
	// The cursor was not consumed, so the next day still starts at A.
	if days[1].Planned == nil || days[1].Planned.RoutineName != "A" {
		t.Fatalf("rotation advanced past an override: %+v", days[1].Planned)
	}
}

func TestRestOverride(t *testing.T) {
	in := CalendarInput{
		From:      d("2026-10-26"),
		To:        d("2026-10-26"),
		Today:     d("2026-10-20"),
		Mode:      "weekly",
		Week:      map[int]PlanRef{1: plan("Push", 0)},
		Overrides: map[string]Override{"2026-10-26": {Kind: "rest"}},
		Workouts:  map[string][]WorkoutRef{},
	}

	days := ResolveCalendar(in)
	if days[0].Kind != DayRest {
		t.Fatalf("kind = %q, want rest", days[0].Kind)
	}
	if days[0].Planned != nil {
		t.Fatalf("planned = %+v, want nil", days[0].Planned)
	}
}

func TestInProgressWorkoutBeatsPlanned(t *testing.T) {
	in := CalendarInput{
		From:  d("2026-10-26"),
		To:    d("2026-10-26"),
		Today: d("2026-10-26"),
		Mode:  "weekly",
		Week:  map[int]PlanRef{1: plan("Push", 0)},
		Workouts: map[string][]WorkoutRef{
			"2026-10-26": {{ID: "w1", Status: "in_progress"}},
		},
	}

	if days := ResolveCalendar(in); days[0].Kind != DayInProgress {
		t.Fatalf("kind = %q, want in_progress", days[0].Kind)
	}
}

func ptr[T any](v T) *T { return &v }
