// SPDX-License-Identifier: AGPL-3.0-or-later

package garmin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeGarmin struct {
	server   *httptest.Server
	tokenHits int32
	dataHits  int32
	lastAuth  atomic.Value // string
	handlers  map[string]http.HandlerFunc
	tokenBody string
	tokenCode int

	mu         sync.Mutex
	lastAccept string
}

func newFakeGarmin(t *testing.T) *fakeGarmin {
	t.Helper()
	// The documented response is a bare JWT in the body, not JSON.
	token := makeJWT(t, time.Now().Add(24*time.Hour).Unix())

	f := &fakeGarmin{
		handlers:  map[string]http.HandlerFunc{},
		tokenBody: token,
		tokenCode: http.StatusOK,
	}

	mux := http.NewServeMux()
	mux.HandleFunc(tokenPath, func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&f.tokenHits, 1)
		if r.Method != http.MethodPost {
			t.Errorf("token method = %s, want POST", r.Method)
		}
		auth := r.Header.Get("Authorization")
		if !strings.HasPrefix(auth, "ApiKey ") {
			t.Errorf("token Authorization = %q, want ApiKey prefix", auth)
		}
		// Garmin answers 406 when the caller asks for JSON here.
		f.mu.Lock()
		f.lastAccept = r.Header.Get("Accept")
		f.mu.Unlock()
		if r.Header.Get("Accept") == "application/json" {
			w.WriteHeader(http.StatusNotAcceptable)
			return
		}
		w.Header().Set("Content-Type", "text/plain")
		w.WriteHeader(f.tokenCode)
		_, _ = w.Write([]byte(f.tokenBody))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&f.dataHits, 1)
		f.lastAuth.Store(r.Header.Get("Authorization"))
		if h, ok := f.handlers[r.URL.Path]; ok {
			h(w, r)
			return
		}
		http.NotFound(w, r)
	})

	f.server = httptest.NewServer(mux)
	t.Cleanup(f.server.Close)
	return f
}

func (f *fakeGarmin) client(t *testing.T) *Client {
	t.Helper()
	cfg := DefaultConfig()
	cfg.BaseURL = f.server.URL
	cfg.TokenURL = f.server.URL + tokenPath
	cfg.MinInterval = 0
	cfg.MaxAttempts = 3

	c, err := New("a-personal-api-key", cfg)
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	c.sleep = func(context.Context, time.Duration) error { return nil }
	return c
}

func jsonHandler(status int, body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}
}

// ---------------------------------------------------------------- token

func TestTokenExchangeFollowsTheDocumentedContract(t *testing.T) {
	f := newFakeGarmin(t)
	c := f.client(t)

	var persisted *Token
	c.OnToken(func(tok Token) error {
		copied := tok
		persisted = &copied
		return nil
	})

	tok, err := c.Token(context.Background())
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	// The body is the token itself, so the value must survive verbatim.
	if tok.Value != f.tokenBody {
		t.Fatalf("token = %q, want the response body", tok.Value)
	}
	if atomic.LoadInt32(&f.tokenHits) != 1 {
		t.Fatalf("token endpoint hit %d times", f.tokenHits)
	}
	if persisted == nil || persisted.Value != f.tokenBody {
		t.Fatal("the token was not handed to the persistence callback")
	}

	f.mu.Lock()
	accept := f.lastAccept
	f.mu.Unlock()
	if accept != "*/*" {
		t.Fatalf("Accept = %q, want */*; Garmin answers 406 to application/json", accept)
	}

	// The JWT exp claim is honoured.
	if until := time.Until(tok.ExpiresAt); until < 23*time.Hour || until > 25*time.Hour {
		t.Fatalf("expiry = %v, want ~24h from the exp claim", until)
	}
}

func TestTokenRequestWouldGet406IfItAskedForJSON(t *testing.T) {
	f := newFakeGarmin(t)
	c := f.client(t)

	// Force the old behaviour and confirm the stub reproduces the real failure.
	f.mu.Lock()
	f.lastAccept = ""
	f.mu.Unlock()

	req, err := http.NewRequest(http.MethodPost, f.server.URL+tokenPath, nil)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	req.Header.Set("Authorization", "ApiKey a-personal-api-key")
	req.Header.Set("Accept", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("status = %d, want 406", resp.StatusCode)
	}

	// And the client itself no longer does that.
	if _, err := c.Token(context.Background()); err != nil {
		t.Fatalf("the client must succeed where application/json fails: %v", err)
	}
}

func TestTokenJSONEnvelopeIsStillAccepted(t *testing.T) {
	f := newFakeGarmin(t)
	f.tokenBody = `{"access_token":"wrapped-token-value-123456","expires_in":3600}`
	c := f.client(t)

	tok, err := c.Token(context.Background())
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	if tok.Value != "wrapped-token-value-123456" {
		t.Fatalf("token = %q", tok.Value)
	}
	if until := time.Until(tok.ExpiresAt); until < 50*time.Minute || until > 70*time.Minute {
		t.Fatalf("expiry = %v, want ~1h from expires_in", until)
	}
}

func TestRejectedKeyIsAnAuthFailure(t *testing.T) {
	f := newFakeGarmin(t)
	f.tokenCode = http.StatusUnauthorized
	f.tokenBody = `{"message":"unauthorized"}`

	_, err := f.client(t).Token(context.Background())
	if !IsAuth(err) {
		t.Fatalf("err = %v, want an auth failure", err)
	}
}

// The live gateway answers 400, not 401, for a key it will not accept. Treating
// that as "temporarily unavailable" would tell the athlete to try again later
// when the only fix is a new key.
func TestBadRequestFromTokenEndpointIsAlsoAnAuthFailure(t *testing.T) {
	f := newFakeGarmin(t)
	f.tokenCode = http.StatusBadRequest
	f.tokenBody = `{"message":"bad request"}`

	_, err := f.client(t).Token(context.Background())
	if !IsAuth(err) {
		t.Fatalf("err = %v, want an auth failure", err)
	}
	if IsRetryable(err) {
		t.Fatal("a rejected key must not be retried")
	}
}

func TestUnknownTokenShapeIsUnsupported(t *testing.T) {
	f := newFakeGarmin(t)
	f.tokenBody = `{"something_else":"value"}`

	_, err := f.client(t).Token(context.Background())
	if !IsUnsupported(err) {
		t.Fatalf("err = %v, want unsupported", err)
	}
}

func TestTokenEndpointOutageIsTemporary(t *testing.T) {
	f := newFakeGarmin(t)
	f.tokenCode = http.StatusServiceUnavailable
	f.tokenBody = `{}`

	_, err := f.client(t).Token(context.Background())
	if !IsKind(err, KindTemporary) {
		t.Fatalf("err = %v, want temporary", err)
	}
}

func TestTokenIsReusedAcrossCalls(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[sleepRangePath] = jsonHandler(200, `[]`)
	c := f.client(t)

	for i := 0; i < 3; i++ {
		if _, err := c.SleepRange(context.Background(), day(2026, 10, 1), day(2026, 10, 2)); err != nil {
			t.Fatalf("sleep: %v", err)
		}
	}
	if hits := atomic.LoadInt32(&f.tokenHits); hits != 1 {
		t.Fatalf("token exchanged %d times, want 1", hits)
	}
}

// ---------------------------------------------------------------- requests

func TestActivitiesUseBearerTokenAndDocumentedQuery(t *testing.T) {
	f := newFakeGarmin(t)
	var query string
	f.handlers[activitiesPath] = func(w http.ResponseWriter, r *http.Request) {
		query = r.URL.RawQuery
		jsonHandler(200, `[{"activityId":11,"activityName":"Morning Run",
			"startTimeGMT":"2026-10-01 06:30:00","startTimeLocal":"2026-10-01 08:30:00",
			"distance":10000.0,"duration":3600.0,"averageHR":150.0}]`)(w, r)
	}

	got, err := f.client(t).Activities(context.Background(), day(2026, 9, 1), day(2026, 10, 1))
	if err != nil {
		t.Fatalf("activities: %v", err)
	}
	if len(got) != 1 || got[0].ActivityID != 11 {
		t.Fatalf("activities = %+v", got)
	}
	if auth, _ := f.lastAuth.Load().(string); !strings.HasPrefix(auth, "Bearer ") {
		t.Fatalf("Authorization = %q, want a bearer token", auth)
	}
	for _, want := range []string{"start=0", "limit=50", "startDate=2026-09-01", "endDate=2026-10-01", "sortOrder=desc"} {
		if !strings.Contains(query, want) {
			t.Errorf("query %q is missing %q", query, want)
		}
	}
}

func TestActivityPaginationStopsOnShortPage(t *testing.T) {
	f := newFakeGarmin(t)
	pages := 0
	f.handlers[activitiesPath] = func(w http.ResponseWriter, r *http.Request) {
		pages++
		start := r.URL.Query().Get("start")
		// First page full, second page short.
		if start == "0" {
			items := make([]map[string]any, 50)
			for i := range items {
				items[i] = map[string]any{"activityId": i + 1, "startTimeGMT": "2026-10-01 06:00:00"}
			}
			body, _ := json.Marshal(items)
			jsonHandler(200, string(body))(w, r)
			return
		}
		jsonHandler(200, `[{"activityId":999,"startTimeGMT":"2026-09-30 06:00:00"}]`)(w, r)
	}

	got, err := f.client(t).Activities(context.Background(), time.Time{}, time.Time{})
	if err != nil {
		t.Fatalf("activities: %v", err)
	}
	if len(got) != 51 {
		t.Fatalf("got %d activities, want 51", len(got))
	}
	if pages != 2 {
		t.Fatalf("pages = %d, want 2", pages)
	}
}

func TestPaginationIsCapped(t *testing.T) {
	f := newFakeGarmin(t)
	hits := 0
	f.handlers[activitiesPath] = func(w http.ResponseWriter, r *http.Request) {
		hits++
		items := make([]map[string]any, 50)
		for i := range items {
			items[i] = map[string]any{"activityId": hits*1000 + i, "startTimeGMT": "2026-10-01 06:00:00"}
		}
		body, _ := json.Marshal(items)
		jsonHandler(200, string(body))(w, r)
	}

	cfg := f.client(t)
	cfg.cfg.MaxPages = 3

	if _, err := cfg.Activities(context.Background(), time.Time{}, time.Time{}); err != nil {
		t.Fatalf("activities: %v", err)
	}
	if hits != 3 {
		t.Fatalf("pages fetched = %d, want the cap of 3", hits)
	}
}

func TestRateLimitIsRetriedWithRetryAfter(t *testing.T) {
	f := newFakeGarmin(t)
	attempts := 0
	f.handlers[dailySummaryPath] = func(w http.ResponseWriter, r *http.Request) {
		attempts++
		if attempts == 1 {
			w.Header().Set("Retry-After", "3")
			jsonHandler(429, `{"message":"slow down"}`)(w, r)
			return
		}
		jsonHandler(200, `{"calendarDate":"2026-10-01","totalSteps":8000}`)(w, r)
	}

	got, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if err != nil {
		t.Fatalf("daily summary: %v", err)
	}
	if v := got.TotalSteps.Int64(); v == nil || *v != 8000 {
		t.Fatalf("summary = %+v", got)
	}
	if attempts != 2 {
		t.Fatalf("attempts = %d, want 2", attempts)
	}
}

func TestRateLimitExhaustionIsRetryable(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = jsonHandler(429, `{}`)

	_, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if !IsKind(err, KindRateLimited) {
		t.Fatalf("err = %v, want rate limited", err)
	}
	if !IsRetryable(err) {
		t.Fatal("a rate-limited failure must be retryable")
	}
}

func TestUnauthorizedTriggersOneReAuthentication(t *testing.T) {
	f := newFakeGarmin(t)
	calls := 0
	f.handlers[hrvRangePath(t)] = func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			jsonHandler(401, `{"message":"token expired"}`)(w, r)
			return
		}
		jsonHandler(200, `{"hrvSummaries":[{"calendarDate":"2026-10-01","lastNightAvg":62}]}`)(w, r)
	}

	got, err := f.client(t).HRVRange(context.Background(), day(2026, 10, 1), day(2026, 10, 7))
	if err != nil {
		t.Fatalf("hrv: %v", err)
	}
	if len(got) != 1 || got[0].LastNightAvg.Int64() == nil || *got[0].LastNightAvg.Int64() != 62 {
		t.Fatalf("hrv = %+v", got)
	}
	if hits := atomic.LoadInt32(&f.tokenHits); hits != 2 {
		t.Fatalf("token exchanges = %d, want 2 (initial + re-auth)", hits)
	}
}

func TestUnauthorizedTwiceIsAnAuthFailure(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = jsonHandler(401, `{}`)

	_, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if !IsAuth(err) {
		t.Fatalf("err = %v, want auth", err)
	}
	if IsRetryable(err) {
		t.Fatal("an auth failure must not be retried forever")
	}
}

func TestForbiddenIsPermanent(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = jsonHandler(403, `{}`)

	_, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if !IsKind(err, KindPermanent) {
		t.Fatalf("err = %v, want permanent", err)
	}
}

func TestServerErrorIsTemporary(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = jsonHandler(502, `{}`)

	_, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if !IsKind(err, KindTemporary) {
		t.Fatalf("err = %v, want temporary", err)
	}
}

func TestMalformedResponseIsUnsupported(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = jsonHandler(200, `<html>not json</html>`)

	_, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if !IsUnsupported(err) {
		t.Fatalf("err = %v, want unsupported", err)
	}
}

func TestMissingDataIsNotAnError(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = jsonHandler(200, `{"calendarDate":"2026-10-01"}`)

	got, err := f.client(t).DailySummary(context.Background(), day(2026, 10, 1))
	if err != nil {
		t.Fatalf("a day with no metrics must not fail: %v", err)
	}
	if v := got.TotalSteps.Int64(); v != nil {
		t.Fatalf("steps = %v, want unset", *v)
	}
}

func TestRequestCancellationStopsRetries(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[dailySummaryPath] = func(w http.ResponseWriter, r *http.Request) {
		jsonHandler(503, `{}`)(w, r)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	_, err := f.client(t).DailySummary(ctx, day(2026, 10, 1))
	if err == nil {
		t.Fatal("expected an error for a cancelled context")
	}
}

// ---------------------------------------------------------------- helpers

func day(year int, month time.Month, d int) time.Time {
	return time.Date(year, month, d, 0, 0, 0, 0, time.UTC)
}

func hrvRangePath(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf(hrvRangePathFormat, "2026-10-01", "2026-10-07")
}

// ---------------------------------------------------------------- sleep ranges

// sleepSpanRange answers like the live API: a span over 32 days is refused with
// an empty 400, and anything shorter returns one record per requested day.
func sleepSpanRange(t *testing.T, widest, calls *int32) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(calls, 1)

		from, errFrom := time.Parse("2006-01-02", r.URL.Query().Get("startDate"))
		to, errTo := time.Parse("2006-01-02", r.URL.Query().Get("endDate"))
		if errFrom != nil || errTo != nil {
			t.Errorf("sleep range dates: %v / %v", errFrom, errTo)
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		span := int32(to.Sub(from).Hours()/24) + 1
		if span > atomic.LoadInt32(widest) {
			atomic.StoreInt32(widest, span)
		}
		if span > 32 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{}`))
			return
		}

		days := make([]map[string]any, 0, span)
		for date := from; !date.After(to); date = date.AddDate(0, 0, 1) {
			days = append(days, map[string]any{
				"calendarDate":     date.Format("2006-01-02"),
				"sleepTimeSeconds": 25200,
			})
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(days)
	}
}

func TestSleepRangeIsChunkedToTheLiveLimit(t *testing.T) {
	f := newFakeGarmin(t)
	var widest, calls int32
	f.handlers[sleepRangePath] = sleepSpanRange(t, &widest, &calls)

	// A 90-day backfill: the span that produced "sleep: unexpected status 400".
	from, to := day(2026, 8, 1), day(2026, 10, 29)
	got, err := f.client(t).SleepRange(context.Background(), from, to)
	if err != nil {
		t.Fatalf("sleep range: %v", err)
	}

	wantDays := int(to.Sub(from).Hours()/24) + 1
	if len(got) != wantDays {
		t.Fatalf("days = %d, want %d (every day in the window)", len(got), wantDays)
	}
	if widest > maxSleepRangeDays {
		t.Fatalf("widest request = %d days, want at most %d", widest, maxSleepRangeDays)
	}
	// 31 + 31 + 28 days.
	if calls != 3 {
		t.Fatalf("range calls = %d, want 3 chunks", calls)
	}
}

func TestSleepRangeFallsBackToSingleDaysWhenTheRangeIsRefused(t *testing.T) {
	f := newFakeGarmin(t)
	f.handlers[sleepRangePath] = jsonHandler(http.StatusBadRequest, `{}`)

	var single int32
	f.handlers[sleepOnePath] = func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&single, 1)
		date := r.URL.Query().Get("date")
		if date == "" {
			t.Errorf("single-day sleep called without ?date=, query was %q", r.URL.RawQuery)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		jsonHandler(http.StatusOK,
			fmt.Sprintf(`{"calendarDate":%q,"sleepTimeSeconds":25200}`, date))(w, r)
	}

	got, err := f.client(t).SleepRange(context.Background(), day(2026, 10, 1), day(2026, 10, 5))
	if err != nil {
		t.Fatalf("a refused chunk must fall back, not fail: %v", err)
	}
	if len(got) != 5 {
		t.Fatalf("days = %d, want 5", len(got))
	}
	if calls := atomic.LoadInt32(&single); calls != 5 {
		t.Fatalf("single-day calls = %d, want 5", calls)
	}
}
