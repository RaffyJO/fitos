// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"
)

func itoa(v int64) string { return strconv.FormatInt(v, 10) }

// decodeActivity builds a wire value through the decoder, exactly as the client
// does — the point of these tests is the decoding, not the struct literal.
func decodeActivity(t *testing.T, body string) SummarizedActivity {
	t.Helper()
	var a SummarizedActivity
	if err := json.Unmarshal([]byte(body), &a); err != nil {
		t.Fatalf("decode activity: %v", err)
	}
	return a
}

func decodeSleep(t *testing.T, body string) SleepDay {
	t.Helper()
	var s SleepDay
	if err := json.Unmarshal([]byte(body), &s); err != nil {
		t.Fatalf("decode sleep: %v", err)
	}
	return s
}

// ---------------------------------------------------------------- activities

func TestNormalizeActivityUsesLocalStartTime(t *testing.T) {
	a := decodeActivity(t, `{
		"activityId": 42,
		"activityName": "Evening Ride",
		"startTimeGMT": "2026-10-01 18:30:00",
		"startTimeLocal": "2026-10-01 20:30:00",
		"distance": 42000.0,
		"averageHR": 140.0,
		"activityType": {"typeKey": "cycling"},
		"eventType": {"typeKey": "race"}
	}`)

	rec, skips := NormalizeActivity(a, time.UTC)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.LocalDateSource != "start_time_local" {
		t.Fatalf("source = %q", rec.LocalDateSource)
	}
	if got := rec.LocalDate.Format("2006-01-02"); got != "2026-10-01" {
		t.Fatalf("local date = %s", got)
	}
	if rec.StartGMT == nil || rec.StartGMT.Hour() != 18 {
		t.Fatalf("GMT start = %v", rec.StartGMT)
	}
	if rec.StartLocal == nil || rec.StartLocal.Hour() != 20 {
		t.Fatalf("local start = %v", rec.StartLocal)
	}
	if rec.TypeKey != "cycling" || rec.EventTypeKey != "race" {
		t.Fatalf("type/event = %q/%q", rec.TypeKey, rec.EventTypeKey)
	}
	if rec.DistanceM == nil || *rec.DistanceM != 42000 {
		t.Fatalf("distance = %v", rec.DistanceM)
	}
}

func TestNormalizeActivityFallsBackToGMTInUserZone(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Skip("zone data unavailable")
	}

	// 22:30 UTC on the 1st is 05:30 on the 2nd in Jakarta.
	rec, skips := NormalizeActivity(decodeActivity(t, `{"activityId":43,"startTimeGMT":"2026-10-01 22:30:00"}`), jakarta)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.LocalDateSource != "start_time_gmt" {
		t.Fatalf("source = %q", rec.LocalDateSource)
	}
	if got := rec.LocalDate.Format("2006-01-02"); got != "2026-10-02" {
		t.Fatalf("local date = %s, want the Jakarta calendar day", got)
	}
}

func TestNormalizeActivityFallsBackToBeginTimestamp(t *testing.T) {
	instant := time.Date(2026, 10, 3, 23, 0, 0, 0, time.UTC)
	body := `{"activityId":44,"beginTimestamp":` + itoa(instant.UnixMilli()) + `}`

	rec, skips := NormalizeActivity(decodeActivity(t, body), time.UTC)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.LocalDateSource != "begin_timestamp" {
		t.Fatalf("source = %q", rec.LocalDateSource)
	}
	if got := rec.LocalDate.Format("2006-01-02"); got != "2026-10-03" {
		t.Fatalf("local date = %s", got)
	}
}

func TestNormalizeActivityWithoutIdentityOrTimeIsSkipped(t *testing.T) {
	_, skips := NormalizeActivity(decodeActivity(t, `{}`), time.UTC)
	if len(skips) != 1 || skips[0].Reason != SkipNoID {
		t.Fatalf("skips = %+v, want a single SkipNoID", skips)
	}

	_, skips = NormalizeActivity(decodeActivity(t, `{"activityId":7}`), time.UTC)
	if len(skips) != 1 || skips[0].Reason != SkipNoDate {
		t.Fatalf("skips = %+v, want a single SkipNoDate", skips)
	}
}

func TestNormalizeActivityKeepsMissingMetricsNil(t *testing.T) {
	rec, _ := NormalizeActivity(decodeActivity(t, `{"activityId":45,"startTimeGMT":"2026-10-01 06:00:00"}`), time.UTC)

	if rec.AvgHR != nil || rec.DistanceM != nil || rec.TSS != nil || rec.Steps != nil {
		t.Fatalf("absent metrics must stay nil: %+v", rec)
	}
}

func TestNormalizeActivityAcceptsRFC3339(t *testing.T) {
	rec, skips := NormalizeActivity(decodeActivity(t, `{"activityId":46,"startTimeGMT":"2026-10-01T06:00:00Z"}`), time.UTC)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.StartGMT == nil || !rec.StartGMT.Equal(time.Date(2026, 10, 1, 6, 0, 0, 0, time.UTC)) {
		t.Fatalf("start = %v", rec.StartGMT)
	}
}

// A numeric startTimeLocal is an instant, so its calendar day must be resolved
// in the athlete's zone rather than read as a wall clock.
func TestNormalizeActivityWithNumericLocalStartUsesUserZone(t *testing.T) {
	jakarta, err := time.LoadLocation("Asia/Jakarta")
	if err != nil {
		t.Skip("zone data unavailable")
	}

	instant := time.Date(2026, 10, 1, 20, 0, 0, 0, time.UTC) // 03:00 on the 2nd in Jakarta
	body := `{"activityId":47,"startTimeLocal":` + itoa(instant.UnixMilli()) + `}`

	rec, skips := NormalizeActivity(decodeActivity(t, body), jakarta)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.LocalDateSource != "start_time_local" {
		t.Fatalf("source = %q", rec.LocalDateSource)
	}
	if got := rec.LocalDate.Format("2006-01-02"); got != "2026-10-02" {
		t.Fatalf("local date = %s, want 2026-10-02", got)
	}
}

// ---------------------------------------------------------------- sleep

// The regression this guards: on 2026-10-29 the live API returned
// `sleepStartTimestampGMT` as a number where the specification declares a
// string, and the whole sleep resource was discarded.
func TestSleepWithNumericTimestampsIsReadable(t *testing.T) {
	start := time.Date(2026, 10, 28, 22, 15, 0, 0, time.UTC)
	end := time.Date(2026, 10, 29, 6, 15, 0, 0, time.UTC)

	body := `{
		"calendarDate": "2026-10-29",
		"sleepTimeSeconds": 25200,
		"deepSleepSeconds": 5400,
		"lightSleepSeconds": 12000,
		"remSleepSeconds": 6300,
		"awakeSleepSeconds": 1500,
		"sleepStartTimestampGMT": ` + itoa(start.UnixMilli()) + `,
		"sleepEndTimestampGMT": ` + itoa(end.UnixMilli()) + `,
		"averageSpO2Value": 96.1,
		"avgSleepStress": 18.0
	}`

	rec, skips := NormalizeSleep(decodeSleep(t, body))
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.StartGMT == nil || !rec.StartGMT.Equal(start) {
		t.Fatalf("start = %v, want %v", rec.StartGMT, start)
	}
	if rec.EndGMT == nil || !rec.EndGMT.Equal(end) {
		t.Fatalf("end = %v, want %v", rec.EndGMT, end)
	}
	if rec.TotalS == nil || *rec.TotalS != 25200 {
		t.Fatalf("total = %v", rec.TotalS)
	}
	if rec.DeepS == nil || *rec.DeepS != 5400 {
		t.Fatalf("deep = %v", rec.DeepS)
	}
	if got := rec.Date.Format("2006-01-02"); got != "2026-10-29" {
		t.Fatalf("date = %s", got)
	}
}

// Epoch seconds are accepted too, so a unit change upstream still lands.
func TestSleepWithEpochSecondTimestamps(t *testing.T) {
	start := time.Date(2026, 10, 28, 22, 15, 0, 0, time.UTC)
	body := `{"calendarDate":"2026-10-29","sleepStartTimestampGMT":` + itoa(start.Unix()) + `}`

	rec, _ := NormalizeSleep(decodeSleep(t, body))
	if rec.StartGMT == nil || !rec.StartGMT.Equal(start) {
		t.Fatalf("start = %v, want %v", rec.StartGMT, start)
	}
}

func TestSleepWithStringTimestampsStillWorks(t *testing.T) {
	rec, skips := NormalizeSleep(decodeSleep(t, `{
		"calendarDate":"2026-10-02",
		"sleepTimeSeconds":25200,
		"sleepStartTimestampGMT":"2026-10-01 22:15:00",
		"sleepEndTimestampGMT":"2026-10-02 06:15:00"
	}`))
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.StartGMT == nil || rec.EndGMT == nil {
		t.Fatalf("start/end = %v/%v", rec.StartGMT, rec.EndGMT)
	}
}

// ---------------------------------------------------------------- scalars

func TestNumberToleratesEveryShapeGarminSends(t *testing.T) {
	cases := []struct {
		raw   string
		want  float64
		isSet bool
	}{
		{`42`, 42, true},
		{`42.5`, 42.5, true},
		{`"42.5"`, 42.5, true},
		{`" 42 "`, 42, true},
		{`null`, 0, false},
		{`""`, 0, false},
		{`"n/a"`, 0, false},
		{`true`, 0, false},
		{`{"nested":1}`, 0, false},
	}

	for _, tc := range cases {
		var n Number
		if err := json.Unmarshal([]byte(tc.raw), &n); err != nil {
			t.Fatalf("%s: unmarshal returned an error: %v", tc.raw, err)
		}
		if n.Set != tc.isSet {
			t.Errorf("%s: Set = %v, want %v", tc.raw, n.Set, tc.isSet)
		}
		if tc.isSet && n.V != tc.want {
			t.Errorf("%s: V = %v, want %v", tc.raw, n.V, tc.want)
		}
	}
}

func TestNumberRoundsToIntegers(t *testing.T) {
	if got := Num(11842.4).Int64(); got == nil || *got != 11842 {
		t.Fatalf("Int64 = %v", got)
	}
	if got := Num(11842.6).Int64(); got == nil || *got != 11843 {
		t.Fatalf("Int64 must round, got %v", got)
	}
	if got := (Number{}).Int64(); got != nil {
		t.Fatalf("unset must be nil, got %v", *got)
	}
}

func TestTextAcceptsStringsAndNumbers(t *testing.T) {
	cases := []struct {
		raw   string
		want  string
		isSet bool
	}{
		{`"cycling"`, "cycling", true},
		{`"  padded  "`, "padded", true},
		{`20261029`, "20261029", true},
		{`null`, "", false},
		{`""`, "", false},
	}

	for _, tc := range cases {
		var text Text
		if err := json.Unmarshal([]byte(tc.raw), &text); err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		if text.Set != tc.isSet || text.String() != tc.want {
			t.Errorf("%s: got (%q, %v), want (%q, %v)", tc.raw, text.String(), text.Set, tc.want, tc.isSet)
		}
	}
}

func TestTimestampRejectsImplausibleEpochValues(t *testing.T) {
	// A value that would land outside 2000–2100 is not a timestamp FitOS should
	// store, so it becomes "not measured" rather than nonsense.
	for _, raw := range []string{`1`, `99999`, `-5`} {
		var ts Timestamp
		if err := json.Unmarshal([]byte(raw), &ts); err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if ts.Set {
			t.Errorf("%s: Set = true, want false", raw)
		}
	}
}

// ---------------------------------------------------------------- health

// The other regression: a field declared `integer` arriving as a decimal used to
// discard the whole day.
func TestDailySummaryDecodesWhenIntegersArriveAsDecimals(t *testing.T) {
	var summary DailySummary
	if err := json.Unmarshal([]byte(`{
		"calendarDate": "2026-10-26",
		"totalSteps": 11842.0,
		"totalDistanceMeters": 9243.7,
		"restingHeartRate": 51.0,
		"bodyBatteryHighestValue": 88,
		"averageSpo2": "96.4",
		"floorsAscended": null,
		"hydrationValueInML": 1900.5
	}`), &summary); err != nil {
		t.Fatalf("a decimal where the spec says integer must not fail: %v", err)
	}

	rec, skips := NormalizeDaily(summary)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.Steps == nil || *rec.Steps != 11842 {
		t.Fatalf("steps = %v", rec.Steps)
	}
	if rec.DistanceM == nil || *rec.DistanceM != 9243.7 {
		t.Fatalf("distance = %v", rec.DistanceM)
	}
	if rec.RestingHR == nil || *rec.RestingHR != 51 {
		t.Fatalf("resting hr = %v", rec.RestingHR)
	}
	if rec.SpO2Avg == nil || *rec.SpO2Avg != 96.4 {
		t.Fatalf("spo2 = %v", rec.SpO2Avg)
	}
	if rec.FloorsAscended != nil {
		t.Fatalf("null must stay nil, got %v", *rec.FloorsAscended)
	}
}

func TestNormalizeDailyKeepsNulls(t *testing.T) {
	rec, skips := NormalizeDaily(DailySummary{CalendarDate: Txt("2026-10-01")})
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.Steps != nil || rec.RestingHR != nil || rec.SpO2Avg != nil {
		t.Fatalf("unmeasured fields must be nil: %+v", rec)
	}
	if rec.Date.Format("2006-01-02") != "2026-10-01" {
		t.Fatalf("date = %v", rec.Date)
	}
}

func TestNormalizeDailyMapsDocumentedFields(t *testing.T) {
	var summary DailySummary
	if err := json.Unmarshal([]byte(`{
		"calendarDate":"2026-10-02",
		"totalSteps":12450,
		"restingHeartRate":52,
		"averageStressLevel":31,
		"bodyBatteryHighestValue":88,
		"bodyBatteryLowestValue":21,
		"averageSpo2":96.4,
		"avgWakingRespirationValue":14.2,
		"stressQualifier":"BALANCED"
	}`), &summary); err != nil {
		t.Fatalf("decode: %v", err)
	}

	rec, _ := NormalizeDaily(summary)
	if rec.Steps == nil || *rec.Steps != 12450 {
		t.Fatalf("steps = %v", rec.Steps)
	}
	if rec.RestingHR == nil || *rec.RestingHR != 52 {
		t.Fatalf("resting hr = %v", rec.RestingHR)
	}
	if rec.BodyBatteryHighest == nil || *rec.BodyBatteryHighest != 88 {
		t.Fatalf("body battery = %v", rec.BodyBatteryHighest)
	}
	if rec.StressQualifier == nil || *rec.StressQualifier != "BALANCED" {
		t.Fatalf("qualifier = %v", rec.StressQualifier)
	}
}

func TestNormalizeDailyWithoutDateIsSkipped(t *testing.T) {
	_, skips := NormalizeDaily(DailySummary{})
	if len(skips) != 1 || skips[0].Reason != SkipNoDate {
		t.Fatalf("skips = %+v", skips)
	}
}

// A date delivered as a bare number has exactly one reading.
func TestCalendarDateAsBareNumber(t *testing.T) {
	var summary DailySummary
	if err := json.Unmarshal([]byte(`{"calendarDate":20261029,"totalSteps":1000}`), &summary); err != nil {
		t.Fatalf("decode: %v", err)
	}
	rec, skips := NormalizeDaily(summary)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if got := rec.Date.Format("2006-01-02"); got != "2026-10-29" {
		t.Fatalf("date = %s", got)
	}
}

func TestNormalizeHRV(t *testing.T) {
	var day HRVDay
	if err := json.Unmarshal([]byte(`{
		"calendarDate":"2026-10-02",
		"lastNightAvg":64,
		"weeklyAvg":61,
		"status":"BALANCED",
		"feedbackPhrase":"within range",
		"baseline":{"lowUpper":45,"balancedLow":50,"balancedUpper":70}
	}`), &day); err != nil {
		t.Fatalf("decode: %v", err)
	}

	rec, skips := NormalizeHRV(day)
	if len(skips) != 0 {
		t.Fatalf("skips = %+v", skips)
	}
	if rec.LastNightAvg == nil || *rec.LastNightAvg != 64 {
		t.Fatalf("last night = %v", rec.LastNightAvg)
	}
	if rec.BaselineBalancedLow == nil || *rec.BaselineBalancedLow != 50 {
		t.Fatalf("baseline = %v", rec.BaselineBalancedLow)
	}
	if rec.Status == nil || *rec.Status != "BALANCED" {
		t.Fatalf("status = %v", rec.Status)
	}
}

// ---------------------------------------------------------------- weight

func decodeWeight(t *testing.T, body string) WeightResponse {
	t.Helper()
	var payload WeightResponse
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode weight: %v", err)
	}
	return payload
}

func TestNormalizeWeightConvertsGramsAndRejectsImplausibleValues(t *testing.T) {
	payload := decodeWeight(t, `{
		"dailyWeightSummaries": [
			{"summaryDate":"2026-10-01","numOfWeightEntries":1,"minWeight":82400,"maxWeight":82400,
			 "allWeightMetrics":[{"weight":82400,"calendarDate":"2026-10-01"}]},
			{"summaryDate":"2026-10-02","minWeight":0.5,"maxWeight":0.5,
			 "allWeightMetrics":[{"weight":0.5}]}
		]}`)

	records, skips := NormalizeWeight(payload)

	if len(records) != 1 {
		t.Fatalf("records = %+v", records)
	}
	if records[0].WeightKg != 82.4 {
		t.Fatalf("weight = %v, want 82.4 kg", records[0].WeightKg)
	}
	if records[0].SourceKey != "garmin:2026-10-01" {
		t.Fatalf("source key = %q", records[0].SourceKey)
	}
	if len(skips) != 1 || skips[0].Reason != SkipBadValue {
		t.Fatalf("skips = %+v, want one out-of-range skip", skips)
	}
}

func TestNormalizeWeightFallsBackToAnUnambiguousMinMax(t *testing.T) {
	payload := decodeWeight(t, `{
		"dailyWeightSummaries":[
			{"summaryDate":"2026-10-03","minWeight":80500,"maxWeight":80500}
		]}`)

	records, skips := NormalizeWeight(payload)
	if len(skips) != 0 || len(records) != 1 {
		t.Fatalf("records=%+v skips=%+v", records, skips)
	}
	if records[0].WeightKg != 80.5 {
		t.Fatalf("weight = %v", records[0].WeightKg)
	}
}

func TestNormalizeWeightSkipsADayWithNoValue(t *testing.T) {
	payload := decodeWeight(t, `{
		"dailyWeightSummaries":[
			{"summaryDate":"2026-10-04","minWeight":80000,"maxWeight":81000}
		]}`)

	records, skips := NormalizeWeight(payload)
	if len(records) != 0 {
		t.Fatalf("records = %+v", records)
	}
	if len(skips) != 1 || skips[0].Reason != SkipNoWeight {
		t.Fatalf("skips = %+v", skips)
	}
}

func TestNormalizeLaps(t *testing.T) {
	var detail ActivityDetail
	if err := json.Unmarshal([]byte(`{
		"activityId": 1,
		"metadataDTO": {"manufacturer":"GARMIN","lapCount":1},
		"splitSummaries":[
			{"startTimeGMT":"2026-10-01 06:05:00","distance":1000.0,"duration":240.0,"averageHR":155.0}
		]}`), &detail); err != nil {
		t.Fatalf("decode: %v", err)
	}

	laps := NormalizeLaps(detail)
	if len(laps) != 1 {
		t.Fatalf("laps = %+v", laps)
	}
	if laps[0].Index != 0 || laps[0].DistanceM == nil || *laps[0].DistanceM != 1000 {
		t.Fatalf("lap = %+v", laps[0])
	}
	if laps[0].StartGMT == nil {
		t.Fatal("lap start time was not read")
	}
	if got := detail.MetadataDTO.Manufacturer.String(); got != "GARMIN" {
		t.Fatalf("manufacturer = %q", got)
	}
	if got := detail.MetadataDTO.LapCount.Int32(); got == nil || *got != 1 {
		t.Fatalf("lapCount = %v", got)
	}
}
