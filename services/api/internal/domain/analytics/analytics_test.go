// SPDX-License-Identifier: AGPL-3.0-or-later

package analytics

import (
	"math"
	"testing"
	"time"
)

// d parses a date in tests.
func d(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, ok := ParseDate(raw)
	if !ok {
		t.Fatalf("bad date %q", raw)
	}
	return parsed
}

func f(v float64) *float64 { return &v }
func i(v int64) *int64     { return &v }

func approx(t *testing.T, got, want float64, what string) {
	t.Helper()
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("%s = %v, want %v", what, got, want)
	}
}

// ---------------------------------------------------------------- dates

func TestStartOfWeekHonoursTheConfiguredFirstDay(t *testing.T) {
	// 2026-10-29 is a Thursday.
	thursday := d(t, "2026-10-29")

	cases := []struct {
		weekStartsOn int
		want         string
	}{
		{0, "2026-10-25"}, // Sunday
		{1, "2026-10-26"}, // Monday
		{3, "2026-10-28"}, // Wednesday
		{4, "2026-10-29"}, // Thursday itself
	}
	for _, tc := range cases {
		got := StartOfWeek(thursday, tc.weekStartsOn).Format(DateLayout)
		if got != tc.want {
			t.Errorf("weekStartsOn=%d: start = %s, want %s", tc.weekStartsOn, got, tc.want)
		}
	}
}

func TestStartOfWeekTolerantOfAnInvalidSetting(t *testing.T) {
	// Out-of-range values fall back to Monday rather than panicking.
	if got := StartOfWeek(d(t, "2026-10-29"), 99).Format(DateLayout); got != "2026-10-26" {
		t.Fatalf("start = %s, want Monday", got)
	}
}

func TestStartOfMonth(t *testing.T) {
	if got := StartOfMonth(d(t, "2026-10-29")).Format(DateLayout); got != "2026-10-01" {
		t.Fatalf("start = %s", got)
	}
	if got := StartOfMonth(d(t, "2026-02-15")).Format(DateLayout); got != "2026-02-01" {
		t.Fatalf("start = %s", got)
	}
}

// ---------------------------------------------------------------- timezones

func TestLocalDateUsesTheAthleteZone(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta") // UTC+7, no DST
	if err != nil {
		t.Skip("zone data unavailable")
	}

	// 16:59 UTC is 23:59 the same day in Jakarta.
	lateEvening := time.Date(2026, 10, 29, 16, 59, 0, 0, time.UTC)
	if got := LocalDate(lateEvening, jakarta).Format(DateLayout); got != "2026-10-29" {
		t.Fatalf("23:59 local = %s, want 2026-10-29", got)
	}

	// 17:01 UTC is 00:01 the next day in Jakarta — the boundary that silently
	// corrupts daily aggregation when UTC is used.
	justAfterMidnight := time.Date(2026, 10, 29, 17, 1, 0, 0, time.UTC)
	if got := LocalDate(justAfterMidnight, jakarta).Format(DateLayout); got != "2026-10-30" {
		t.Fatalf("00:01 local = %s, want 2026-10-30", got)
	}
	if got := LocalDate(justAfterMidnight, time.UTC).Format(DateLayout); got != "2026-10-29" {
		t.Fatalf("in UTC = %s, want 2026-10-29", got)
	}
}

func TestLocalDateHandlesNepalQuarterHourOffset(t *testing.T) {
	kathmandu, err := time.LoadLocation("Asia/Kathmandu") // UTC+5:45
	if err != nil {
		t.Skip("zone data unavailable")
	}

	// 18:14 UTC is 23:59 in Kathmandu; 18:16 UTC is 00:01 the next day.
	if got := LocalDate(time.Date(2026, 10, 29, 18, 14, 0, 0, time.UTC), kathmandu).Format(DateLayout); got != "2026-10-29" {
		t.Fatalf("23:59 Kathmandu = %s", got)
	}
	if got := LocalDate(time.Date(2026, 10, 29, 18, 16, 0, 0, time.UTC), kathmandu).Format(DateLayout); got != "2026-10-30" {
		t.Fatalf("00:01 Kathmandu = %s", got)
	}
}

// ---------------------------------------------------------------- buckets

func TestWeekBucketsAreDenseAndMarkTheCurrentWeekPartial(t *testing.T) {
	today := d(t, "2026-10-29") // Thursday
	from := today.AddDate(0, 0, -20)

	buckets := WeekBuckets(from, today, today, 1)
	// 2026-10-09 (Fri) to 2026-10-29 (Thu) spans four Monday-aligned weeks.
	if len(buckets) != 4 {
		t.Fatalf("buckets = %d, want 4", len(buckets))
	}

	// The oldest week starts before `from`, so it is partial.
	if !buckets[0].Partial {
		t.Error("the first partial week must be marked")
	}
	if buckets[2].Partial {
		t.Error("a complete past week must not be marked partial")
	}

	last := buckets[len(buckets)-1]
	if !last.Partial {
		t.Error("the current week must be marked partial")
	}
	// Monday to Thursday = 4 covered days out of 7.
	if last.DaysCovered != 4 || last.DaysTotal != 7 {
		t.Fatalf("current week covered %d/%d, want 4/7", last.DaysCovered, last.DaysTotal)
	}
}

func TestWeekBucketsRespectASundayWeekStart(t *testing.T) {
	today := d(t, "2026-10-29") // Thursday
	buckets := WeekBuckets(today.AddDate(0, 0, -6), today, today, 0)

	if len(buckets) == 0 {
		t.Fatal("no buckets")
	}
	// 2026-10-23 is a Friday, so the Sunday-aligned week starts on the 18th.
	if got := buckets[0].Start.Format(DateLayout); got != "2026-10-18" {
		t.Fatalf("first bucket starts %s, want Sunday 2026-10-18", got)
	}
	if buckets[0].Start.Weekday() != time.Sunday {
		t.Fatalf("%s is not a Sunday", buckets[0].Start)
	}
}

func TestMonthBucketsAreDenseAndMarkTheCurrentMonthPartial(t *testing.T) {
	today := d(t, "2026-10-29")
	buckets := MonthBuckets(d(t, "2026-08-15"), today, today)

	if len(buckets) != 3 {
		t.Fatalf("buckets = %d, want 3 (Aug, Sep, Oct)", len(buckets))
	}
	if got := buckets[1].Start.Format(DateLayout); got != "2026-09-01" {
		t.Fatalf("second bucket starts %s", got)
	}
	if got := buckets[1].End.Format(DateLayout); got != "2026-09-30" {
		t.Fatalf("September must end on the 30th, got %s", got)
	}
	if buckets[1].DaysTotal != 30 {
		t.Fatalf("September has %d days", buckets[1].DaysTotal)
	}
	if !buckets[2].Partial {
		t.Fatal("the current month must be partial")
	}
	if buckets[2].DaysCovered != 29 {
		t.Fatalf("October covered %d days, want 29", buckets[2].DaysCovered)
	}
}

func TestFebruaryCoverage(t *testing.T) {
	// 2028 is a leap year.
	buckets := MonthBuckets(d(t, "2028-02-01"), d(t, "2028-02-29"), d(t, "2028-02-29"))
	if len(buckets) != 1 || buckets[0].DaysTotal != 29 {
		t.Fatalf("leap February = %+v", buckets)
	}
}

// ---------------------------------------------------------------- aggregation

func TestSummarizeCombinesSourcesCorrectly(t *testing.T) {
	week := Bucket{
		Kind: KindWeek, Start: d(t, "2026-10-26"), End: d(t, "2026-11-01"),
		DaysTotal: 7, DaysCovered: 7,
	}

	in := Input{
		Activities: []ActivityRow{
			// Two runs: 10 km in 50 min at 150 bpm, and 5 km in 30 min at 120 bpm.
			{LocalDate: d(t, "2026-10-26"), TypeKey: "running", DistanceM: f(10000), DurationS: f(3000), ElevationM: f(100), AvgHR: f(150)},
			{LocalDate: d(t, "2026-10-28"), TypeKey: "trail_running", DistanceM: f(5000), DurationS: f(1800), ElevationM: f(250), AvgHR: f(120)},
			// A ride must not count toward running distance.
			{LocalDate: d(t, "2026-10-27"), TypeKey: "cycling", DistanceM: f(40000), DurationS: f(3600), AvgHR: f(130)},
			// Next week, outside the bucket.
			{LocalDate: d(t, "2026-11-02"), TypeKey: "running", DistanceM: f(9999), DurationS: f(999)},
		},
		Workouts: []WorkoutRow{
			{LocalDate: d(t, "2026-10-27"), VolumeKg: 1400, WorkingSets: 3},
			{LocalDate: d(t, "2026-10-29"), VolumeKg: 900, WorkingSets: 2},
		},
		Sleep: []SleepRow{
			{Date: d(t, "2026-10-26"), TotalS: i(25200)}, // 7h
			{Date: d(t, "2026-10-27"), TotalS: i(28800)}, // 8h
		},
		HRV: []HRVRow{
			{Date: d(t, "2026-10-26"), LastNightAvg: i(60)},
			{Date: d(t, "2026-10-27"), LastNightAvg: i(70)},
		},
		Weight: []WeightRow{
			{Date: d(t, "2026-10-26"), WeightKg: 80},
			{Date: d(t, "2026-10-28"), WeightKg: 79},
		},
	}

	p := summarize(in, week)

	if p.RunningSessions != 2 {
		t.Fatalf("running sessions = %d, want 2", p.RunningSessions)
	}
	approx(t, p.RunningDistanceM, 15000, "distance")
	approx(t, p.RunningDurationS, 4800, "duration")
	approx(t, p.RunningElevationM, 350, "elevation")

	// Pace = 4800 s / 15 km = 320 s/km.
	if p.RunningPaceSPerKm == nil {
		t.Fatal("pace is nil")
	}
	approx(t, *p.RunningPaceSPerKm, 320, "pace")

	// Duration-weighted HR = (150*3000 + 120*1800) / 4800 = 138.75.
	if p.RunningAvgHR == nil {
		t.Fatal("avg HR is nil")
	}
	approx(t, *p.RunningAvgHR, 138.75, "weighted HR")
	if p.RunningHRCoverage != 2 {
		t.Fatalf("HR coverage = %d, want 2", p.RunningHRCoverage)
	}

	approx(t, p.StrengthVolumeKg, 2300, "strength volume")
	if p.StrengthSets != 5 || p.StrengthSessions != 2 {
		t.Fatalf("sets/sessions = %d/%d", p.StrengthSets, p.StrengthSessions)
	}

	// 26, 27, 28, 29 October.
	if p.ActiveDays != 4 {
		t.Fatalf("active days = %d, want 4", p.ActiveDays)
	}

	if p.SleepHoursAvg == nil {
		t.Fatal("sleep is nil")
	}
	approx(t, *p.SleepHoursAvg, 7.5, "sleep hours")
	if p.SleepNights != 2 {
		t.Fatalf("sleep nights = %d", p.SleepNights)
	}

	if p.HRVAvg == nil || *p.HRVAvg != 65 {
		t.Fatalf("hrv = %v, want 65", p.HRVAvg)
	}

	if p.WeightKgAvg == nil {
		t.Fatal("weight is nil")
	}
	approx(t, *p.WeightKgAvg, 79.5, "weight")
	if p.WeightEntries != 2 {
		t.Fatalf("weight entries = %d", p.WeightEntries)
	}
}

func TestSummarizeReportsNilRatherThanZeroForMissingData(t *testing.T) {
	p := summarize(Input{}, Bucket{
		Kind: KindWeek, Start: d(t, "2026-10-26"), End: d(t, "2026-11-01"),
		DaysTotal: 7, DaysCovered: 7,
	})

	if p.SleepHoursAvg != nil || p.HRVAvg != nil || p.WeightKgAvg != nil || p.RunningAvgHR != nil || p.RunningPaceSPerKm != nil {
		t.Fatalf("absent metrics must be nil, got %+v", p)
	}
	if p.RunningDistanceM != 0 || p.StrengthVolumeKg != 0 || p.ActiveDays != 0 {
		t.Fatalf("counters must be zero: %+v", p)
	}
}

func TestSummarizeIgnoresUnmeasurableRows(t *testing.T) {
	week := Bucket{Kind: KindWeek, Start: d(t, "2026-10-26"), End: d(t, "2026-11-01"), DaysTotal: 7, DaysCovered: 7}

	p := summarize(Input{
		Sleep: []SleepRow{
			{Date: d(t, "2026-10-26")},                        // no measurement
			{Date: d(t, "2026-10-27"), TotalS: i(0)},          // measured zero
		},
		HRV: []HRVRow{{Date: d(t, "2026-10-26")}},
		Weight: []WeightRow{
			{Date: d(t, "2026-10-31"), WeightKg: 0}, // a zero weight is not a measurement
		},
	}, week)

	if p.SleepNights != 0 || p.SleepHoursAvg != nil {
		t.Fatalf("sleep should be unset, got %+v", p)
	}
	if p.HRVNights != 0 || p.HRVAvg != nil {
		t.Fatalf("hrv should be unset, got %+v", p)
	}
	// Weight entries are counted because the store never writes a zero weight;
	// the filter lives there. Here the row is counted as supplied.
	if p.WeightEntries != 1 {
		t.Fatalf("weight entries = %d", p.WeightEntries)
	}
}

func TestPartialWeekIsFlaggedButStillSumsWhatExists(t *testing.T) {
	today := d(t, "2026-10-29") // Thursday
	weeks := WeekBuckets(StartOfWeek(today, 1), today, today, 1)
	p := summarize(Input{
		Activities: []ActivityRow{
			{LocalDate: d(t, "2026-10-26"), TypeKey: "running", DistanceM: f(5000), DurationS: f(1500)},
			// A future date in the same week must still be counted if present.
			{LocalDate: d(t, "2026-10-31"), TypeKey: "running", DistanceM: f(1000), DurationS: f(300)},
		},
	}, weeks[0])

	if !p.Partial || p.DaysCovered != 4 {
		t.Fatalf("partial = %v, covered = %d", p.Partial, p.DaysCovered)
	}
	approx(t, p.RunningDistanceM, 6000, "distance on a partial week")
}

func TestBuildProducesADenseSeriesEndingToday(t *testing.T) {
	today := d(t, "2026-10-29")
	snapshot := Build(Input{}, Options{Timezone: "Asia/Jakarta", WeekStartsOn: 1, Today: today, Weeks: 4, Months: 2})

	if snapshot.Today != "2026-10-29" {
		t.Fatalf("today = %s", snapshot.Today)
	}
	if len(snapshot.Weeks) != 4 {
		t.Fatalf("weeks = %d, want 4", len(snapshot.Weeks))
	}
	if len(snapshot.Months) != 2 {
		t.Fatalf("months = %d, want 2", len(snapshot.Months))
	}
	if got := snapshot.Weeks[3].Start; got != "2026-10-26" {
		t.Fatalf("last week starts %s", got)
	}
	if snapshot.CurrentWeek.Start != snapshot.Weeks[3].Start {
		t.Fatal("current week must be the last element of the series")
	}
	if snapshot.CurrentMonth.Start != snapshot.Months[1].Start {
		t.Fatal("current month must be the last element of the series")
	}
	for _, w := range snapshot.Weeks[:3] {
		if w.Partial {
			t.Errorf("past week %s should be complete", w.Start)
		}
	}
}

func TestBuildLabelsEverySource(t *testing.T) {
	snapshot := Build(Input{}, Options{Today: d(t, "2026-10-29")})

	for _, key := range []string{"running_distance", "running_pace", "strength_volume", "sleep", "hrv", "weight"} {
		if snapshot.Sources[key] == "" {
			t.Errorf("source for %q is missing", key)
		}
	}
	if snapshot.Sources["running_distance"] != SourceGarmin {
		t.Error("running distance must be attributed to Garmin")
	}
	if snapshot.Sources["running_pace"] != SourceCalculated {
		t.Error("pace is calculated by FitOS, not provided by Garmin")
	}
}

// ---------------------------------------------------------------- formulas

func TestPaceThreshold(t *testing.T) {
	if _, ok := PaceSecondsPerKm(300, 120); ok {
		t.Fatal("a 300 m run must not yield a pace")
	}
	pace, ok := PaceSecondsPerKm(500, 150)
	if !ok {
		t.Fatal("a 500 m run must yield a pace")
	}
	approx(t, pace, 300, "pace")
	if _, ok := PaceSecondsPerKm(1000, 0); ok {
		t.Fatal("a zero duration must not yield a pace")
	}
	if _, ok := PaceSecondsPerKm(0, 100); ok {
		t.Fatal("zero distance must not yield a pace")
	}
}

func TestWeightedMean(t *testing.T) {
	mean, ok := WeightedMean([]float64{150, 120}, []float64{3000, 1800})
	if !ok {
		t.Fatal("expected a mean")
	}
	approx(t, mean, 138.75, "mean")

	if _, ok := WeightedMean([]float64{1, 2}, []float64{0, 0}); ok {
		t.Fatal("zero weight must not yield a mean")
	}
	if _, ok := WeightedMean([]float64{1}, []float64{1, 2}); ok {
		t.Fatal("mismatched lengths must not yield a mean")
	}
}

func TestPercentChange(t *testing.T) {
	if v, ok := PercentChange(100, 110); !ok || v != 10 {
		t.Fatalf("change = %v/%v", v, ok)
	}
	if v, ok := PercentChange(100, 90); !ok || v != -10 {
		t.Fatalf("change = %v/%v", v, ok)
	}
	if _, ok := PercentChange(0, 10); ok {
		t.Fatal("a change from zero has no percentage")
	}
}

func TestClassifyType(t *testing.T) {
	cases := map[string]string{
		"running":           "running",
		"trail_running":     "running",
		"treadmill_running": "running",
		"virtual_run":       "running",
		"road_biking":       "cycling",
		"cycling":           "cycling",
		"lap_swimming":      "swimming",
		"walking":           "walking",
		"hiking":            "walking",
		"strength_training": "strength",
		"":                  "other",
		"resort_skiing":     "other",
	}
	for key, want := range cases {
		if got := ClassifyType(key); got != want {
			t.Errorf("ClassifyType(%q) = %q, want %q", key, got, want)
		}
	}
}

func TestSeriesOmitsMissingPoints(t *testing.T) {
	periods := []Period{
		{Start: "2026-10-06", SleepHoursAvg: f(7)},
		{Start: "2026-10-13"}, // no measurement
		{Start: "2026-10-20", SleepHoursAvg: f(8)},
	}

	points := Series(periods, func(p Period) *float64 { return p.SleepHoursAvg })
	if len(points) != 2 {
		t.Fatalf("points = %d, want 2; missing weeks must be omitted, not zeroed", len(points))
	}
	if points[1].Date != "2026-10-20" {
		t.Fatalf("second point = %s", points[1].Date)
	}
}
