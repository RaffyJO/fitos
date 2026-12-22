// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// The timer's whole point is that the client does not own the duration, so these
// tests drive the lifecycle through the API and assert on server state.

// startSession opens a workout for the account and returns it.
func startSession(t *testing.T, c *client, name string) store.Workout {
	t.Helper()
	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{
		"name":       name,
		"local_date": time.Now().UTC().Format("2006-01-02"),
	})
	wantStatus(t, rec, http.StatusCreated)
	return decode[store.Workout](t, rec)
}

func TestWorkoutLifecyclePauseResumeFinish(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	started := startSession(t, c, "Timer test")
	if started.Status != "in_progress" {
		t.Fatalf("status = %q, want in_progress", started.Status)
	}
	if started.StartedAt == nil {
		t.Fatal("started_at was not recorded")
	}

	// The active endpoint finds it, so a reload can resume the same timer.
	rec := c.do(http.MethodGet, "/api/v1/workouts/active", nil)
	wantStatus(t, rec, http.StatusOK)
	active := decode[struct {
		Workout *store.Workout `json:"workout"`
	}](t, rec)
	if active.Workout == nil || active.Workout.ID != started.ID {
		t.Fatalf("active workout = %+v, want %s", active.Workout, started.ID)
	}

	// Let a second tick so the segment has something to accumulate.
	time.Sleep(1100 * time.Millisecond)

	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/pause", nil)
	wantStatus(t, rec, http.StatusOK)
	paused := decode[store.Workout](t, rec)
	if paused.Status != "paused" {
		t.Fatalf("status = %q, want paused", paused.Status)
	}
	if paused.ElapsedSeconds < 1 {
		t.Fatalf("elapsed = %d after ~1s of activity", paused.ElapsedSeconds)
	}

	// Pausing again is a harmless no-op: a double click must not add time or
	// error out. The state stays paused and the clock stays frozen.
	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/pause", nil)
	wantStatus(t, rec, http.StatusOK)
	if again := decode[store.Workout](t, rec); again.Status != "paused" || again.ElapsedSeconds != paused.ElapsedSeconds {
		t.Fatalf("repeated pause changed the session: %+v", again)
	}

	// Pausing a finished workout, on the other hand, is an invalid transition.

	// While paused the clock does not move.
	frozen := paused.ElapsedSeconds
	time.Sleep(1200 * time.Millisecond)
	rec = c.do(http.MethodGet, "/api/v1/workouts/"+started.ID, nil)
	wantStatus(t, rec, http.StatusOK)
	if got := decode[store.Workout](t, rec).ElapsedSeconds; got != frozen {
		t.Fatalf("elapsed moved while paused: %d -> %d", frozen, got)
	}

	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/resume", nil)
	wantStatus(t, rec, http.StatusOK)
	if got := decode[store.Workout](t, rec).Status; got != "in_progress" {
		t.Fatalf("status after resume = %q", got)
	}

	time.Sleep(1100 * time.Millisecond)
	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/finish", nil)
	wantStatus(t, rec, http.StatusOK)
	finished := decode[store.Workout](t, rec)
	if finished.Status != "completed" {
		t.Fatalf("status = %q, want completed", finished.Status)
	}
	if finished.DurationSeconds == nil {
		t.Fatal("duration_seconds was not persisted")
	}
	// Two active segments of about a second each, and no time for the pause.
	total := *finished.DurationSeconds
	if total < 2 || total > 6 {
		t.Fatalf("duration = %d s, want roughly 2-6 (pause must not be counted)", total)
	}
	if finished.EndedAt == nil {
		t.Fatal("ended_at was not recorded")
	}

	// Finishing again must not move the duration: it is frozen.
	time.Sleep(1100 * time.Millisecond)
	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/finish", nil)
	wantStatus(t, rec, http.StatusOK)
	if again := decode[store.Workout](t, rec); again.DurationSeconds == nil || *again.DurationSeconds != total {
		t.Fatalf("repeated finish changed the duration: %v -> %v", total, again.DurationSeconds)
	}

	// A finished workout cannot be restarted, and its clock cannot be paused.
	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/resume", nil)
	wantStatus(t, rec, http.StatusConflict)
	rec = c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/pause", nil)
	wantStatus(t, rec, http.StatusConflict)

	rec = c.do(http.MethodGet, "/api/v1/workouts/active", nil)
	wantStatus(t, rec, http.StatusOK)
	if active := decode[struct {
		Workout *store.Workout `json:"workout"`
	}](t, rec); active.Workout != nil {
		t.Fatalf("a finished workout is still active: %+v", active.Workout)
	}
}

func TestOnlyOneLiveWorkoutPerAccount(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	first := startSession(t, c, "First")

	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{
		"name":       "Second",
		"local_date": time.Now().UTC().Format("2006-01-02"),
	})
	wantStatus(t, rec, http.StatusConflict)
	if !containsCode(rec.Body.String(), "workout_in_progress") {
		t.Fatalf("body = %s", rec.Body.String())
	}

	// Discarding the first frees the slot, and the discarded row leaves the list.
	rec = c.do(http.MethodPost, "/api/v1/workouts/"+first.ID+"/discard", nil)
	wantStatus(t, rec, http.StatusOK)
	if got := decode[store.Workout](t, rec).Status; got != "discarded" {
		t.Fatalf("status = %q, want discarded", got)
	}

	second := startSession(t, c, "Second")
	if second.ID == first.ID {
		t.Fatal("discarded session was reused")
	}

	rec = c.do(http.MethodGet, "/api/v1/workouts", nil)
	wantStatus(t, rec, http.StatusOK)
	for _, w := range decode[struct {
		Workouts []store.WorkoutSummary `json:"workouts"`
	}](t, rec).Workouts {
		if w.ID == first.ID || w.Status == "discarded" {
			t.Fatalf("a discarded session is still listed: %+v", w)
		}
	}
}

func TestWorkoutSummaryNumbers(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	rec := c.do(http.MethodGet, "/api/v1/exercises?search=Back%20Squat", nil)
	wantStatus(t, rec, http.StatusOK)
	exercises := decode[struct {
		Exercises []store.Exercise `json:"exercises"`
	}](t, rec)
	if len(exercises.Exercises) == 0 {
		t.Fatal("Back Squat is missing from the seeded catalogue")
	}
	squat := exercises.Exercises[0]
	if len(squat.PrimaryMuscles) == 0 {
		t.Fatal("the seeded squat has no muscle mapping; migration 0010 did not run")
	}

	started := startSession(t, c, "Summary test")

	// Two working sets and one warm-up: the warm-up must not count.
	rec = c.do(http.MethodPut, "/api/v1/workouts/"+started.ID, map[string]any{
		"name":        "Summary test",
		"local_date":  time.Now().UTC().Format("2006-01-02"),
		"version":     started.Version,
		"session_rpe": nil,
		"notes":       nil,
		"exercises": []any{map[string]any{
			"exercise_id": squat.ID,
			"position":    0,
			"sets": []any{
				map[string]any{"position": 0, "kind": "warmup", "weight_kg": 60, "reps": 10, "is_completed": true},
				map[string]any{"position": 1, "kind": "working", "weight_kg": 100, "reps": 5, "is_completed": true},
				map[string]any{"position": 2, "kind": "working", "weight_kg": 100, "reps": 5, "is_completed": true},
				map[string]any{"position": 3, "kind": "working", "weight_kg": 110, "reps": 3, "is_completed": false},
			},
		}},
	})
	wantStatus(t, rec, http.StatusOK)

	time.Sleep(1100 * time.Millisecond)
	wantStatus(t, c.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/finish", nil), http.StatusOK)

	rec = c.do(http.MethodGet, "/api/v1/workouts/"+started.ID+"/summary", nil)
	wantStatus(t, rec, http.StatusOK)
	payload := decode[struct {
		Summary store.WorkoutStats          `json:"summary"`
		Records []store.ExerciseRecord      `json:"records"`
	}](t, rec)

	summary := payload.Summary
	if summary.ExerciseCount != 1 {
		t.Fatalf("exercises = %d, want 1", summary.ExerciseCount)
	}
	if summary.SetCount != 3 {
		t.Fatalf("completed sets = %d, want 3", summary.SetCount)
	}
	if summary.WorkingSets != 2 {
		t.Fatalf("working sets = %d, want 2 (the warm-up is excluded)", summary.WorkingSets)
	}
	if summary.RepCount != 10 {
		t.Fatalf("reps = %d, want 10 (warm-up excluded, uncompleted set excluded)", summary.RepCount)
	}
	if summary.VolumeKg != 1000 {
		t.Fatalf("volume = %v, want 1000 (100x5 + 100x5)", summary.VolumeKg)
	}
	if summary.DurationSeconds == nil || *summary.DurationSeconds < 1 {
		t.Fatalf("duration = %v", summary.DurationSeconds)
	}
	if len(summary.Muscles) == 0 {
		t.Fatal("no muscle aggregation")
	}
	if summary.Muscles[0].Muscle == "" || summary.Muscles[0].Share <= 0 {
		t.Fatalf("muscle row = %+v", summary.Muscles[0])
	}

	// A record should appear for the squat, set on this session's date.
	if len(payload.Records) == 0 {
		t.Fatal("no personal record reported for a first-ever squat session")
	}
}

func TestMonthlyStatsCountDaysAndSessionsSeparately(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	day := "2026-09-14"
	for i := 0; i < 2; i++ {
		rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{
			"name":       fmt.Sprintf("Session %d", i+1),
			"local_date": day,
		})
		wantStatus(t, rec, http.StatusCreated)
		workout := decode[store.Workout](t, rec)
		time.Sleep(1050 * time.Millisecond)
		wantStatus(t, c.do(http.MethodPost, "/api/v1/workouts/"+workout.ID+"/finish", nil), http.StatusOK)
	}

	rec := c.do(http.MethodGet, "/api/v1/workouts/stats/monthly?month=2026-09", nil)
	wantStatus(t, rec, http.StatusOK)
	stats := decode[store.MonthlyStats](t, rec)

	if stats.Workouts != 2 {
		t.Fatalf("workouts = %d, want 2", stats.Workouts)
	}
	if stats.ActiveDays != 1 {
		t.Fatalf("active days = %d, want 1 (two sessions, one date)", stats.ActiveDays)
	}
	if len(stats.Days) != 1 || stats.Days[0] != day {
		t.Fatalf("days = %v", stats.Days)
	}
	if stats.DurationSeconds < 2 {
		t.Fatalf("duration = %d s", stats.DurationSeconds)
	}

	// An empty month is a valid answer, not an error.
	rec = c.do(http.MethodGet, "/api/v1/workouts/stats/monthly?month=2026-02", nil)
	wantStatus(t, rec, http.StatusOK)
	if empty := decode[store.MonthlyStats](t, rec); empty.Workouts != 0 {
		t.Fatalf("february = %+v", empty)
	}

	rec = c.do(http.MethodGet, "/api/v1/workouts/stats/monthly?month=nonsense", nil)
	wantStatus(t, rec, http.StatusBadRequest)
}

func TestWorkoutTimerIsScopedToItsOwner(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	owner := registerOwner(t, h)
	started := startSession(t, owner, "Private session")

	other := h.client()
	other.register("timer-other@example.com", "Other")

	rec := other.do(http.MethodGet, "/api/v1/workouts/"+started.ID, nil)
	wantStatus(t, rec, http.StatusNotFound)

	rec = other.do(http.MethodPost, "/api/v1/workouts/"+started.ID+"/pause", nil)
	wantStatus(t, rec, http.StatusNotFound)

	rec = other.do(http.MethodGet, "/api/v1/workouts/"+started.ID+"/summary", nil)
	wantStatus(t, rec, http.StatusNotFound)

	rec = other.do(http.MethodGet, "/api/v1/workouts/active", nil)
	wantStatus(t, rec, http.StatusOK)
	if active := decode[struct {
		Workout *store.Workout `json:"workout"`
	}](t, rec); active.Workout != nil {
		t.Fatal("another account sees someone else's live workout")
	}
}

// containsCode reports whether a problem body carries the given code.
func containsCode(body, code string) bool {
	return len(body) > 0 && (indexOf(body, code) >= 0)
}

func indexOf(haystack, needle string) int {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return i
		}
	}
	return -1
}
