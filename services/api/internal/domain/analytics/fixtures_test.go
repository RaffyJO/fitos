// SPDX-License-Identifier: AGPL-3.0-or-later

package analytics

import (
	"math"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/testsupport"
)

// The fixture is synthetic. Its expectations were computed by hand from the rows
// in the file, which is what makes this a check rather than a snapshot of
// whatever the code happened to do.
const fixturePath = "testdata/synthetic_history.json"

func inputFromFixture(t *testing.T, h testsupport.History) Input {
	t.Helper()

	in := Input{}
	for _, a := range h.Activities {
		in.Activities = append(in.Activities, ActivityRow{
			LocalDate:  mustDate(t, a.LocalDate),
			TypeKey:    a.TypeKey,
			DistanceM:  a.DistanceM,
			DurationS:  a.DurationS,
			ElevationM: a.ElevationM,
			AvgHR:      a.AvgHR,
		})
	}
	for _, w := range h.Workouts {
		in.Workouts = append(in.Workouts, WorkoutRow{
			LocalDate:   mustDate(t, w.LocalDate),
			VolumeKg:    w.VolumeKg,
			WorkingSets: w.WorkingSets,
		})
	}
	for _, s := range h.Sleep {
		in.Sleep = append(in.Sleep, SleepRow{Date: mustDate(t, s.Date), TotalS: s.TotalS})
	}
	for _, v := range h.HRV {
		in.HRV = append(in.HRV, HRVRow{Date: mustDate(t, v.Date), LastNightAvg: v.LastNightAvg})
	}
	for _, w := range h.Weight {
		in.Weight = append(in.Weight, WeightRow{Date: mustDate(t, w.Date), WeightKg: w.WeightKg})
	}
	return in
}

func mustDate(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, ok := ParseDate(raw)
	if !ok {
		t.Fatalf("fixture date %q is invalid", raw)
	}
	return parsed
}

func assertMatchesFixture(t *testing.T, label string, got Period, want testsupport.Period) {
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
	if want.DaysTotal != 0 && got.DaysTotal != want.DaysTotal {
		t.Errorf("%s: days total = %d, want %d", label, got.DaysTotal, want.DaysTotal)
	}

	closeEnough := func(what string, got, want float64) {
		if math.Abs(got-want) > 0.011 {
			t.Errorf("%s: %s = %v, want %v", label, what, got, want)
		}
	}

	closeEnough("running distance", got.RunningDistanceM, want.RunningDistanceM)
	closeEnough("running duration", got.RunningDurationS, want.RunningDurationS)
	closeEnough("running elevation", got.RunningElevationM, want.RunningElevationM)
	closeEnough("strength volume", got.StrengthVolumeKg, want.StrengthVolumeKg)

	if got.RunningSessions != want.RunningSessions {
		t.Errorf("%s: running sessions = %d, want %d", label, got.RunningSessions, want.RunningSessions)
	}
	if got.StrengthSets != want.StrengthSets {
		t.Errorf("%s: strength sets = %d, want %d", label, got.StrengthSets, want.StrengthSets)
	}
	if got.StrengthSessions != want.StrengthSessions {
		t.Errorf("%s: strength sessions = %d, want %d", label, got.StrengthSessions, want.StrengthSessions)
	}
	if got.ActiveDays != want.ActiveDays {
		t.Errorf("%s: active days = %d, want %d", label, got.ActiveDays, want.ActiveDays)
	}

	assertOptional(t, label+" pace", got.RunningPaceSPerKm, want.RunningPaceSPerKm)
	assertOptional(t, label+" avg HR", got.RunningAvgHR, want.RunningAvgHR)
	assertOptional(t, label+" sleep hours", got.SleepHoursAvg, want.SleepHoursAvg)
	assertOptional(t, label+" hrv", got.HRVAvg, want.HRVAvg)
	assertOptional(t, label+" weight", got.WeightKgAvg, want.WeightKgAvg)

	if want.SleepNights != 0 && got.SleepNights != want.SleepNights {
		t.Errorf("%s: sleep nights = %d, want %d", label, got.SleepNights, want.SleepNights)
	}
	if want.HRVNights != 0 && got.HRVNights != want.HRVNights {
		t.Errorf("%s: hrv nights = %d, want %d", label, got.HRVNights, want.HRVNights)
	}
	if want.WeightEntries != 0 && got.WeightEntries != want.WeightEntries {
		t.Errorf("%s: weight entries = %d, want %d", label, got.WeightEntries, want.WeightEntries)
	}
	if want.RunningHRCoverage != 0 && got.RunningHRCoverage != want.RunningHRCoverage {
		t.Errorf("%s: hr coverage = %d, want %d", label, got.RunningHRCoverage, want.RunningHRCoverage)
	}
}

func assertOptional(t *testing.T, label string, got, want *float64) {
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

func TestSyntheticFixtureMatchesExpectedSummaries(t *testing.T) {
	history, err := testsupport.LoadHistory(fixturePath)
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}

	in := inputFromFixture(t, history)
	snapshot := Build(in, Options{
		Timezone:     history.Timezone,
		WeekStartsOn: history.WeekStartsOn,
		Today:        mustDate(t, history.Today),
		Weeks:        4,
		Months:       2,
	})

	// The named historical week must appear with exactly the values in the file.
	var found bool
	for _, week := range snapshot.Weeks {
		if week.Start == "2026-10-19" {
			found = true
			assertMatchesFixture(t, "week 2026-10-19", week, history.Expected.Week20261019)
		}
	}
	if !found {
		t.Fatal("the fixture week 2026-10-19 is missing from the series; buckets must be dense")
	}

	assertMatchesFixture(t, "current week", snapshot.CurrentWeek, history.Expected.CurrentWeek)
	assertMatchesFixture(t, "current month", snapshot.CurrentMonth, history.Expected.CurrentMonth)
}

// Every bucket must equal the sum of the rows that fall inside it: this is the
// property that keeps a weekly chart consistent with a monthly one.
func TestBucketsPartitionTheRowsWithoutLossOrDoubleCounting(t *testing.T) {
	history, err := testsupport.LoadHistory(fixturePath)
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}
	in := inputFromFixture(t, history)

	snapshot := Build(in, Options{
		Timezone:     history.Timezone,
		WeekStartsOn: history.WeekStartsOn,
		Today:        mustDate(t, history.Today),
		Weeks:        4,
		Months:       2,
	})

	var weekDistance, weekVolume float64
	for _, week := range snapshot.Weeks {
		weekDistance += week.RunningDistanceM
		weekVolume += week.StrengthVolumeKg
	}

	var monthDistance, monthVolume float64
	for _, month := range snapshot.Months {
		monthDistance += month.RunningDistanceM
		monthVolume += month.StrengthVolumeKg
	}

	// October's runs (23 km) and sessions (3.5 t) fall inside both windows.
	if math.Abs(weekDistance-monthDistance) > 0.011 {
		t.Fatalf("weekly total %v != monthly total %v", weekDistance, monthDistance)
	}
	if math.Abs(weekVolume-monthVolume) > 0.011 {
		t.Fatalf("weekly volume %v != monthly volume %v", weekVolume, monthVolume)
	}
	if math.Abs(monthDistance-23000) > 0.011 {
		t.Fatalf("total distance = %v, want the fixture's 23000", monthDistance)
	}
}

// A missing night must not become a zero-hour night.
func TestMissingMeasurementDoesNotLowerTheAverage(t *testing.T) {
	history, err := testsupport.LoadHistory(fixturePath)
	if err != nil {
		t.Fatalf("load fixture: %v", err)
	}

	// The fixture has a null sleep row on 2026-10-28; the current week must
	// average only the one measured night.
	if history.Expected.CurrentWeek.SleepNights != 1 {
		t.Fatalf("fixture expectation is inconsistent: %d nights", history.Expected.CurrentWeek.SleepNights)
	}

	snapshot := Build(inputFromFixture(t, history), Options{
		Timezone:     history.Timezone,
		WeekStartsOn: history.WeekStartsOn,
		Today:        mustDate(t, history.Today),
		Weeks:        2,
		Months:       1,
	})
	if snapshot.CurrentWeek.SleepHoursAvg == nil || *snapshot.CurrentWeek.SleepHoursAvg != 6 {
		t.Fatalf("sleep average = %v, want 6 hours from the single measured night",
			snapshot.CurrentWeek.SleepHoursAvg)
	}
}
