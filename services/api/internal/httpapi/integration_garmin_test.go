// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/config"
)

// testEncryptionKey is base64 of 32 bytes (0x0b repeated), used only in tests.
const testEncryptionKey = "CwsLCwsLCwsLCwsLCwsLCwsLCwsLCwsLCwsLCwsLCws="

// fakeGarminAPI serves the documented endpoints in-process. Nothing here is
// real Garmin data: the payloads are written to match the schemas recorded in
// docs/garmin-integration.md §4.
type fakeGarminAPI struct {
	server *httptest.Server

	mu           sync.Mutex
	tokenStatus  int
	activityName string
	activityType string
	dataFail     map[string]int // path prefix -> forced status
	revoked      bool
	dataHits     int
}

func newFakeGarminAPI(t *testing.T) *fakeGarminAPI {
	t.Helper()
	f := &fakeGarminAPI{
		activityName: "Morning Ride",
		activityType: "cycling",
		dataFail:     map[string]int{},
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/personalapitoken-service/personal-api/personal-api-key/token", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		status := f.tokenStatus
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"message":"unauthorized"}`))
			return
		}
		if !strings.HasPrefix(r.Header.Get("Authorization"), "ApiKey ") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		writeJSON(w, 200, map[string]any{"access_token": "access-token-1", "expires_in": 86400, "token_type": "Bearer"})
	})

	mux.HandleFunc("/activitylist-service/activities/search/activities", func(w http.ResponseWriter, r *http.Request) {
		if f.rejectIfRevoked(w) {
			return
		}
		f.mu.Lock()
		defer f.mu.Unlock()
		f.dataHits++
		if status := f.forcedStatus(r.URL.Path); status != 0 {
			w.WriteHeader(status)
			return
		}
		writeJSON(w, 200, []any{map[string]any{
			"activityId":      555,
			"activityName":    f.activityName,
			"startTimeGMT":    "2026-10-01 05:30:00",
			"startTimeLocal":  "2026-10-01 07:30:00",
			"beginTimestamp":  time.Date(2026, 10, 1, 5, 30, 0, 0, time.UTC).UnixMilli(),
			"distance":        42195.0,
			"duration":        7200.0,
			"elapsedDuration": 7500.0,
			"averageHR":       152.0,
			"maxHR":           171.0,
			"calories":        1800.0,
			"avgPower":        210.0,
			"normPower":       225.0,
			"trainingStressScore": 148.5,
			"aerobicTrainingEffect": 4.1,
			"activityType":    map[string]any{"typeKey": f.activityType},
			"eventType":       map[string]any{"typeKey": "race"},
		}})
	})

	mux.HandleFunc("/activity-service/activity/555", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"activityId":   555,
			"activityName": "Morning Ride",
			"metadataDTO":  map[string]any{"manufacturer": "GARMIN", "lapCount": 1},
			"splitSummaries": []any{map[string]any{
				"startTimeGMT": "2026-10-01 05:30:00",
				"distance":     42195.0,
				"duration":     7200.0,
				"averageHR":    152.0,
				"normalizedPower": 225.0,
			}},
		})
	})

	mux.HandleFunc("/usersummary-service/usersummary/daily", func(w http.ResponseWriter, r *http.Request) {
		if f.rejectIfRevoked(w) {
			return
		}
		f.mu.Lock()
		f.dataHits++
		status := f.forcedStatus(r.URL.Path)
		f.mu.Unlock()
		if status != 0 {
			w.WriteHeader(status)
			return
		}
		date := r.URL.Query().Get("calendarDate")
		writeJSON(w, 200, map[string]any{
			"calendarDate":             date,
			"totalSteps":               12450,
			"totalDistanceMeters":      9800,
			"restingHeartRate":         52,
			"averageStressLevel":       31,
			"bodyBatteryHighestValue":  88,
			"bodyBatteryLowestValue":   21,
			"averageSpo2":              96.4,
			"avgWakingRespirationValue": 14.2,
			"stressQualifier":          "BALANCED",
		})
	})

	mux.HandleFunc("/sleep-service/sleep/dailySleepSummariesByDate", func(w http.ResponseWriter, r *http.Request) {
		if f.rejectIfRevoked(w) {
			return
		}
		writeJSON(w, 200, []any{map[string]any{
			"calendarDate":      "2026-10-01",
			"sleepTimeSeconds":  25200,
			"deepSleepSeconds":  5400,
			"lightSleepSeconds": 12000,
			"remSleepSeconds":   6300,
			"awakeSleepSeconds": 1500,
			"averageSpO2Value":  96.1,
			"avgSleepStress":    18.0,
			// Epoch millis: the shape the live API actually returns, where the
			// specification declares a string.
			"sleepStartTimestampGMT": time.Date(2026, 9, 30, 22, 15, 0, 0, time.UTC).UnixMilli(),
			"sleepEndTimestampGMT":   time.Date(2026, 10, 1, 6, 15, 0, 0, time.UTC).UnixMilli(),
		}})
	})

	mux.HandleFunc("/hrv-service/hrv/daily/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"userProfilePk": 1,
			"hrvSummaries": []any{map[string]any{
				"calendarDate":     "2026-10-01",
				"lastNightAvg":     64,
				"weeklyAvg":        61,
				"lastNight5MinHigh": 78,
				"status":           "BALANCED",
				"feedbackPhrase":   "within your baseline",
				"baseline":         map[string]any{"lowUpper": 45, "balancedLow": 50, "balancedUpper": 70},
			}},
		})
	})

	mux.HandleFunc("/weight-service/weight/range/", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{
			"dailyWeightSummaries": []any{map[string]any{
				"summaryDate":       "2026-10-01",
				"numOfWeightEntries": 1,
				"minWeight":         82400.0,
				"maxWeight":         82400.0,
				"allWeightMetrics":  []any{map[string]any{"weight": 82400.0, "calendarDate": "2026-10-01"}},
			}},
		})
	})

	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		t.Logf("fake garmin: unexpected path %s", r.URL.Path)
		w.WriteHeader(http.StatusNotFound)
	})

	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

// rejectIfRevoked simulates a key being deleted in Garmin Connect: every data
// call answers 401 while the token endpoint keeps failing too.
func (f *fakeGarminAPI) rejectIfRevoked(w http.ResponseWriter) bool {
	f.mu.Lock()
	revoked := f.revoked
	f.mu.Unlock()
	if revoked {
		w.WriteHeader(http.StatusUnauthorized)
		return true
	}
	return false
}

func (f *fakeGarminAPI) forcedStatus(path string) int {
	for prefix, status := range f.dataFail {
		if strings.HasPrefix(path, prefix) {
			return status
		}
	}
	return 0
}

func (f *fakeGarminAPI) failOn(prefix string, status int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.dataFail[prefix] = status
}

func (f *fakeGarminAPI) rename(name string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activityName = name
}

// setTypeKey changes the imported activity's type, so a test can decide whether
// the fake represents a run or a ride.
func (f *fakeGarminAPI) setTypeKey(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.activityType = key
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

// garminHarness builds a harness with Garmin pointing at the fake.
func garminHarness(t *testing.T, fake *fakeGarminAPI) *harness {
	t.Helper()
	return newHarnessWith(t, config.RegistrationOpen, func(c *config.Config) {
		c.GarminEnabled = true
		c.GarminBaseURL = fake.server.URL
		c.GarminTokenURL = fake.server.URL + "/personalapitoken-service/personal-api/personal-api-key/token"
		c.GarminMinInterval = 0
		c.EncryptionKey = testEncryptionKey
		c.EncryptionKeyID = "test"
	})
}

func connectGarmin(t *testing.T, c *client) {
	t.Helper()
	rec := c.do(http.MethodPut, "/api/v1/garmin/key", map[string]string{"api_key": "personal-key-abcdef-123"})
	wantStatus(t, rec, http.StatusCreated)
}

func runSync(t *testing.T, h *harness, c *client) {
	t.Helper()
	conn, err := h.store.GetConnection(context.Background(), mustUserID(t, c))
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if err := h.garmin.Sync(context.Background(), conn.ID, "incremental", 0); err != nil {
		t.Fatalf("sync: %v", err)
	}
}

// ---------------------------------------------------------------- tests

func TestGarminConnectAndSyncMapsDocumentedFields(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)
	c := registerOwner(t, h)

	connectGarmin(t, c)
	runSync(t, h, c)

	ctx := context.Background()
	userID := mustUserID(t, c)

	var (
		name, typeKey, eventType string
		distance, avgHR, tss     float64
		localDate                time.Time
		localSource              string
	)
	err := h.store.Pool().QueryRow(ctx, `
		select name, type_key, event_type_key, distance_m, avg_hr, tss, local_date, local_date_source
		from garmin_activities where user_id = $1 and activity_id = 555`, userID,
	).Scan(&name, &typeKey, &eventType, &distance, &avgHR, &tss, &localDate, &localSource)
	if err != nil {
		t.Fatalf("activity row: %v", err)
	}
	if name != "Morning Ride" || typeKey != "cycling" || eventType != "race" {
		t.Fatalf("identity mapped wrong: %q %q %q", name, typeKey, eventType)
	}
	if distance != 42195 || avgHR != 152 || tss != 148.5 {
		t.Fatalf("metrics mapped wrong: %v %v %v", distance, avgHR, tss)
	}
	if got := localDate.Format("2006-01-02"); got != "2026-10-01" {
		t.Fatalf("local date = %s", got)
	}
	if localSource != "start_time_local" {
		t.Fatalf("local date source = %q", localSource)
	}

	var laps int
	if err := h.store.Pool().QueryRow(ctx, `
		select count(*) from garmin_activity_laps l
		join garmin_activities a on a.id = l.activity_row_id
		where a.user_id = $1 and a.activity_id = 555`, userID).Scan(&laps); err != nil {
		t.Fatalf("lap count: %v", err)
	}
	if laps != 1 {
		t.Fatalf("laps = %d, want 1", laps)
	}

	var steps, restingHR, bodyBattery int
	if err := h.store.Pool().QueryRow(ctx, `
		select steps, resting_hr, body_battery_highest from daily_metrics
		where user_id = $1 and metric_date = current_date`, userID).Scan(&steps, &restingHR, &bodyBattery); err != nil {
		t.Fatalf("daily row: %v", err)
	}
	if steps != 12450 || restingHR != 52 || bodyBattery != 88 {
		t.Fatalf("daily mapped wrong: %d %d %d", steps, restingHR, bodyBattery)
	}

	var deep, rem int
	var sleepStart *time.Time
	if err := h.store.Pool().QueryRow(ctx, `
		select deep_s, rem_s, start_gmt from sleep_sessions
		where user_id = $1 and sleep_date = '2026-10-01'`, userID).Scan(&deep, &rem, &sleepStart); err != nil {
		t.Fatalf("sleep row: %v", err)
	}
	if deep != 5400 || rem != 6300 {
		t.Fatalf("sleep mapped wrong: %d %d", deep, rem)
	}
	// The start time arrived as epoch millis; it must be stored as the instant,
	// not discarded because the specification called it a string.
	wantStart := time.Date(2026, 9, 30, 22, 15, 0, 0, time.UTC)
	if sleepStart == nil || !sleepStart.Equal(wantStart) {
		t.Fatalf("sleep start = %v, want %v", sleepStart, wantStart)
	}

	var lastNight int
	if err := h.store.Pool().QueryRow(ctx, `
		select last_night_avg from hrv_readings where user_id = $1 and hrv_date = '2026-10-01'`, userID).Scan(&lastNight); err != nil {
		t.Fatalf("hrv row: %v", err)
	}
	if lastNight != 64 {
		t.Fatalf("hrv = %d", lastNight)
	}

	var weight float64
	var source string
	if err := h.store.Pool().QueryRow(ctx, `
		select weight_kg, source from body_weight_entries
		where user_id = $1 and source = 'garmin'`, userID).Scan(&weight, &source); err != nil {
		t.Fatalf("weight row: %v", err)
	}
	if weight != 82.4 {
		t.Fatalf("weight = %v, want 82.4 kg converted from grams", weight)
	}

	// The run is audited and the connection carries a checkpoint.
	var runStatus string
	var stats map[string]any
	if err := h.store.Pool().QueryRow(ctx, `
		select status, stats from garmin_sync_runs where user_id = $1 order by started_at desc limit 1`,
		userID).Scan(&runStatus, &stats); err != nil {
		t.Fatalf("run row: %v", err)
	}
	if runStatus != "succeeded" {
		t.Fatalf("run status = %q, stats = %v", runStatus, stats)
	}

	var lastSynced *time.Time
	if err := h.store.Pool().QueryRow(ctx,
		`select last_synced_at from garmin_connections where user_id = $1`, userID).Scan(&lastSynced); err != nil {
		t.Fatalf("connection row: %v", err)
	}
	if lastSynced == nil {
		t.Fatal("last_synced_at was not advanced")
	}
}

func TestGarminSyncIsIdempotentAndUpdatesInPlace(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)
	c := registerOwner(t, h)
	connectGarmin(t, c)

	runSync(t, h, c)
	runSync(t, h, c)

	ctx := context.Background()
	userID := mustUserID(t, c)

	countActivities := func() int {
		var n int
		if err := h.store.Pool().QueryRow(ctx,
			`select count(*) from garmin_activities where user_id = $1`, userID).Scan(&n); err != nil {
			t.Fatalf("count: %v", err)
		}
		return n
	}
	if got := countActivities(); got != 1 {
		t.Fatalf("activities = %d after two syncs, want 1", got)
	}

	// Upstream changes the name; the next sync updates the row rather than adding one.
	fake.rename("Renamed Ride")
	runSync(t, h, c)

	if got := countActivities(); got != 1 {
		t.Fatalf("activities = %d after a rename, want 1", got)
	}
	var name string
	if err := h.store.Pool().QueryRow(ctx,
		`select name from garmin_activities where user_id = $1 and activity_id = 555`, userID).Scan(&name); err != nil {
		t.Fatalf("name: %v", err)
	}
	if name != "Renamed Ride" {
		t.Fatalf("name = %q, want the updated value", name)
	}
}

func TestGarminPartialFailureKeepsSuccessfulData(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)
	c := registerOwner(t, h)
	connectGarmin(t, c)

	// Daily summaries fail; activities and the other resources still succeed.
	fake.failOn("/usersummary-service", http.StatusTooManyRequests)

	// A rate limit is transient: the run finishes as partial *and* tells the
	// worker to retry, rather than waiting for the next scheduled sync.
	conn, err := h.store.GetConnection(context.Background(), mustUserID(t, c))
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if err := h.garmin.Sync(context.Background(), conn.ID, "incremental", 0); err == nil {
		t.Fatal("a transient failure must ask the worker to retry")
	}

	ctx := context.Background()
	userID := mustUserID(t, c)

	var activities int
	if err := h.store.Pool().QueryRow(ctx,
		`select count(*) from garmin_activities where user_id = $1`, userID).Scan(&activities); err != nil {
		t.Fatalf("count: %v", err)
	}
	if activities != 1 {
		t.Fatal("a failing health resource must not remove successful activities")
	}

	var runStatus string
	var stats map[string]any
	if err := h.store.Pool().QueryRow(ctx, `
		select status, stats from garmin_sync_runs order by started_at desc limit 1`,
	).Scan(&runStatus, &stats); err != nil {
		t.Fatalf("run: %v", err)
	}
	if runStatus != "partial" {
		t.Fatalf("run status = %q, want partial", runStatus)
	}
	failed, _ := stats["failed_resources"].([]any)
	if len(failed) == 0 {
		t.Fatalf("failed_resources was not recorded: %v", stats)
	}

	// The health checkpoint must not advance past the failure.
	var through *time.Time
	if err := h.store.Pool().QueryRow(ctx,
		`select health_synced_through from garmin_connections where user_id = $1`, userID).Scan(&through); err != nil {
		t.Fatalf("checkpoint: %v", err)
	}
	if through != nil {
		t.Fatalf("health checkpoint advanced to %v despite the failure", through)
	}
}

func TestGarminAuthenticationFailureParksTheConnection(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)
	c := registerOwner(t, h)
	connectGarmin(t, c)

	// Both the data call and the re-authentication now fail.
	fake.mu.Lock()
	fake.tokenStatus = http.StatusUnauthorized
	fake.revoked = true
	fake.mu.Unlock()

	// The run is expected to fail; the error is what the worker would record.
	conn, err := h.store.GetConnection(context.Background(), mustUserID(t, c))
	if err != nil {
		t.Fatalf("connection: %v", err)
	}
	if err := h.garmin.Sync(context.Background(), conn.ID, "incremental", 0); err == nil {
		t.Fatal("expected the sync to report the authentication failure")
	}

	ctx := context.Background()
	userID := mustUserID(t, c)

	var status string
	var lastError *string
	if err := h.store.Pool().QueryRow(ctx,
		`select status, last_error from garmin_connections where user_id = $1`, userID).Scan(&status, &lastError); err != nil {
		t.Fatalf("connection: %v", err)
	}
	if status != "needs_rekey" {
		t.Fatalf("status = %q, want needs_rekey", status)
	}
	if lastError == nil || !strings.Contains(*lastError, "key") {
		t.Fatalf("last_error = %v", lastError)
	}

	var runStatus, errorCode string
	if err := h.store.Pool().QueryRow(ctx, `
		select status, coalesce(error_code, '') from garmin_sync_runs order by started_at desc limit 1`,
	).Scan(&runStatus, &errorCode); err != nil {
		t.Fatalf("run: %v", err)
	}
	if runStatus != "failed" || errorCode != "authentication_failed" {
		t.Fatalf("run = %q / %q", runStatus, errorCode)
	}

	// A parked connection is not retried by the scheduler.
	if err := h.garmin.Sync(ctx, h.mustConnectionID(t, userID), "incremental", 0); err != nil {
		t.Fatalf("a parked connection must be a no-op, got %v", err)
	}
}

func TestGarminKeyIsNeverReturnedToTheClient(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)
	c := registerOwner(t, h)

	const apiKey = "personal-key-abcdef-123"
	rec := c.do(http.MethodPut, "/api/v1/garmin/key", map[string]string{"api_key": apiKey})
	wantStatus(t, rec, http.StatusCreated)
	if strings.Contains(rec.Body.String(), apiKey) {
		t.Fatal("the API key was echoed back in the response")
	}

	rec = c.do(http.MethodGet, "/api/v1/garmin", nil)
	wantStatus(t, rec, http.StatusOK)

	body := rec.Body.String()
	if strings.Contains(body, apiKey) {
		t.Fatal("the API key appears in the overview")
	}
	for _, forbidden := range []string{"api_key_enc", "access_token", "token_enc", "personal-key-abcdef"} {
		if strings.Contains(body, forbidden) {
			t.Fatalf("overview leaked %q: %s", forbidden, body)
		}
	}

	overview := decode[struct {
		Enabled    bool `json:"enabled"`
		Allowed    bool `json:"allowed"`
		Connection *struct {
			Status   string `json:"status"`
			KeyLast4 string `json:"key_last4"`
		} `json:"connection"`
	}](t, rec)
	if !overview.Enabled || !overview.Allowed {
		t.Fatalf("flags = %+v", overview)
	}
	if overview.Connection == nil || overview.Connection.Status != "connected" {
		t.Fatalf("connection = %+v", overview.Connection)
	}
	if overview.Connection.KeyLast4 != "-123" {
		t.Fatalf("key_last4 = %q, want the last four characters only", overview.Connection.KeyLast4)
	}
}

func TestGarminRejectsANonOwnerUnlessMultiUserIsEnabled(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)

	owner := h.client()
	wantStatus(t, owner.register("owner@example.com", "Owner"), http.StatusCreated)

	member := h.client()
	wantStatus(t, member.register("member@example.com", "Member"), http.StatusCreated)

	rec := member.do(http.MethodPut, "/api/v1/garmin/key", map[string]string{"api_key": "another-key-123456"})
	wantStatus(t, rec, http.StatusForbidden)
	if code := problemCode(t, rec); code != "garmin_not_allowed" {
		t.Fatalf("code = %q", code)
	}
}

func TestGarminRejectedKeyIsNotStored(t *testing.T) {
	fake := newFakeGarminAPI(t)
	fake.mu.Lock()
	fake.tokenStatus = http.StatusUnauthorized
	fake.mu.Unlock()

	h := garminHarness(t, fake)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPut, "/api/v1/garmin/key", map[string]string{"api_key": "bad-key-12345678"})
	wantStatus(t, rec, http.StatusUnprocessableEntity)
	if code := problemCode(t, rec); code != "garmin_key_rejected" {
		t.Fatalf("code = %q", code)
	}

	var count int
	if err := h.store.Pool().QueryRow(context.Background(),
		`select count(*) from garmin_connections`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatal("an unverified key must never be persisted")
	}
}

func TestGarminSyncQueuesAJob(t *testing.T) {
	fake := newFakeGarminAPI(t)
	h := garminHarness(t, fake)
	c := registerOwner(t, h)
	connectGarmin(t, c)

	rec := c.do(http.MethodPost, "/api/v1/garmin/sync", nil)
	wantStatus(t, rec, http.StatusAccepted)
	first := decode[struct {
		JobID string `json:"job_id"`
	}](t, rec)
	if first.JobID == "" {
		t.Fatal("no job id returned")
	}

	// A second click must not queue a duplicate.
	rec = c.do(http.MethodPost, "/api/v1/garmin/sync", nil)
	wantStatus(t, rec, http.StatusAccepted)
	second := decode[struct {
		JobID string `json:"job_id"`
	}](t, rec)
	if second.JobID != first.JobID {
		t.Fatalf("duplicate jobs queued: %s and %s", first.JobID, second.JobID)
	}

	var queued int
	if err := h.store.Pool().QueryRow(context.Background(),
		`select count(*) from jobs where kind = 'garmin.sync'`).Scan(&queued); err != nil {
		t.Fatalf("count jobs: %v", err)
	}
	if queued != 1 {
		t.Fatalf("queued jobs = %d, want 1", queued)
	}
}

func (h *harness) mustConnectionID(t *testing.T, userID string) string {
	t.Helper()
	var id string
	if err := h.store.Pool().QueryRow(context.Background(),
		`select id from garmin_connections where user_id = $1`, userID).Scan(&id); err != nil {
		t.Fatalf("connection id: %v", err)
	}
	return id
}
