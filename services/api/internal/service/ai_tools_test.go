// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai"
	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// These tests deliberately use a zero-value store: everything below is rejected
// or computed before any query runs, which is the property being checked.

func testRunner() *toolRunner {
	return &toolRunner{
		today:        time.Date(2026, 10, 29, 0, 0, 0, 0, time.UTC),
		location:     time.UTC,
		weekStartsOn: 1,
	}
}

func call(name, args string) ai.ToolCall {
	return ai.ToolCall{ID: "call_1", Name: name, Arguments: args}
}

func TestEveryDeclaredToolIsOnTheAllowlist(t *testing.T) {
	declared := map[string]bool{}
	for _, spec := range coachTools() {
		declared[spec.Name] = true
		if !allowed(spec.Name) {
			t.Errorf("tool %q is declared but not allowlisted", spec.Name)
		}
		var schema map[string]any
		if err := json.Unmarshal(spec.Parameters, &schema); err != nil {
			t.Errorf("tool %q has an unparseable schema: %v", spec.Name, err)
		}
		if schema["type"] != "object" {
			t.Errorf("tool %q schema must be an object schema", spec.Name)
		}
		if schema["additionalProperties"] != false {
			t.Errorf("tool %q must set additionalProperties: false", spec.Name)
		}
	}
	for _, name := range ToolNames {
		if !declared[name] {
			t.Errorf("tool %q is allowlisted but not declared to the model", name)
		}
	}
}

func TestUnknownToolIsRefused(t *testing.T) {
	_, _, err := testRunner().run(context.Background(), call("run_sql", `{"sql":"select * from users"}`))
	if !errors.Is(err, ErrToolNotAllowed) {
		t.Fatalf("err = %v, want ErrToolNotAllowed", err)
	}
}

func TestToolArgumentsAreStrict(t *testing.T) {
	cases := []struct {
		name string
		tool string
		args string
	}{
		{"unknown field", "get_training_summary", `{"from":"2026-10-01","to":"2026-10-10","user_id":"someone-else"}`},
		{"bad from", "get_training_summary", `{"from":"01-10-2026"}`},
		{"bad to", "get_training_summary", `{"from":"2026-10-01","to":"yesterday"}`},
		{"reversed", "get_training_summary", `{"from":"2026-10-10","to":"2026-10-01"}`},
		{"future", "get_training_summary", `{"from":"2026-10-01","to":"2027-01-01"}`},
		{"too long", "get_training_summary", `{"from":"2022-01-01","to":"2026-10-01"}`},
		{"not json", "get_workout_history", `{"from":`},
		{"wrong type", "get_workout_history", `{"limit":"many"}`},
		{"missing exercise", "get_exercise_history", `{}`},
		{"recovery too long", "get_recovery", `{"from":"2026-01-01","to":"2026-10-01"}`},
		{"goals takes nothing", "get_goals", `{"limit":10}`},
		{"trailing content", "get_goals", `{} {}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := testRunner().run(context.Background(), call(tc.tool, tc.args))
			if err == nil {
				t.Fatal("expected a validation error")
			}
			if !errors.Is(err, ErrInvalidArguments) {
				t.Fatalf("err = %v, want ErrInvalidArguments", err)
			}
			// The message is sent back to the model, so it must never contain data.
			if strings.Contains(err.Error(), "someone-else") {
				t.Fatalf("error leaked an argument value: %v", err)
			}
		})
	}
}

func TestWindowDefaultsAndBounds(t *testing.T) {
	from, to, err := testRunner().window(rangeArgs{}, 400, 30)
	if err != nil {
		t.Fatalf("window: %v", err)
	}
	if got := to.Format(analytics.DateLayout); got != "2026-10-29" {
		t.Fatalf("to = %s, want today", got)
	}
	if got := from.Format(analytics.DateLayout); got != "2026-09-30" {
		t.Fatalf("from = %s, want 29 days earlier", got)
	}

	// A single day is allowed.
	if _, _, err := testRunner().window(rangeArgs{From: "2026-10-29", To: "2026-10-29"}, 400, 30); err != nil {
		t.Fatalf("single day range: %v", err)
	}
	// Exactly the maximum is allowed.
	if _, _, err := testRunner().window(rangeArgs{From: "2026-08-01", To: "2026-10-29"}, 90, 30); err != nil {
		t.Fatalf("90-day range should be allowed: %v", err)
	}
	if _, _, err := testRunner().window(rangeArgs{From: "2026-07-31", To: "2026-10-29"}, 90, 30); !errors.Is(err, ErrInvalidArguments) {
		t.Fatalf("91-day range err = %v, want invalid", err)
	}
}

func TestProposePlanValidatesBeforeTouchingTheCatalogue(t *testing.T) {
	cases := []struct {
		name string
		args string
	}{
		{"no name", `{"rationale":"because","days":[{"name":"A","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]}]}`},
		{"no rationale", `{"name":"Plan","days":[{"name":"A","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]}]}`},
		{"no days", `{"name":"Plan","rationale":"because","days":[]}`},
		{"too many days", `{"name":"Plan","rationale":"because","days":[{"name":"A","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"B","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"C","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"D","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"E","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"F","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"G","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]},{"name":"H","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5}]}]}`},
		{"zero sets", `{"name":"Plan","rationale":"because","days":[{"name":"A","exercises":[{"exercise_id":"x","sets":0,"reps_min":5,"reps_max":5}]}]}`},
		{"inverted reps", `{"name":"Plan","rationale":"because","days":[{"name":"A","exercises":[{"exercise_id":"x","sets":3,"reps_min":8,"reps_max":5}]}]}`},
		{"absurd load", `{"name":"Plan","rationale":"because","days":[{"name":"A","exercises":[{"exercise_id":"x","sets":3,"reps_min":5,"reps_max":5,"weight_kg":900}]}]}`},
		{"missing exercise", `{"name":"Plan","rationale":"because","days":[{"name":"A","exercises":[{"sets":3,"reps_min":5,"reps_max":5}]}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := testRunner().run(context.Background(), call("propose_plan", tc.args))
			if err == nil {
				t.Fatal("expected a validation error")
			}
			if !errors.Is(err, ErrInvalidArguments) {
				t.Fatalf("err = %v, want ErrInvalidArguments", err)
			}
		})
	}
}

func TestProposePlanValidatesRuns(t *testing.T) {
	base := `"name":"Week","rationale":"because"`
	cases := []struct {
		name string
		runs string
	}{
		{"bad weekday", `[{"weekday":"funday","kind":"easy","distance_km":5}]`},
		{"bad kind", `[{"weekday":"monday","kind":"sprint","distance_km":5}]`},
		{"no distance or duration", `[{"weekday":"monday","kind":"easy"}]`},
		{"absurd distance", `[{"weekday":"monday","kind":"long","distance_km":400}]`},
		{"absurd duration", `[{"weekday":"monday","kind":"easy","duration_min":900}]`},
		{"duplicate weekday", `[{"weekday":"monday","kind":"easy","distance_km":5},{"weekday":"monday","kind":"long","distance_km":12}]`},
		{"too many runs", `[{"weekday":"monday","kind":"easy","distance_km":5},{"weekday":"tuesday","kind":"easy","distance_km":5},{"weekday":"wednesday","kind":"easy","distance_km":5},{"weekday":"thursday","kind":"easy","distance_km":5},{"weekday":"friday","kind":"easy","distance_km":5},{"weekday":"saturday","kind":"easy","distance_km":5},{"weekday":"sunday","kind":"easy","distance_km":5},{"weekday":"monday","kind":"easy","distance_km":5}]`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, _, err := testRunner().run(context.Background(), call("propose_plan",
				`{`+base+`,"runs":`+tc.runs+`}`))
			if !errors.Is(err, ErrInvalidArguments) {
				t.Fatalf("err = %v, want ErrInvalidArguments", err)
			}
		})
	}

	// Both halves empty is still refused.
	if _, _, err := testRunner().run(context.Background(),
		call("propose_plan", `{"name":"Week","rationale":"because"}`)); !errors.Is(err, ErrInvalidArguments) {
		t.Fatalf("err = %v, want ErrInvalidArguments for a plan with nothing in it", err)
	}
}

func TestNextWeekdayAndRunLabels(t *testing.T) {
	thursday := time.Date(2026, time.October, 29, 0, 0, 0, 0, time.UTC) // a Thursday

	if got := nextWeekday(thursday, "thursday").Format("2006-01-02"); got != "2026-10-29" {
		t.Fatalf("same weekday = %s, want today", got)
	}
	if got := nextWeekday(thursday, "friday").Format("2006-01-02"); got != "2026-10-30" {
		t.Fatalf("friday = %s", got)
	}
	if got := nextWeekday(thursday, "wednesday").Format("2006-01-02"); got != "2026-11-04" {
		t.Fatalf("wednesday = %s, want next week", got)
	}

	km := 8.0
	duration := 30
	if label := (plannedRun{Kind: "easy", DistanceKm: &km}).Label(); label != "Easy run · 8 km" {
		t.Fatalf("label = %q", label)
	}
	if label := (plannedRun{Kind: "recovery", DurationMin: &duration}).Label(); label != "Recovery run · 30 min" {
		t.Fatalf("label = %q", label)
	}
	if label := (plannedRun{Kind: "long", DistanceKm: &km, Note: "hilly"}).Label(); label != "Long run · 8 km · hilly" {
		t.Fatalf("label = %q", label)
	}
}

func TestNarrativeNumbersMustComeFromTheMetrics(t *testing.T) {
	metrics, err := json.Marshal(map[string]any{
		"distance_m": 81400.0,
		"display": map[string]any{
			"running_distance_km": 81.4,
			"running_pace_s_per_km": 445.0,
			"strength_volume_kg": 12400.0,
		},
		"period_from": "2026-10-01",
		"period_to":   "2026-10-31",
	})
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	honest := "You ran 81.4 km at 7:25 per km, moving 12400 kg in 3 sessions."
	if bad := unverifiedNumbers(honest, metrics); len(bad) > 0 {
		t.Fatalf("honest narrative rejected: %v", bad)
	}

	invented := "You ran 92.5 km at 7:25 per km."
	if bad := unverifiedNumbers(invented, metrics); len(bad) != 1 || bad[0] != "92.5" {
		t.Fatalf("invented number not caught: %v", bad)
	}

	// Years and dates are in the metrics; a report may state them.
	if bad := unverifiedNumbers("Between 2026-10-01 and 2026-10-31.", metrics); len(bad) > 0 {
		t.Fatalf("period dates rejected: %v", bad)
	}

	// Small integers are sentence furniture and are allowed on purpose.
	if bad := unverifiedNumbers("You completed 4 sessions across 2 weeks.", metrics); len(bad) > 0 {
		t.Fatalf("small counts rejected: %v", bad)
	}

	// Thousands separators and rounding must not create false positives.
	if bad := unverifiedNumbers("Volume was 12,400 kg.", metrics); len(bad) > 0 {
		t.Fatalf("separator handling failed: %v", bad)
	}
}

func TestTemplateNarrativeStatesMissingData(t *testing.T) {
	metrics := ReportMetrics{
		PeriodKind:  ReportWeek,
		PeriodStart: "2026-10-19",
		PeriodEnd:   "2026-10-25",
		Totals:      analytics.Period{},
		Missing:     missingData(analytics.Period{}),
	}

	text := templateNarrative(metrics)
	for _, want := range []string{"Training", "Endurance", "Recovery", "Next steps", "No running was imported", "No sleep or HRV data"} {
		if !strings.Contains(text, want) {
			t.Errorf("template missing %q:\n%s", want, text)
		}
	}
	if !strings.Contains(text, "do not show that one metric caused another") {
		t.Errorf("template must carry the correlation disclaimer:\n%s", text)
	}
}

func TestRoutineInputFromDraftCarriesTargets(t *testing.T) {
	weight := 82.5
	rest := 180
	draft := PlanDraft{
		Name:      "Base block",
		Goal:      "strength",
		Rationale: "because",
		Days: []plannedDay{{
			Name: "Day A",
			Exercises: []plannedExercise{{
				ExerciseID:   "ex-1",
				ExerciseName: "Back Squat",
				Sets:         5,
				RepsMin:      3,
				RepsMax:      5,
				WeightKg:     &weight,
				RestSeconds:  &rest,
				Notes:        "brace",
			}},
		}},
	}

	input := routineInputFromDraft(draft)
	if input.Name != "Base block" || input.Goal == nil || *input.Goal != "strength" {
		t.Fatalf("name/goal = %q/%v", input.Name, input.Goal)
	}
	if len(input.Days) != 1 || input.Days[0].Position != 0 || input.Days[0].Name != "Day A" {
		t.Fatalf("days = %+v", input.Days)
	}
	exercise := input.Days[0].Exercises[0]
	if exercise.ExerciseID != "ex-1" || *exercise.TargetSets != 5 || *exercise.TargetRepsMin != 3 || *exercise.TargetRepsMax != 5 {
		t.Fatalf("targets = %+v", exercise)
	}
	if exercise.TargetWeightKg == nil || *exercise.TargetWeightKg != 82.5 {
		t.Fatalf("weight = %v", exercise.TargetWeightKg)
	}
	if exercise.RestSeconds == nil || *exercise.RestSeconds != 180 {
		t.Fatalf("rest = %v", exercise.RestSeconds)
	}
	if exercise.Notes == nil || *exercise.Notes != "brace" {
		t.Fatalf("notes = %v", exercise.Notes)
	}
}

func TestPickExercisePrefersAnExactName(t *testing.T) {
	matches := []store.Exercise{
		{ID: "1", Name: "Front Squat"},
		{ID: "2", Name: "Back Squat"},
	}
	picked, ok := pickExercise(matches, "back squat")
	if !ok || picked.ID != "2" {
		t.Fatalf("picked = %+v, ok = %v", picked, ok)
	}
	if _, ok := pickExercise(matches, "squat"); ok {
		t.Fatal("an ambiguous name must not be guessed")
	}
	if only, ok := pickExercise([]store.Exercise{{ID: "9", Name: "Deadlift"}}, "dead"); !ok || only.ID != "9" {
		t.Fatal("a single fuzzy match should be accepted")
	}
}

func TestLocalTodayUsesTheAthleteZone(t *testing.T) {
	service := &AIService{}
	location, today := service.localToday(store.Settings{Timezone: "Asia/Jakarta"})
	if location.String() != "Asia/Jakarta" {
		t.Fatalf("location = %s", location)
	}
	if today.Location() != time.UTC || today.Hour() != 0 {
		t.Fatalf("today must be a UTC midnight calendar day, got %v", today)
	}

	// An unknown zone must not fail the whole turn.
	location, _ = service.localToday(store.Settings{Timezone: "Mars/Olympus"})
	if location.String() != "UTC" {
		t.Fatalf("fallback location = %s, want UTC", location)
	}
}
