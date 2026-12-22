// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// ---------------------------------------------------------------- helpers

func registerOwner(t *testing.T, h *harness) *client {
	t.Helper()
	c := h.client()
	wantStatus(t, c.register("owner@example.com", "Owner"), http.StatusCreated)
	return c
}

func exerciseID(t *testing.T, c *client, query string) string {
	t.Helper()
	rec := c.do(http.MethodGet, "/api/v1/exercises?q="+url.QueryEscape(query), nil)
	wantStatus(t, rec, http.StatusOK)
	body := decode[struct {
		Exercises []store.Exercise `json:"exercises"`
	}](t, rec)
	if len(body.Exercises) == 0 {
		t.Fatalf("no exercise matched %q", query)
	}
	return body.Exercises[0].ID
}

func intPtr(v int) *int          { return &v }
func floatPtr(v float64) *float64 { return &v }

func createRoutine(t *testing.T, c *client, body map[string]any) store.Routine {
	t.Helper()
	rec := c.do(http.MethodPost, "/api/v1/routines", body)
	wantStatus(t, rec, http.StatusCreated)
	return decode[store.Routine](t, rec)
}

// ---------------------------------------------------------------- routines

func TestRoutineLifecycle(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	squat := exerciseID(t, c, "back squat")
	press := exerciseID(t, c, "overhead press")

	created := createRoutine(t, c, map[string]any{
		"name": "Push Pull",
		"goal": "strength",
		"days": []any{
			map[string]any{
				"name": "Push",
				"exercises": []any{
					map[string]any{"exercise_id": press, "target_sets": 4, "target_reps_min": 5, "target_reps_max": 8, "rest_seconds": 150},
				},
			},
			map[string]any{
				"name": "Legs",
				"exercises": []any{
					map[string]any{"exercise_id": squat, "target_sets": 5, "target_reps_min": 3, "target_reps_max": 5, "target_weight_kg": 120},
				},
			},
		},
	})

	if created.VersionNo != 1 || created.DayCount != 2 || created.ExerciseCount != 2 {
		t.Fatalf("unexpected routine: %+v", created)
	}
	if created.Days[1].Exercises[0].TargetWeightKg == nil || *created.Days[1].Exercises[0].TargetWeightKg != 120 {
		t.Fatalf("target weight not stored: %+v", created.Days[1].Exercises[0])
	}

	// Update creates a new version rather than mutating the first.
	rec := c.do(http.MethodPut, "/api/v1/routines/"+created.ID, map[string]any{
		"name": "Push Pull v2",
		"days": []any{
			map[string]any{
				"name": "Push",
				"exercises": []any{
					map[string]any{"exercise_id": press, "target_sets": 3, "target_reps_min": 5, "target_reps_max": 5},
				},
			},
		},
	})
	wantStatus(t, rec, http.StatusOK)
	updated := decode[store.Routine](t, rec)
	if updated.VersionNo != 2 {
		t.Fatalf("version = %d, want 2", updated.VersionNo)
	}
	if updated.DayCount != 1 || updated.ExerciseCount != 1 {
		t.Fatalf("update not applied: %+v", updated)
	}

	// The previous version still exists in the database.
	var versions int
	if err := h.store.Pool().QueryRow(context.Background(),
		`select count(*) from routine_versions where routine_id = $1`, created.ID).Scan(&versions); err != nil {
		t.Fatalf("count versions: %v", err)
	}
	if versions != 2 {
		t.Fatalf("versions = %d, want 2", versions)
	}

	rec = c.do(http.MethodGet, "/api/v1/routines", nil)
	wantStatus(t, rec, http.StatusOK)
	list := decode[struct {
		Routines []store.Routine `json:"routines"`
	}](t, rec)
	if len(list.Routines) != 1 || list.Routines[0].VersionNo != 2 {
		t.Fatalf("list = %+v", list.Routines)
	}

	wantStatus(t, c.do(http.MethodDelete, "/api/v1/routines/"+created.ID, nil), http.StatusNoContent)

	rec = c.do(http.MethodGet, "/api/v1/routines", nil)
	after := decode[struct {
		Routines []store.Routine `json:"routines"`
	}](t, rec)
	if len(after.Routines) != 0 {
		t.Fatalf("archived routine still listed: %+v", after.Routines)
	}
}

func TestRoutineRejectsUnknownExercise(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPost, "/api/v1/routines", map[string]any{
		"name": "Bad",
		"days": []any{
			map[string]any{
				"name": "Day",
				"exercises": []any{
					map[string]any{"exercise_id": "11111111-1111-1111-1111-111111111111"},
				},
			},
		},
	})
	wantStatus(t, rec, http.StatusUnprocessableEntity)
	if code := problemCode(t, rec); code != "invalid_exercise" {
		t.Fatalf("code = %q", code)
	}
}

// ---------------------------------------------------------------- workouts

func TestWorkoutLifecycleAndVolume(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	squat := exerciseID(t, c, "back squat")
	routine := createRoutine(t, c, map[string]any{
		"name": "Legs",
		"days": []any{
			map[string]any{
				"name": "Squat Day",
				"exercises": []any{
					map[string]any{
						"exercise_id": squat, "target_sets": 3,
						"target_reps_min": 5, "target_reps_max": 5, "target_weight_kg": 100,
					},
				},
			},
		},
	})

	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{
		"routine_id":           routine.ID,
		"routine_day_position": 0,
		"local_date":           "2026-10-20",
	})
	wantStatus(t, rec, http.StatusCreated)
	started := decode[store.Workout](t, rec)

	if started.Status != "in_progress" {
		t.Fatalf("status = %q", started.Status)
	}
	if len(started.Exercises) != 1 {
		t.Fatalf("planned exercises not copied: %+v", started.Exercises)
	}
	if len(started.Exercises[0].Sets) != 0 {
		t.Fatalf("a started session must have no sets, got %d", len(started.Exercises[0].Sets))
	}
	if started.Exercises[0].TargetSets == nil || *started.Exercises[0].TargetSets != 3 {
		t.Fatalf("plan targets not copied: %+v", started.Exercises[0])
	}

	// Log: two warm-ups (excluded) and three working sets.
	rec = c.do(http.MethodPut, "/api/v1/workouts/"+started.ID, map[string]any{
		"version":     started.Version,
		"name":        "Squat Day",
		"local_date":  "2026-10-20",
		"status":      "completed",
		"started_at":  "2026-10-20T18:00:00Z",
		"ended_at":    "2026-10-20T19:00:00Z",
		"bodyweight_kg": 82,
		"exercises": []any{
			map[string]any{
				"exercise_id": squat,
				"sets": []any{
					map[string]any{"kind": "warmup", "weight_kg": 60, "reps": 8},
					map[string]any{"kind": "warmup", "weight_kg": 80, "reps": 5},
					map[string]any{"kind": "working", "weight_kg": 100, "reps": 5},
					map[string]any{"kind": "working", "weight_kg": 100, "reps": 5},
					map[string]any{"kind": "working", "weight_kg": 100, "reps": 4},
				},
			},
		},
	})
	wantStatus(t, rec, http.StatusOK)
	saved := decode[store.Workout](t, rec)

	if saved.VolumeKg != 1400 {
		t.Fatalf("volume = %v, want 1400 (warm-ups excluded)", saved.VolumeKg)
	}
	if saved.WorkingSets != 3 {
		t.Fatalf("working sets = %d, want 3", saved.WorkingSets)
	}
	if saved.Version != started.Version+1 {
		t.Fatalf("version = %d", saved.Version)
	}

	// Epley estimate for 100x5 is 116.67 on the working sets, nil on warm-ups.
	working := saved.Exercises[0].Sets[2]
	if working.E1RMKg == nil || *working.E1RMKg != 116.67 {
		t.Fatalf("e1rm = %v, want 116.67", working.E1RMKg)
	}
	if saved.Exercises[0].Sets[0].E1RMKg != nil {
		t.Fatalf("warm-up must not carry an estimate: %v", saved.Exercises[0].Sets[0].E1RMKg)
	}

	// The plan snapshot survives saving: targets are server-owned and must not
	// be rewritten by a client edit, and they must not be lost either.
	rec = c.do(http.MethodGet, "/api/v1/workouts/"+started.ID, nil)
	wantStatus(t, rec, http.StatusOK)
	reloadedWorkout := decode[store.Workout](t, rec)
	if reloadedWorkout.Exercises[0].TargetSets == nil || *reloadedWorkout.Exercises[0].TargetSets != 3 {
		t.Fatalf("plan snapshot lost on save: %+v", reloadedWorkout.Exercises[0])
	}
	if reloadedWorkout.Exercises[0].TargetWeightKg == nil || *reloadedWorkout.Exercises[0].TargetWeightKg != 100 {
		t.Fatalf("target weight lost on save: %+v", reloadedWorkout.Exercises[0])
	}

	// The routine itself is untouched: planned and actual stay separate.
	reloaded, err := h.store.GetRoutine(context.Background(), mustUserID(t, c), routine.ID)
	if err != nil {
		t.Fatalf("reload routine: %v", err)
	}
	if reloaded.Days[0].Exercises[0].TargetSets == nil || *reloaded.Days[0].Exercises[0].TargetSets != 3 {
		t.Fatalf("routine targets changed: %+v", reloaded.Days[0].Exercises[0])
	}
	if len(saved.Exercises[0].Sets) != 5 {
		t.Fatalf("the session lost sets")
	}

	// A second session the same exercise now sees the first as "previous".
	rec = c.do(http.MethodPost, "/api/v1/workouts", map[string]any{
		"name":       "Squat Day",
		"local_date": "2026-10-22",
	})
	wantStatus(t, rec, http.StatusCreated)
	second := decode[store.Workout](t, rec)

	rec = c.do(http.MethodGet, "/api/v1/workouts/"+second.ID, nil)
	wantStatus(t, rec, http.StatusOK)

	// Add the exercise to the second session so previous data is resolved.
	rec = c.do(http.MethodPut, "/api/v1/workouts/"+second.ID, map[string]any{
		"version":    second.Version,
		"name":       "Squat Day",
		"local_date": "2026-10-22",
		"status":     "in_progress",
		"exercises": []any{
			map[string]any{
				"exercise_id": squat,
				"sets":        []any{map[string]any{"kind": "working", "weight_kg": 105, "reps": 5}},
			},
		},
	})
	wantStatus(t, rec, http.StatusOK)
	withPrevious := decode[store.Workout](t, rec)
	if withPrevious.Exercises[0].Previous == nil {
		t.Fatal("expected previous performance to be attached")
	}
	if withPrevious.Exercises[0].Previous.Date != "2026-10-20" {
		t.Fatalf("previous date = %q", withPrevious.Exercises[0].Previous.Date)
	}
	if len(withPrevious.Exercises[0].Previous.Sets) != 5 {
		t.Fatalf("previous sets = %d, want 5", len(withPrevious.Exercises[0].Previous.Sets))
	}
}

func TestBodyweightExerciseVolume(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	pushup := exerciseID(t, c, "push-up")

	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Push-ups", "local_date": "2026-10-20"})
	wantStatus(t, rec, http.StatusCreated)
	w := decode[store.Workout](t, rec)

	rec = c.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
		"version":       w.Version,
		"name":          "Push-ups",
		"local_date":    "2026-10-20",
		"status":        "completed",
		"bodyweight_kg": 80,
		"exercises": []any{
			map[string]any{
				"exercise_id": pushup,
				"sets":        []any{map[string]any{"kind": "working", "reps": 20}},
			},
		},
	})
	wantStatus(t, rec, http.StatusOK)
	saved := decode[store.Workout](t, rec)

	// 80 kg bodyweight x 20 reps, no external load.
	if saved.VolumeKg != 1600 {
		t.Fatalf("volume = %v, want 1600", saved.VolumeKg)
	}
	if saved.Exercises[0].Sets[0].E1RMKg != nil {
		t.Fatal("a bodyweight-only set must not produce an external-load estimate")
	}
}

func TestTimedSetRecordsNoVolume(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	plank := exerciseID(t, c, "plank")

	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Core", "local_date": "2026-10-20"})
	wantStatus(t, rec, http.StatusCreated)
	w := decode[store.Workout](t, rec)

	rec = c.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
		"version":    w.Version,
		"name":       "Core",
		"local_date": "2026-10-20",
		"status":     "completed",
		"exercises": []any{
			map[string]any{
				"exercise_id": plank,
				"sets":        []any{map[string]any{"kind": "timed", "duration_s": 90}},
			},
		},
	})
	wantStatus(t, rec, http.StatusOK)
	saved := decode[store.Workout](t, rec)

	if saved.VolumeKg != 0 || saved.WorkingSets != 0 {
		t.Fatalf("timed set contributed volume: %+v", saved)
	}
	if saved.Exercises[0].Sets[0].DurationS == nil || *saved.Exercises[0].Sets[0].DurationS != 90 {
		t.Fatalf("duration not stored: %+v", saved.Exercises[0].Sets[0])
	}
}

// ---------------------------------------------------------------- statistics

func TestEditingPastWorkoutUpdatesStatistics(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	squat := exerciseID(t, c, "back squat")

	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Squat", "local_date": "2026-09-01"})
	wantStatus(t, rec, http.StatusCreated)
	w := decode[store.Workout](t, rec)

	save := func(version int, weight float64) store.Workout {
		rec := c.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
			"version":    version,
			"name":       "Squat",
			"local_date": "2026-09-01",
			"status":     "completed",
			"exercises": []any{
				map[string]any{
					"exercise_id": squat,
					"sets":        []any{map[string]any{"kind": "working", "weight_kg": weight, "reps": 5}},
				},
			},
		})
		wantStatus(t, rec, http.StatusOK)
		return decode[store.Workout](t, rec)
	}

	saved := save(w.Version, 100)

	recordsFor := func() (float64, float64, int) {
		rec := c.do(http.MethodGet, "/api/v1/stats/records", nil)
		wantStatus(t, rec, http.StatusOK)
		body := decode[struct {
			Records []store.ExerciseRecord `json:"records"`
		}](t, rec)
		if len(body.Records) != 1 {
			t.Fatalf("records = %d", len(body.Records))
		}

		prog := c.do(http.MethodGet, "/api/v1/stats/progression?exercise_id="+squat, nil)
		wantStatus(t, prog, http.StatusOK)
		series := decode[struct {
			Points []store.ProgressionPoint `json:"points"`
		}](t, prog)
		if len(series.Points) != 1 {
			t.Fatalf("progression points = %d", len(series.Points))
		}
		return body.Records[0].E1RMKg, series.Points[0].VolumeKg, series.Points[0].Sets
	}

	e1rm, volume, sets := recordsFor()
	if e1rm != 116.67 || volume != 500 || sets != 1 {
		t.Fatalf("before edit: e1rm=%v volume=%v sets=%v", e1rm, volume, sets)
	}

	// Correct the past session: same reps, lighter bar.
	edited := save(saved.Version, 90)

	e1rm, volume, sets = recordsFor()
	if e1rm != 105 || volume != 450 || sets != 1 {
		t.Fatalf("after edit: e1rm=%v volume=%v sets=%v", e1rm, volume, sets)
	}
	if edited.VolumeKg != 450 {
		t.Fatalf("session volume = %v", edited.VolumeKg)
	}
}

func TestStatisticsAreScopedToTheAccount(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)

	alice := h.client()
	wantStatus(t, alice.register("alice@example.com", "Alice"), http.StatusCreated)
	squat := exerciseID(t, alice, "back squat")

	rec := alice.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Squat", "local_date": "2026-09-01"})
	wantStatus(t, rec, http.StatusCreated)
	w := decode[store.Workout](t, rec)
	rec = alice.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
		"version": w.Version, "name": "Squat", "local_date": "2026-09-01", "status": "completed",
		"exercises": []any{map[string]any{
			"exercise_id": squat,
			"sets":        []any{map[string]any{"kind": "working", "weight_kg": 140, "reps": 5}},
		}},
	})
	wantStatus(t, rec, http.StatusOK)

	bob := h.client()
	wantStatus(t, bob.register("bob@example.com", "Bob"), http.StatusCreated)

	rec = bob.do(http.MethodGet, "/api/v1/stats/records", nil)
	wantStatus(t, rec, http.StatusOK)
	if got := decode[struct {
		Records []store.ExerciseRecord `json:"records"`
	}](t, rec); len(got.Records) != 0 {
		t.Fatalf("bob sees %d of alice's records", len(got.Records))
	}

	rec = bob.do(http.MethodGet, "/api/v1/workouts/"+w.ID, nil)
	wantStatus(t, rec, http.StatusNotFound)

	rec = bob.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
		"version": 1, "name": "Hijack", "local_date": "2026-09-01", "status": "completed",
	})
	wantStatus(t, rec, http.StatusNotFound)

	rec = bob.do(http.MethodDelete, "/api/v1/workouts/"+w.ID, nil)
	wantStatus(t, rec, http.StatusNotFound)
}

// ---------------------------------------------------------------- schedule

func TestScheduleAndCalendar(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	squat := exerciseID(t, c, "back squat")
	routine := createRoutine(t, c, map[string]any{
		"name": "Legs",
		"days": []any{map[string]any{
			"name":      "Squat Day",
			"exercises": []any{map[string]any{"exercise_id": squat, "target_sets": 3}},
		}},
	})

	rec := c.do(http.MethodPut, "/api/v1/schedule", map[string]any{
		"mode": "weekly",
		"week": []any{map[string]any{"weekday": 1, "routine_id": routine.ID, "day_position": 0}},
		"rotation": []any{},
	})
	wantStatus(t, rec, http.StatusOK)

	// 2026-10-26 is a Monday.
	rec = c.do(http.MethodGet, "/api/v1/calendar?from=2026-10-26&to=2026-11-01", nil)
	wantStatus(t, rec, http.StatusOK)
	cal := decode[struct {
		Days []struct {
			Date    string `json:"date"`
			Kind    string `json:"kind"`
			Planned *struct {
				DayName string `json:"day_name"`
			} `json:"planned"`
		} `json:"days"`
	}](t, rec)

	if len(cal.Days) != 7 {
		t.Fatalf("days = %d", len(cal.Days))
	}
	if cal.Days[1].Kind != "rest" {
		t.Fatalf("tuesday = %q, want rest", cal.Days[1].Kind)
	}
	if cal.Days[0].Planned == nil || cal.Days[0].Planned.DayName != "Squat Day" {
		t.Fatalf("monday plan = %+v", cal.Days[0].Planned)
	}

	// Pin a rest day, then remove the pin.
	wantStatus(t, c.do(http.MethodPut, "/api/v1/calendar/2026-10-28", map[string]any{"kind": "rest"}), http.StatusNoContent)
	rec = c.do(http.MethodGet, "/api/v1/calendar?from=2026-10-28&to=2026-10-28", nil)
	pinned := decode[struct {
		Days []struct {
			Kind string `json:"kind"`
		} `json:"days"`
	}](t, rec)
	if pinned.Days[0].Kind != "rest" {
		t.Fatalf("override not applied: %q", pinned.Days[0].Kind)
	}

	wantStatus(t, c.do(http.MethodDelete, "/api/v1/calendar/2026-10-28", nil), http.StatusNoContent)
	wantStatus(t, c.do(http.MethodDelete, "/api/v1/calendar/2026-10-28", nil), http.StatusNotFound)
}

// ---------------------------------------------------------------- bodyweight

func TestBodyWeightLifecycle(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPost, "/api/v1/bodyweight", map[string]any{
		"measured_on": "2026-10-01", "weight_kg": 80.5,
	})
	wantStatus(t, rec, http.StatusCreated)
	entry := decode[store.BodyWeightEntry](t, rec)
	if entry.WeightKg != 80.5 || entry.Source != "manual" {
		t.Fatalf("entry = %+v", entry)
	}

	// A second entry on the same day replaces the first.
	rec = c.do(http.MethodPost, "/api/v1/bodyweight", map[string]any{
		"measured_on": "2026-10-01", "weight_kg": 80.1,
	})
	wantStatus(t, rec, http.StatusCreated)
	if updated := decode[store.BodyWeightEntry](t, rec); updated.ID != entry.ID || updated.WeightKg != 80.1 {
		t.Fatalf("upsert failed: %+v", updated)
	}

	rec = c.do(http.MethodGet, "/api/v1/bodyweight", nil)
	wantStatus(t, rec, http.StatusOK)
	list := decode[struct {
		Count int `json:"count"`
	}](t, rec)
	if list.Count != 1 {
		t.Fatalf("count = %d, want 1", list.Count)
	}

	wantStatus(t, c.do(http.MethodDelete, "/api/v1/bodyweight/"+entry.ID, nil), http.StatusNoContent)
}

// ---------------------------------------------------------------- overview

func TestOverviewCountsOnlyCompletedSessions(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	today := "2026-10-27"
	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Draft", "local_date": today})
	wantStatus(t, rec, http.StatusCreated)

	rec = c.do(http.MethodGet, "/api/v1/stats/overview", nil)
	wantStatus(t, rec, http.StatusOK)
	overview := decode[store.Overview](t, rec)

	if overview.TotalSessions != 0 || overview.SessionsThisWeek != 0 {
		t.Fatalf("draft counted as training: %+v", overview)
	}
	if overview.LastWorkoutOn != nil {
		t.Fatalf("last workout = %v", overview.LastWorkoutOn)
	}
}

func TestRecordsIgnoreSetsFromTheSameSession(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	squat := exerciseID(t, c, "back squat")

	save := func(date string, weight float64) {
		rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Squat", "local_date": date})
		wantStatus(t, rec, http.StatusCreated)
		w := decode[store.Workout](t, rec)
		rec = c.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
			"version": w.Version, "name": "Squat", "local_date": date, "status": "completed",
			"exercises": []any{map[string]any{
				"exercise_id": squat,
				"sets": []any{
					map[string]any{"kind": "working", "weight_kg": weight, "reps": 5},
					map[string]any{"kind": "working", "weight_kg": weight, "reps": 5},
				},
			}},
		})
		wantStatus(t, rec, http.StatusOK)
	}

	// Two identical sets on day one, then a heavier day.
	save("2026-09-01", 100)
	save("2026-09-08", 110)

	rec := c.do(http.MethodGet, "/api/v1/stats/records", nil)
	wantStatus(t, rec, http.StatusOK)
	records := decode[struct {
		Records []store.ExerciseRecord `json:"records"`
	}](t, rec)

	if len(records.Records) != 1 {
		t.Fatalf("records = %d", len(records.Records))
	}
	got := records.Records[0]
	if got.AchievedOn != "2026-09-08" {
		t.Fatalf("achieved on %q, want the later session", got.AchievedOn)
	}
	if got.PreviousE1RM == nil || *got.PreviousE1RM != 116.67 {
		t.Fatalf("previous = %v, want the earlier session's 116.67 (not this session's own set)", got.PreviousE1RM)
	}
	if got.PreviousOn == nil || *got.PreviousOn != "2026-09-01" {
		t.Fatalf("previous on = %v", got.PreviousOn)
	}
}

func TestConsistencyIsDenseAcrossWeeks(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	squat := exerciseID(t, c, "back squat")

	// One session three weeks before "today" plus one this week.
	today := "2026-10-27"
	threeWeeksAgo := "2026-10-06"

	for _, date := range []string{threeWeeksAgo, today} {
		rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{"name": "Squat", "local_date": date})
		wantStatus(t, rec, http.StatusCreated)
		w := decode[store.Workout](t, rec)
		rec = c.do(http.MethodPut, "/api/v1/workouts/"+w.ID, map[string]any{
			"version": w.Version, "name": "Squat", "local_date": date, "status": "completed",
			"exercises": []any{map[string]any{
				"exercise_id": squat,
				"sets":        []any{map[string]any{"kind": "working", "weight_kg": 100, "reps": 5}},
			}},
		})
		wantStatus(t, rec, http.StatusOK)
	}

	rec := c.do(http.MethodGet, "/api/v1/stats/consistency?weeks=6", nil)
	wantStatus(t, rec, http.StatusOK)
	series := decode[struct {
		Weeks []store.WeekPoint `json:"weeks"`
	}](t, rec)

	if len(series.Weeks) != 6 {
		t.Fatalf("weeks = %d, want a dense 6-week series", len(series.Weeks))
	}
	withData := 0
	for _, week := range series.Weeks {
		if week.Sessions > 0 {
			withData++
		}
	}
	if withData != 1 && withData != 2 {
		t.Fatalf("weeks with sessions = %d, want 1 or 2 depending on the clock", withData)
	}
	if series.Weeks[len(series.Weeks)-1].WeekStart > today {
		t.Fatalf("series must end at or before today: %v", series.Weeks[len(series.Weeks)-1])
	}
}

// mustUserID reads the authenticated account id from the current session.
func mustUserID(t *testing.T, c *client) string {
	t.Helper()
	rec := c.me()
	wantStatus(t, rec, http.StatusOK)
	var body struct {
		User struct {
			ID string `json:"id"`
		} `json:"user"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode me: %v", err)
	}
	return body.User.ID
}
