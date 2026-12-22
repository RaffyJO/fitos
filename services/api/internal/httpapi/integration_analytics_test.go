// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/domain/analytics"
	"github.com/fitos-app/fitos/services/api/internal/store"
	"github.com/fitos-app/fitos/services/api/internal/testsupport"
)

// analyticsFixturePath is the same synthetic file the domain test uses, so the
// arithmetic and the SQL layer are checked against one set of hand-computed
// numbers rather than two drifting sets.
const analyticsFixturePath = "../domain/analytics/testdata/synthetic_history.json"

func loadHistory(t *testing.T) testsupport.History {
	t.Helper()
	history, err := testsupport.LoadHistory(analyticsFixturePath)
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	return history
}

// seedHistory writes the fixture into Postgres for one account.
func seedHistory(t *testing.T, h *harness, userID string, history testsupport.History) {
	t.Helper()
	ctx := context.Background()

	for index, a := range history.Activities {
		_, err := h.store.Pool().Exec(ctx, `
			insert into garmin_activities
				(user_id, activity_id, name, type_key, start_time_gmt, local_date,
				 local_date_source, distance_m, duration_s, elevation_gain_m, avg_hr)
			values ($1,$2,$3,$4,$5::date + time '06:00', $5::date, 'start_time_local', $6,$7,$8,$9)`,
			userID, int64(900000+index), "Synthetic "+a.TypeKey, a.TypeKey, a.LocalDate,
			a.DistanceM, a.DurationS, a.ElevationM, a.AvgHR)
		if err != nil {
			t.Fatalf("seed activity: %v", err)
		}
	}

	for _, w := range history.Workouts {
		if _, err := h.store.Pool().Exec(ctx, `
			insert into workout_sessions (user_id, name, local_date, status, volume_kg, working_sets)
			values ($1, 'Synthetic session', $2::date, 'completed', $3, $4)`,
			userID, w.LocalDate, w.VolumeKg, w.WorkingSets); err != nil {
			t.Fatalf("seed workout: %v", err)
		}
	}

	for _, s := range history.Sleep {
		if _, err := h.store.Pool().Exec(ctx, `
			insert into sleep_sessions (user_id, sleep_date, total_s)
			values ($1, $2::date, $3)`, userID, s.Date, s.TotalS); err != nil {
			t.Fatalf("seed sleep: %v", err)
		}
	}

	for _, v := range history.HRV {
		if _, err := h.store.Pool().Exec(ctx, `
			insert into hrv_readings (user_id, hrv_date, last_night_avg)
			values ($1, $2::date, $3)`, userID, v.Date, v.LastNightAvg); err != nil {
			t.Fatalf("seed hrv: %v", err)
		}
	}

	for _, w := range history.Weight {
		if _, err := h.store.Pool().Exec(ctx, `
			insert into body_weight_entries (user_id, measured_on, weight_kg, source)
			values ($1, $2::date, $3, 'manual')`, userID, w.Date, w.WeightKg); err != nil {
			t.Fatalf("seed weight: %v", err)
		}
	}
}

// assertPeriodMatches compares a computed period with the fixture expectation.
func assertPeriodMatches(t *testing.T, label string, got analytics.Period, want testsupport.Period) {
	t.Helper()

	if want.Start != "" && got.Start != want.Start {
		t.Errorf("%s: start = %q, want %q", label, got.Start, want.Start)
	}
	if got.Partial != want.Partial {
		t.Errorf("%s: partial = %v, want %v", label, got.Partial, want.Partial)
	}
	if want.DaysCovered != 0 && got.DaysCovered != want.DaysCovered {
		t.Errorf("%s: days covered = %d, want %d", label, got.DaysCovered, want.DaysCovered)
	}

	near := func(what string, got, want float64) {
		if math.Abs(got-want) > 0.011 {
			t.Errorf("%s: %s = %v, want %v", label, what, got, want)
		}
	}
	near("running distance", got.RunningDistanceM, want.RunningDistanceM)
	near("running duration", got.RunningDurationS, want.RunningDurationS)
	near("running elevation", got.RunningElevationM, want.RunningElevationM)
	near("strength volume", got.StrengthVolumeKg, want.StrengthVolumeKg)

	if got.RunningSessions != want.RunningSessions {
		t.Errorf("%s: running sessions = %d, want %d", label, got.RunningSessions, want.RunningSessions)
	}
	if got.StrengthSessions != want.StrengthSessions {
		t.Errorf("%s: strength sessions = %d, want %d", label, got.StrengthSessions, want.StrengthSessions)
	}
	if got.StrengthSets != want.StrengthSets {
		t.Errorf("%s: strength sets = %d, want %d", label, got.StrengthSets, want.StrengthSets)
	}
	if got.ActiveDays != want.ActiveDays {
		t.Errorf("%s: active days = %d, want %d", label, got.ActiveDays, want.ActiveDays)
	}

	checkOptional(t, label+" pace", got.RunningPaceSPerKm, want.RunningPaceSPerKm)
	checkOptional(t, label+" avg HR", got.RunningAvgHR, want.RunningAvgHR)
	checkOptional(t, label+" sleep", got.SleepHoursAvg, want.SleepHoursAvg)
	checkOptional(t, label+" hrv", got.HRVAvg, want.HRVAvg)
	checkOptional(t, label+" weight", got.WeightKgAvg, want.WeightKgAvg)

	if want.SleepNights != 0 && got.SleepNights != want.SleepNights {
		t.Errorf("%s: sleep nights = %d, want %d", label, got.SleepNights, want.SleepNights)
	}
	if want.WeightEntries != 0 && got.WeightEntries != want.WeightEntries {
		t.Errorf("%s: weight entries = %d, want %d", label, got.WeightEntries, want.WeightEntries)
	}
}

func checkOptional(t *testing.T, label string, got, want *float64) {
	t.Helper()
	switch {
	case want == nil && got != nil:
		t.Errorf("%s = %v, want unset", label, *got)
	case want != nil && got == nil:
		t.Errorf("%s is unset, want %v", label, *want)
	case want != nil && got != nil && math.Abs(*got-*want) > 0.011:
		t.Errorf("%s = %v, want %v", label, *got, *want)
	}
}

// ---------------------------------------------------------------- tests

// The weekly and monthly summaries must equal the source rows written to
// Postgres, bucket by bucket.
func TestAnalyticsMatchSeededSourceRecords(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	userID := mustUserID(t, c)

	history := loadHistory(t)
	seedHistory(t, h, userID, history)

	today, ok := analytics.ParseDate(history.Today)
	if !ok {
		t.Fatalf("fixture today is invalid: %q", history.Today)
	}

	// The store is called directly with a fixed "today" so the test does not
	// depend on the wall clock.
	snapshot, err := h.store.Dashboard(context.Background(), userID, history.Today, 4, 2)
	if err != nil {
		t.Fatalf("dashboard: %v", err)
	}
	_ = today

	if snapshot.Timezone == "" {
		t.Error("timezone must be reported")
	}
	if snapshot.Today != history.Today {
		t.Errorf("today = %q, want %q", snapshot.Today, history.Today)
	}

	var foundWeek bool
	for _, week := range snapshot.Weeks {
		if week.Start == "2026-10-19" {
			foundWeek = true
			assertPeriodMatches(t, "week 2026-10-19", week, history.Expected.Week20261019)
		}
	}
	if !foundWeek {
		t.Fatal("the fixture week is missing; the series must be dense")
	}

	assertPeriodMatches(t, "current week", snapshot.CurrentWeek, history.Expected.CurrentWeek)
	assertPeriodMatches(t, "current month", snapshot.CurrentMonth, history.Expected.CurrentMonth)
}

// The endpoint must return a structurally complete report with the source labels
// the UI relies on, computed from the athlete's own clock.
func TestAnalyticsEndpointReturnsALabelledSnapshot(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	seedHistory(t, h, mustUserID(t, c), loadHistory(t))

	rec := c.do(http.MethodGet, "/api/v1/stats/analytics?weeks=6&months=3", nil)
	wantStatus(t, rec, http.StatusOK)

	snapshot := decode[analytics.Snapshot](t, rec)
	if len(snapshot.Weeks) != 6 {
		t.Fatalf("weeks = %d, want 6", len(snapshot.Weeks))
	}
	if len(snapshot.Months) != 3 {
		t.Fatalf("months = %d, want 3", len(snapshot.Months))
	}
	if snapshot.Sources["running_distance"] != analytics.SourceGarmin {
		t.Errorf("running distance source = %q", snapshot.Sources["running_distance"])
	}
	if snapshot.Sources["strength_volume"] != analytics.SourceCalculated {
		t.Errorf("strength volume source = %q", snapshot.Sources["strength_volume"])
	}
	if snapshot.Sources["sleep"] != analytics.SourceGarmin {
		t.Errorf("sleep source = %q", snapshot.Sources["sleep"])
	}

	// The current bucket is always partial and always the last of its series.
	last := snapshot.Weeks[len(snapshot.Weeks)-1]
	if !last.Partial {
		t.Error("the bucket containing today must be marked partial")
	}
	if snapshot.CurrentWeek.Start != last.Start {
		t.Error("current_week must be the last element of weeks")
	}
}

func TestAnalyticsEndpointRejectsOutOfRangeParameters(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	for _, query := range []string{"?weeks=0", "?weeks=1000", "?months=0", "?months=61", "?weeks=abc"} {
		rec := c.do(http.MethodGet, "/api/v1/stats/analytics"+query, nil)
		wantStatus(t, rec, http.StatusBadRequest)
	}
}

// Editing a logged session must move every aggregate that depends on it, because
// the numbers are computed on read rather than cached.
func TestEditingAHistoricalWorkoutChangesTheAnalytics(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)
	userID := mustUserID(t, c)

	// One session dated inside the week of 2026-10-19.
	rec := c.do(http.MethodPost, "/api/v1/workouts", map[string]any{
		"name": "Squat day", "local_date": "2026-10-20",
	})
	wantStatus(t, rec, http.StatusCreated)
	workout := decode[store.Workout](t, rec)

	readWeek := func() analytics.Period {
		snapshot, err := h.store.Dashboard(context.Background(), userID, "2026-10-29", 4, 2)
		if err != nil {
			t.Fatalf("dashboard: %v", err)
		}
		for _, week := range snapshot.Weeks {
			if week.Start == "2026-10-19" {
				return week
			}
		}
		t.Fatal("week 2026-10-19 not found")
		return analytics.Period{}
	}

	squat := exerciseID(t, c, "back squat")

	// Log 3 working sets of 100 kg × 5 = 1500 kg.
	rec = c.do(http.MethodPut, "/api/v1/workouts/"+workout.ID, map[string]any{
		"version": workout.Version, "name": "Squat day", "local_date": "2026-10-20",
		"status": "completed",
		"exercises": []any{map[string]any{
			"exercise_id": squat,
			"sets": []any{
				map[string]any{"kind": "working", "weight_kg": 100, "reps": 5},
				map[string]any{"kind": "working", "weight_kg": 100, "reps": 5},
				map[string]any{"kind": "working", "weight_kg": 100, "reps": 5},
			},
		}},
	})
	wantStatus(t, rec, http.StatusOK)
	saved := decode[store.Workout](t, rec)

	before := readWeek()
	if before.StrengthVolumeKg != 1500 || before.StrengthSets != 3 || before.StrengthSessions != 1 {
		t.Fatalf("before edit: %+v", before)
	}

	// Correct the past session: same sets, 90 kg.
	rec = c.do(http.MethodPut, "/api/v1/workouts/"+workout.ID, map[string]any{
		"version": saved.Version, "name": "Squat day", "local_date": "2026-10-20",
		"status": "completed",
		"exercises": []any{map[string]any{
			"exercise_id": squat,
			"sets": []any{
				map[string]any{"kind": "working", "weight_kg": 90, "reps": 5},
				map[string]any{"kind": "working", "weight_kg": 90, "reps": 5},
				map[string]any{"kind": "working", "weight_kg": 90, "reps": 5},
			},
		}},
	})
	wantStatus(t, rec, http.StatusOK)

	after := readWeek()
	if after.StrengthVolumeKg != 1350 {
		t.Fatalf("after edit volume = %v, want 1350", after.StrengthVolumeKg)
	}
	if after.StrengthSets != 3 || after.StrengthSessions != 1 {
		t.Fatalf("after edit sets/sessions = %d/%d", after.StrengthSets, after.StrengthSessions)
	}
	if after.ActiveDays != 1 {
		t.Fatalf("active days = %d, want 1", after.ActiveDays)
	}
}

// Importing the same activities twice must not double the running totals: the
// upsert is keyed on the Garmin activity id.
func TestRepeatedGarminSyncDoesNotChangeTheAnalytics(t *testing.T) {
	fake := newFakeGarminAPI(t)
	fake.setTypeKey("running")
	h := garminHarness(t, fake)
	c := registerOwner(t, h)
	userID := mustUserID(t, c)
	connectGarmin(t, c)

	readTotals := func() (distance float64, sessions int) {
		snapshot, err := h.store.Dashboard(context.Background(), userID, "2026-10-29", 12, 2)
		if err != nil {
			t.Fatalf("dashboard: %v", err)
		}
		for _, week := range snapshot.Weeks {
			distance += week.RunningDistanceM
			sessions += week.RunningSessions
		}
		return distance, sessions
	}

	runSync(t, h, c)
	firstDistance, firstSessions := readTotals()
	if firstSessions == 0 {
		t.Fatal("the fake activity was not counted as a run")
	}

	runSync(t, h, c)
	secondDistance, secondSessions := readTotals()

	if firstDistance != secondDistance || firstSessions != secondSessions {
		t.Fatalf("a second sync changed the totals: %v/%d → %v/%d",
			firstDistance, firstSessions, secondDistance, secondSessions)
	}

	var rows int
	if err := h.store.Pool().QueryRow(context.Background(),
		`select count(*) from garmin_activities where user_id = $1`, userID).Scan(&rows); err != nil {
		t.Fatalf("count: %v", err)
	}
	if rows != 1 {
		t.Fatalf("activity rows = %d, want the fake's single activity", rows)
	}
}

// A partial window must say so, so a Tuesday-to-date figure is never compared as
// a full week.
func TestPartialWindowIsMarkedInThePayload(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	rec := c.do(http.MethodGet, "/api/v1/stats/analytics?weeks=2&months=1", nil)
	wantStatus(t, rec, http.StatusOK)
	snapshot := decode[analytics.Snapshot](t, rec)

	if !snapshot.CurrentWeek.Partial {
		t.Fatal("the current week must be partial")
	}
	if snapshot.CurrentWeek.DaysCovered >= 7 {
		t.Fatalf("covered = %d; today cannot be the last day of the week in a fixed-date fixture",
			snapshot.CurrentWeek.DaysCovered)
	}
	if !snapshot.CurrentMonth.Partial {
		t.Fatal("the current month must be partial")
	}

	// And a week that has fully elapsed is not partial.
	for _, week := range snapshot.Weeks[:len(snapshot.Weeks)-1] {
		if week.Partial {
			t.Errorf("past week %s should be complete", week.Start)
		}
	}
}

// The JSON contract must stay stable: the UI reads these keys directly.
func TestAnalyticsPayloadShape(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	rec := c.do(http.MethodGet, "/api/v1/stats/analytics", nil)
	wantStatus(t, rec, http.StatusOK)

	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode: %v", err)
	}
	for _, key := range []string{"timezone", "today", "week_starts_on", "current_week", "current_month", "weeks", "months", "sources"} {
		if _, ok := raw[key]; !ok {
			t.Errorf("payload is missing %q", key)
		}
	}

	// Absent measurements must serialise as null, never as 0.
	week, ok := raw["current_week"].(map[string]any)
	if !ok {
		t.Fatal("current_week is not an object")
	}
	for _, key := range []string{"sleep_hours_avg", "hrv_avg", "weight_kg_avg", "running_pace_s_per_km"} {
		if week[key] != nil {
			t.Errorf("%s = %v, want null when nothing was measured", key, week[key])
		}
	}

	_ = fmt.Sprintf
	_ = time.Now
}
