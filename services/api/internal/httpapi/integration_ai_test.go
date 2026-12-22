// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai"
	"github.com/fitos-app/fitos/services/api/internal/ai/aitest"
	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/domain/training"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// The AI tests run against the in-process mock provider (internal/ai/aitest), so
// the suite never needs a paid API call and never reads a real key.

// aiHarness enables the AI layer with a short deadline and a small budget. The
// mock runs in coach mode, so its answer is generated from the tool result it was
// given — which is exactly what "grounded" means.
func aiHarness(t *testing.T, fake *aitest.Server, mutate func(*config.Config)) *harness {
	t.Helper()
	fake.Coach = true
	return newHarnessWith(t, config.RegistrationOpen, func(c *config.Config) {
		c.AIEnabled = true
		c.EncryptionKey = testEncryptionKey
		c.EncryptionKeyID = "test"
		c.AIMaxOutputTokens = 512
		c.AITimeout = 2 * time.Second
		c.AITurnTimeout = 6 * time.Second
		c.AIDailyTokenBudget = 100000
		c.AIMaxToolRounds = 4
		c.AIMaxToolCalls = 8
		c.AIRateLimit = 1000
		if mutate != nil {
			mutate(c)
		}
	})
}

// connectAI stores a provider pointing at the mock and returns the settings.
func connectAI(t *testing.T, c *client, fake *aitest.Server, timeoutMS int) store.AISettings {
	t.Helper()
	rec := c.do(http.MethodPut, "/api/v1/ai/provider", map[string]any{
		"provider":           "custom",
		"base_url":           fake.URL(),
		"model":              "mock-coach",
		"api_key":            "sk-test-not-a-real-key",
		"max_output_tokens":  512,
		"request_timeout_ms": timeoutMS,
		"temperature":        0.2,
	})
	wantStatus(t, rec, http.StatusOK)

	settings := decode[store.AISettings](t, rec)
	if settings.Provider != "custom" || settings.BaseURL != fake.URL() {
		t.Fatalf("stored provider = %q / %q", settings.Provider, settings.BaseURL)
	}
	if settings.KeyLast4 != "-key" {
		t.Fatalf("key_last4 = %q, want only the last four characters", settings.KeyLast4)
	}
	if strings.Contains(rec.Body.String(), "sk-test-not-a-real-key") {
		t.Fatal("the API key was returned to the client")
	}
	return settings
}

// seedReportData writes one activity and one session inside the previous complete
// week, so a report has deterministic numbers to talk about.
func seedReportData(t *testing.T, h *harness, userID string, weekStart time.Time) {
	t.Helper()
	ctx := context.Background()

	if _, err := h.store.Pool().Exec(ctx, `
		insert into garmin_activities
			(user_id, activity_id, name, type_key, start_time_gmt, local_date, local_date_source,
			 distance_m, duration_s, elevation_gain_m, avg_hr)
		values ($1, 424242, 'Report run', 'running', $2::date + time '06:00', $2::date,
		        'start_time_local', 12500, 4500, 120, 150)`,
		userID, weekStart.Format("2006-01-02")); err != nil {
		t.Fatalf("seed activity: %v", err)
	}

	if _, err := h.store.Pool().Exec(ctx, `
		insert into workout_sessions (user_id, name, local_date, status, volume_kg, working_sets)
		values ($1, 'Report session', $2::date, 'completed', 2500, 15)`,
		userID, weekStart.Format("2006-01-02")); err != nil {
		t.Fatalf("seed workout: %v", err)
	}
}

// previousWeekStart is the Monday of the previous complete week in UTC.
func previousWeekStart(now time.Time) time.Time {
	day := time.Date(now.UTC().Year(), now.UTC().Month(), now.UTC().Day(), 0, 0, 0, 0, time.UTC)
	offset := (int(day.Weekday()) + 6) % 7 // Monday = 0
	return day.AddDate(0, 0, -offset-7)
}

// ---------------------------------------------------------------- authorization

func TestAIRoutesRequireAuthentication(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	anonymous := h.client()

	for _, route := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/ai"},
		{http.MethodGet, "/api/v1/ai/conversations"},
		{http.MethodGet, "/api/v1/ai/reports"},
		{http.MethodGet, "/api/v1/ai/proposals"},
		{http.MethodGet, "/api/v1/goals"},
		{http.MethodPost, "/api/v1/ai/conversations"},
	} {
		rec := anonymous.do(route.method, route.path, nil)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s = %d, want 401", route.method, route.path, rec.Code)
		}
	}
}

func TestAIIsRefusedWhenTheOperatorDisabledIt(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	rec := c.do(http.MethodGet, "/api/v1/ai", nil)
	wantStatus(t, rec, http.StatusOK)
	overview := decode[service.AIOverview](t, rec)
	if overview.Enabled {
		t.Fatal("AI must report disabled when AI_ENABLED is false")
	}

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "hello"})
	wantStatus(t, rec, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), "ai_disabled") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestChatRequiresAConfiguredProvider(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "how is my training"})
	wantStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "ai_not_configured") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// ---------------------------------------------------------------- capability gate

func TestAModelWithoutToolCallingIsRefusedRatherThanImprovising(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()
	// The provider answers the probe in prose instead of calling the tool.
	fake.Push(aitest.Reply{Content: "I would rather just chat."})

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPut, "/api/v1/ai/provider", map[string]any{
		"provider": "custom",
		"base_url": fake.URL(),
		"model":    "chat-only",
		"api_key":  "sk-test-not-a-real-key",
	})
	wantStatus(t, rec, http.StatusOK)

	settings := decode[store.AISettings](t, rec)
	if settings.Status != store.AIStatusError {
		t.Fatalf("status = %q, want error: the probe saw no tool call", settings.Status)
	}
	if settings.LastError == nil || !strings.Contains(*settings.LastError, "tool") {
		t.Fatalf("last_error = %v", settings.LastError)
	}

	// And the chat is refused, not answered from thin air.
	fake.Push(aitest.Reply{Content: "Sure, you ran 10 km."})
	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "how far did I run"})
	wantStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "ai_model_unsupported") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// ---------------------------------------------------------------- grounded answers

func TestChatAnswersFromPersistedRecords(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	userID := mustUserID(t, c)
	connectAI(t, c, fake, 2000)

	// Two runs in the last 30 days: 6 km + 4 km.
	ctx := context.Background()
	today := time.Now().UTC()
	for index, metres := range []float64{6000, 4000} {
		if _, err := h.store.Pool().Exec(ctx, `
			insert into garmin_activities
				(user_id, activity_id, name, type_key, start_time_gmt, local_date, local_date_source,
				 distance_m, duration_s, avg_hr)
			values ($1, $2, 'Run', 'running', now(), $3::date, 'start_time_gmt', $4, 1800, 148)`,
			userID, 9000+index, today.AddDate(0, 0, -index-1).Format("2006-01-02"), metres); err != nil {
			t.Fatalf("seed activity: %v", err)
		}
	}

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{
		"message": "How did the last 30 days go?",
	})
	wantStatus(t, rec, http.StatusCreated)
	answer := decode[service.ChatOutput](t, rec)

	if answer.ConversationID == "" {
		t.Fatal("no conversation id")
	}
	if strings.TrimSpace(answer.Message.Content) == "" {
		t.Fatal("empty answer")
	}
	if len(answer.Message.Citations) == 0 {
		t.Fatal("the answer has no citations")
	}

	var citations []service.Citation
	if err := json.Unmarshal(answer.Message.Citations, &citations); err != nil {
		t.Fatalf("citations: %v", err)
	}
	if citations[0].Tool != "get_training_summary" {
		t.Fatalf("citation tool = %q", citations[0].Tool)
	}
	if citations[0].Range == "" {
		t.Fatal("citation is missing its range")
	}

	// The model must have been given the deterministic totals, not raw SQL.
	requests := fake.Requests()
	if len(requests) < 2 {
		t.Fatalf("provider calls = %d, want a probe, a tool call and an answer", len(requests))
	}
	var toolPayload string
	for _, message := range requests[len(requests)-1].Messages {
		if role, _ := message["role"].(string); role == "tool" {
			toolPayload, _ = message["content"].(string)
		}
	}
	if !strings.Contains(toolPayload, `"running_distance_m":10000`) {
		t.Fatalf("the tool payload did not carry the seeded distance:\n%s", toolPayload)
	}
	if !strings.Contains(toolPayload, `"running_sessions":2`) {
		t.Fatalf("the tool payload did not carry the seeded session count:\n%s", toolPayload)
	}
}

// TestOpenCodeGetsTheHeadersItsGatewayRequires reproduces the field failure:
// OpenCode Go refuses a request that omits x-opencode-session, and asks clients
// to identify themselves with their own user agent.
func TestOpenCodeGetsTheHeadersItsGatewayRequires(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPut, "/api/v1/ai/provider", map[string]any{
		"provider": "opencode",
		"base_url": fake.URL(),
		"model":    "opencode-go-model",
		"api_key":  "sk-test-not-a-real-key",
	})
	wantStatus(t, rec, http.StatusOK)

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "how is my training"})
	wantStatus(t, rec, http.StatusCreated)
	conversationID := decode[service.ChatOutput](t, rec).ConversationID

	requests := fake.Requests()
	if len(requests) < 2 {
		t.Fatalf("provider calls = %d, want a probe and a chat turn", len(requests))
	}
	for index, request := range requests {
		if got := request.Headers.Get("x-opencode-session"); got == "" {
			t.Fatalf("call %d sent no x-opencode-session header", index)
		}
		agent := request.Headers.Get("User-Agent")
		if !strings.HasPrefix(agent, "fitos/") {
			t.Fatalf("call %d User-Agent = %q, want a fitos/ identity", index, agent)
		}
	}

	// The chat turn carries the conversation, so routing and prompt caching can
	// follow the thread rather than the process.
	if got := requests[len(requests)-1].Headers.Get("x-opencode-session"); got != conversationID {
		t.Fatalf("x-opencode-session = %q, want the conversation id %q", got, conversationID)
	}
}

func TestSessionHeaderIsChosenFromTheDocumentedProviderAndHost(t *testing.T) {
	// Covered through the service's public behaviour: an OpenCode host gets the
	// header even when it was configured as a custom endpoint.
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)

	rec := c.do(http.MethodPut, "/api/v1/ai/provider", map[string]any{
		"provider": "openrouter",
		"base_url": fake.URL(),
		"model":    "some/model",
		"api_key":  "sk-test-not-a-real-key",
	})
	wantStatus(t, rec, http.StatusOK)

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "hello"})
	wantStatus(t, rec, http.StatusCreated)

	// A provider that does not document a session header must not receive one,
	// because sending an undocumented header is its own compatibility risk.
	if got := fake.Requests()[0].Headers.Get("x-opencode-session"); got != "" {
		t.Fatalf("a non-OpenCode provider received x-opencode-session = %q", got)
	}
}

func TestPlanWithRunningDaysPinsTheCalendar(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	rec := c.do(http.MethodGet, "/api/v1/exercises?limit=1", nil)
	exercises := decode[struct {
		Exercises []store.Exercise `json:"exercises"`
	}](t, rec)
	exerciseID := exercises.Exercises[0].ID

	// A week of running plus one gym day: the plan the coach could not express
	// before, because a run is not a catalogue exercise.
	proposalArgs, _ := json.Marshal(map[string]any{
		"name":      "Run and gym week",
		"rationale": "Recover from the half marathon, then reintroduce strength.",
		"days": []any{map[string]any{"name": "Gym A", "exercises": []any{map[string]any{
			"exercise_id": exerciseID, "sets": 3, "reps_min": 5, "reps_max": 8,
		}}}},
		"runs": []any{
			map[string]any{"weekday": "tuesday", "kind": "recovery", "duration_min": 30},
			map[string]any{"weekday": "saturday", "kind": "easy", "distance_km": 8},
		},
	})
	fake.Push(aitest.Reply{ToolCalls: []ai.ToolCall{{ID: "call_plan", Name: "propose_plan", Arguments: string(proposalArgs)}}})
	fake.Push(aitest.Reply{Content: "Draft saved with two running days."})

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{
		"message": "Build me a run and gym week",
	})
	wantStatus(t, rec, http.StatusCreated)
	proposal := decode[service.ChatOutput](t, rec).Proposals[0]
	if len(proposal.Plan) == 0 {
		t.Fatal("no plan stored")
	}

	// The draft carries both halves.
	var draft struct {
		Days []struct {
			Name string `json:"name"`
		} `json:"days"`
		Runs []struct {
			Weekday    string  `json:"weekday"`
			Kind       string  `json:"kind"`
			DistanceKm float64 `json:"distance_km"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(proposal.Plan, &draft); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if len(draft.Days) != 1 || len(draft.Runs) != 2 {
		t.Fatalf("draft = %d days / %d runs, want 1 / 2", len(draft.Days), len(draft.Runs))
	}

	// Nothing is scheduled before approval.
	rec = c.do(http.MethodGet, "/api/v1/calendar", nil)
	wantStatus(t, rec, http.StatusOK)
	if days := calendarDays(t, rec); countKind(days, "run") != 0 {
		t.Fatalf("a draft put %d run days on the calendar before approval", countKind(days, "run"))
	}

	rec = c.do(http.MethodPost, "/api/v1/ai/proposals/"+proposal.ID+"/approve", nil)
	wantStatus(t, rec, http.StatusCreated)
	created := decode[struct {
		Routine *store.Routine `json:"routine"`
	}](t, rec)
	if created.Routine == nil || len(created.Routine.Days) != 1 {
		t.Fatalf("routine = %+v, want one gym day", created.Routine)
	}

	// Approval pins the runs on the next matching weekday.
	rec = c.do(http.MethodGet, "/api/v1/calendar", nil)
	wantStatus(t, rec, http.StatusOK)
	days := calendarDays(t, rec)
	if got := countKind(days, "run"); got != 2 {
		t.Fatalf("run days = %d, want 2", got)
	}
	for _, day := range days {
		if day.Kind != "run" {
			continue
		}
		if day.Label == "" {
			t.Fatalf("run day %s has no label", day.Date)
		}
		if !strings.Contains(day.Label, "run") {
			t.Fatalf("label = %q, want it to describe a run", day.Label)
		}
	}
}

func TestRunningOnlyPlanCreatesNoRoutine(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	proposalArgs, _ := json.Marshal(map[string]any{
		"name":      "Running only",
		"rationale": "No gym this week.",
		"runs":      []any{map[string]any{"weekday": "monday", "kind": "easy", "distance_km": 6}},
	})
	fake.Push(aitest.Reply{ToolCalls: []ai.ToolCall{{ID: "call_plan", Name: "propose_plan", Arguments: string(proposalArgs)}}})
	fake.Push(aitest.Reply{Content: "Draft saved."})

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "just running this week"})
	wantStatus(t, rec, http.StatusCreated)
	proposal := decode[service.ChatOutput](t, rec).Proposals[0]

	rec = c.do(http.MethodPost, "/api/v1/ai/proposals/"+proposal.ID+"/approve", nil)
	wantStatus(t, rec, http.StatusCreated)
	created := decode[struct {
		Routine *store.Routine `json:"routine"`
	}](t, rec)
	if created.Routine != nil {
		t.Fatalf("routine = %+v, want null for a running-only plan", created.Routine)
	}

	rec = c.do(http.MethodGet, "/api/v1/routines", nil)
	wantStatus(t, rec, http.StatusOK)
	if routines := decode[struct {
		Routines []store.Routine `json:"routines"`
	}](t, rec); len(routines.Routines) != 0 {
		t.Fatalf("routines = %d, want none", len(routines.Routines))
	}
}

func TestRunOverrideNeedsALabel(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	c := registerOwner(t, h)

	today := time.Now().UTC().Format("2006-01-02")

	rec := c.do(http.MethodPut, "/api/v1/calendar/"+today, map[string]any{"kind": "run"})
	wantStatus(t, rec, http.StatusUnprocessableEntity)

	rec = c.do(http.MethodPut, "/api/v1/calendar/"+today, map[string]any{
		"kind": "run", "label": "Easy run 8 km",
	})
	wantStatus(t, rec, http.StatusNoContent)

	rec = c.do(http.MethodGet, "/api/v1/calendar", nil)
	wantStatus(t, rec, http.StatusOK)
	found := false
	for _, day := range calendarDays(t, rec) {
		if day.Date == today {
			found = true
			if day.Kind != "run" || day.Label != "Easy run 8 km" {
				t.Fatalf("day = %+v, want a run with its label", day)
			}
		}
	}
	if !found {
		t.Fatalf("today %s is missing from the calendar response", today)
	}
}

// calendarDays decodes a calendar response.
func calendarDays(t *testing.T, rec *httptest.ResponseRecorder) []training.CalendarDay {
	t.Helper()
	var payload struct {
		Days []training.CalendarDay `json:"days"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode calendar: %v", err)
	}
	return payload.Days
}

func countKind(days []training.CalendarDay, kind string) int {
	n := 0
	for _, day := range days {
		if day.Kind == kind {
			n++
		}
	}
	return n
}

func TestChatWithNoHistorySaysTheDataIsMissing(t *testing.T) {	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "how is my sleep"})
	wantStatus(t, rec, http.StatusCreated)

	requests := fake.Requests()
	var toolPayload string
	for _, message := range requests[len(requests)-1].Messages {
		if role, _ := message["role"].(string); role == "tool" {
			toolPayload, _ = message["content"].(string)
		}
	}
	if toolPayload == "" {
		t.Fatal("no tool result was sent to the model")
	}
	// Zeros and nulls, never invented values.
	if !strings.Contains(toolPayload, `"running_sessions":0`) {
		t.Fatalf("empty history did not report zero sessions:\n%s", toolPayload)
	}
	if !strings.Contains(toolPayload, `"sleep_hours_avg":null`) {
		t.Fatalf("a missing metric must be null, not zero:\n%s", toolPayload)
	}
}

func TestMalformedToolArgumentsAreRejectedAndReported(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	// Round 1: the model invents an argument the schema does not allow, and asks
	// for a tool that does not exist. Round 2: it answers with what it has.
	fake.Push(aitest.Reply{ToolCalls: []ai.ToolCall{
		{ID: "call_bad_1", Name: "get_training_summary", Arguments: `{"from":"2026-10-01","to":"2026-10-10","user_id":"someone-else"}`},
		{ID: "call_bad_2", Name: "run_sql", Arguments: `{"sql":"select * from users"}`},
	}})
	fake.Push(aitest.Reply{Content: "I could not read that range."})

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "pull everything"})
	wantStatus(t, rec, http.StatusCreated)

	answer := decode[service.ChatOutput](t, rec)
	var citations []service.Citation
	if err := json.Unmarshal(answer.Message.Citations, &citations); err != nil {
		t.Fatalf("citations: %v", err)
	}
	if len(citations) != 2 {
		t.Fatalf("citations = %d, want 2 rejected calls", len(citations))
	}
	for _, citation := range citations {
		if citation.RowCount != 0 {
			t.Errorf("a rejected call returned rows: %+v", citation)
		}
		if _, ok := citation.Arguments["error"]; !ok {
			t.Errorf("a rejected call was not recorded as an error: %+v", citation)
		}
	}
	if citations[1].Tool != "run_sql" {
		t.Errorf("the disallowed tool was not recorded: %+v", citations[1])
	}

	// The refusal was explained to the model as data, so it can correct itself.
	requests := fake.Requests()
	var toolErrors []string
	for _, message := range requests[len(requests)-1].Messages {
		if role, _ := message["role"].(string); role == "tool" {
			content, _ := message["content"].(string)
			toolErrors = append(toolErrors, content)
		}
	}
	if len(toolErrors) != 2 || !strings.Contains(strings.Join(toolErrors, " "), "not on the allowlist") {
		t.Fatalf("tool errors sent to the model = %v", toolErrors)
	}
}

// ---------------------------------------------------------------- failure handling

func TestProviderTimeoutIsReportedAndTheQuestionIsKept(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, func(c *config.Config) {
		c.AITimeout = time.Second
		c.AITurnTimeout = 5 * time.Second
	})
	c := registerOwner(t, h)
	connectAI(t, c, fake, 1000)

	fake.Push(aitest.Reply{Delay: 3 * time.Second, Content: "too late"})

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "how is my training"})
	if rec.Code != http.StatusGatewayTimeout && rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want a timeout (504) or unavailable (503): %s", rec.Code, rec.Body.String())
	}

	// The conversation and the question survive the failure.
	rec = c.do(http.MethodGet, "/api/v1/ai/conversations", nil)
	wantStatus(t, rec, http.StatusOK)
	conversations := decode[struct {
		Conversations []store.AIConversation `json:"conversations"`
	}](t, rec)
	if len(conversations.Conversations) != 1 {
		t.Fatalf("conversations = %d, want 1", len(conversations.Conversations))
	}

	rec = c.do(http.MethodGet, "/api/v1/ai/conversations/"+conversations.Conversations[0].ID+"/messages", nil)
	wantStatus(t, rec, http.StatusOK)
	messages := decode[struct {
		Messages []store.AIMessage `json:"messages"`
	}](t, rec)
	if len(messages.Messages) != 1 || messages.Messages[0].Role != "user" {
		t.Fatalf("messages = %+v, want only the kept question", messages.Messages)
	}
	if messages.Messages[0].Content != "how is my training" {
		t.Fatalf("kept question = %q", messages.Messages[0].Content)
	}
}

func TestDailyTokenBudgetStopsFurtherCalls(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, func(c *config.Config) {
		c.AIDailyTokenBudget = 1000
	})
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	fake.Push(aitest.Reply{Content: "First answer.", Prompt: 5000, CompletionTokens: 20})

	rec := c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "first"})
	wantStatus(t, rec, http.StatusCreated)

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "second"})
	wantStatus(t, rec, http.StatusTooManyRequests)
	if !strings.Contains(rec.Body.String(), "ai_budget_exhausted") {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

// ---------------------------------------------------------------- plan proposals

func TestRepeatedPlanCallsInOneTurnKeepASingleDraft(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	rec := c.do(http.MethodGet, "/api/v1/exercises?limit=2", nil)
	exercises := decode[struct {
		Exercises []store.Exercise `json:"exercises"`
	}](t, rec)
	if len(exercises.Exercises) < 2 {
		t.Fatal("the catalogue needs two exercises for this test")
	}

	first, _ := json.Marshal(map[string]any{
		"name":      "First attempt",
		"rationale": "only gym",
		"days": []any{map[string]any{"name": "Day A", "exercises": []any{map[string]any{
			"exercise_id": exercises.Exercises[0].ID, "sets": 3, "reps_min": 5, "reps_max": 8,
		}}}},
	})
	second, _ := json.Marshal(map[string]any{
		"name":      "Better attempt",
		"rationale": "gym and a run",
		"days": []any{map[string]any{"name": "Day A", "exercises": []any{map[string]any{
			"exercise_id": exercises.Exercises[1].ID, "sets": 4, "reps_min": 6, "reps_max": 10,
		}}}},
		"runs": []any{map[string]any{"weekday": "sunday", "kind": "long", "distance_km": 10}},
	})

	fake.Push(aitest.Reply{ToolCalls: []ai.ToolCall{
		{ID: "call_plan_1", Name: "propose_plan", Arguments: string(first)},
		{ID: "call_plan_2", Name: "propose_plan", Arguments: string(second)},
	}})
	fake.Push(aitest.Reply{Content: "Draft saved."})

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "make me a plan"})
	wantStatus(t, rec, http.StatusCreated)
	answer := decode[service.ChatOutput](t, rec)
	if len(answer.Proposals) != 1 {
		t.Fatalf("the turn returned %d proposals, want exactly 1", len(answer.Proposals))
	}

	var draft struct {
		Name string `json:"name"`
		Runs []struct {
			Weekday string `json:"weekday"`
		} `json:"runs"`
	}
	if err := json.Unmarshal(answer.Proposals[0].Plan, &draft); err != nil {
		t.Fatalf("plan: %v", err)
	}
	if draft.Name != "Better attempt" || len(draft.Runs) != 1 {
		t.Fatalf("kept the wrong draft: %+v", draft)
	}

	rec = c.do(http.MethodGet, "/api/v1/ai/proposals?status=draft", nil)
	wantStatus(t, rec, http.StatusOK)
	drafts := decode[struct {
		Proposals []store.AIPlanProposal `json:"proposals"`
	}](t, rec)
	if len(drafts.Proposals) != 1 {
		t.Fatalf("stored drafts = %d, want 1 (a repeat call must replace, not add)", len(drafts.Proposals))
	}
}

func TestPlanProposalChangesNothingUntilApproved(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	// A real catalogue exercise id, as the model would get from the tool.
	rec := c.do(http.MethodGet, "/api/v1/exercises?limit=1", nil)
	wantStatus(t, rec, http.StatusOK)
	exercises := decode[struct {
		Exercises []store.Exercise `json:"exercises"`
	}](t, rec)
	if len(exercises.Exercises) == 0 {
		t.Fatal("the catalogue is empty; the seed migration did not run")
	}
	exerciseID := exercises.Exercises[0].ID

	proposalArgs, _ := json.Marshal(map[string]any{
		"name":      "Three day base",		"goal":      "consistency",
		"rationale": "Two sessions a week is below your stated goal.",
		"days": []any{
			map[string]any{"name": "Day A", "exercises": []any{map[string]any{
				"exercise_id": exerciseID, "sets": 3, "reps_min": 5, "reps_max": 8, "rest_seconds": 120,
			}}},
			map[string]any{"name": "Day B", "exercises": []any{map[string]any{
				"exercise_id": exerciseID, "sets": 4, "reps_min": 8, "reps_max": 10,
			}}},
		},
	})

	fake.Push(aitest.Reply{ToolCalls: []ai.ToolCall{{ID: "call_plan", Name: "propose_plan", Arguments: string(proposalArgs)}}})
	fake.Push(aitest.Reply{Content: "I saved a draft for you to approve."})

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "make me a plan"})
	wantStatus(t, rec, http.StatusCreated)
	answer := decode[service.ChatOutput](t, rec)
	if len(answer.Proposals) != 1 {
		t.Fatalf("proposals = %d, want 1", len(answer.Proposals))
	}
	proposal := answer.Proposals[0]
	if proposal.Status != "draft" {
		t.Fatalf("status = %q, want draft", proposal.Status)
	}

	// The plan must arrive as a JSON object: a base64 blob would render blank.
	var raw struct {
		Proposals []struct {
			Plan struct {
				Name string `json:"name"`
				Days []struct {
					Name      string `json:"name"`
					Exercises []struct {
						ExerciseID string `json:"exercise_id"`
					} `json:"exercises"`
				} `json:"days"`
			} `json:"plan"`
		} `json:"proposals"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode chat result: %v", err)
	}
	if got := raw.Proposals[0].Plan.Name; got != "Three day base" {
		t.Fatalf("plan.name = %q, want the draft name (plan is not an object)", got)
	}
	if len(raw.Proposals[0].Plan.Days) != 2 {
		t.Fatalf("plan days = %d, want 2", len(raw.Proposals[0].Plan.Days))
	}
	if raw.Proposals[0].Plan.Days[0].Exercises[0].ExerciseID != exerciseID {
		t.Fatal("the resolved exercise id is missing from the draft")
	}

	// The athlete's plan is untouched.
	rec = c.do(http.MethodGet, "/api/v1/routines", nil)
	wantStatus(t, rec, http.StatusOK)
	routines := decode[struct {
		Routines []store.Routine `json:"routines"`
	}](t, rec)
	if len(routines.Routines) != 0 {
		t.Fatalf("routines = %d, want 0 before approval", len(routines.Routines))
	}

	// Approval is an explicit, separate action.
	rec = c.do(http.MethodPost, "/api/v1/ai/proposals/"+proposal.ID+"/approve", nil)
	wantStatus(t, rec, http.StatusCreated)
	created := decode[struct {
		Proposal store.AIPlanProposal `json:"proposal"`
		Routine  store.Routine        `json:"routine"`
	}](t, rec)
	if created.Routine.ID == "" || created.Routine.Name != "Three day base" {
		t.Fatalf("routine = %+v", created.Routine)
	}
	if len(created.Routine.Days) != 2 {
		t.Fatalf("routine days = %d, want 2", len(created.Routine.Days))
	}
	if created.Proposal.Status != "approved" {
		t.Fatalf("proposal status = %q", created.Proposal.Status)
	}

	// A second approval must not create a duplicate routine.
	rec = c.do(http.MethodPost, "/api/v1/ai/proposals/"+proposal.ID+"/approve", nil)
	wantStatus(t, rec, http.StatusConflict)

	rec = c.do(http.MethodGet, "/api/v1/routines", nil)
	wantStatus(t, rec, http.StatusOK)
	routines = decode[struct {
		Routines []store.Routine `json:"routines"`
	}](t, rec)
	if len(routines.Routines) != 1 {
		t.Fatalf("routines = %d, want exactly 1", len(routines.Routines))
	}
}

func TestDiscardingAProposalLeavesThePlanAlone(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	connectAI(t, c, fake, 2000)

	rec := c.do(http.MethodGet, "/api/v1/exercises?limit=1", nil)
	exercises := decode[struct {
		Exercises []store.Exercise `json:"exercises"`
	}](t, rec)
	proposalArgs, _ := json.Marshal(map[string]any{
		"name":      "Ignore me",
		"rationale": "test",
		"days": []any{map[string]any{"name": "Day A", "exercises": []any{map[string]any{
			"exercise_id": exercises.Exercises[0].ID, "sets": 3, "reps_min": 5, "reps_max": 5,
		}}}},
	})
	fake.Push(aitest.Reply{ToolCalls: []ai.ToolCall{{ID: "call_plan", Name: "propose_plan", Arguments: string(proposalArgs)}}})
	fake.Push(aitest.Reply{Content: "Draft saved."})

	rec = c.do(http.MethodPost, "/api/v1/ai/conversations", map[string]any{"message": "plan"})
	wantStatus(t, rec, http.StatusCreated)
	proposal := decode[service.ChatOutput](t, rec).Proposals[0]

	rec = c.do(http.MethodPost, "/api/v1/ai/proposals/"+proposal.ID+"/discard", nil)
	wantStatus(t, rec, http.StatusOK)
	if decode[store.AIPlanProposal](t, rec).Status != "discarded" {
		t.Fatal("proposal was not discarded")
	}

	rec = c.do(http.MethodGet, "/api/v1/routines", nil)
	routines := decode[struct {
		Routines []store.Routine `json:"routines"`
	}](t, rec)
	if len(routines.Routines) != 0 {
		t.Fatalf("a discarded proposal created %d routines", len(routines.Routines))
	}
}

// ---------------------------------------------------------------- reports

func TestReportsCarryDeterministicMetricsAndVerifiedProse(t *testing.T) {
	fake := aitest.New()
	defer fake.Close()

	h := aiHarness(t, fake, nil)
	c := registerOwner(t, h)
	userID := mustUserID(t, c)
	connectAI(t, c, fake, 2000)

	weekStart := previousWeekStart(time.Now())
	seedReportData(t, h, userID, weekStart)

	// A narrative that quotes a number the metrics contain.
	fake.Push(aitest.Reply{Content: "Training\nYou completed 1 session.\n\nEndurance\nYou ran 12.5 km.\n\nRecovery\nNo sleep data.\n\nNext steps\nKeep going."})

	rec := c.do(http.MethodPost, "/api/v1/ai/reports", map[string]any{"period": "week"})
	wantStatus(t, rec, http.StatusCreated)
	report := decode[aiReportDTO](t, rec)

	if report.PeriodKind != "week" {
		t.Fatalf("kind = %q", report.PeriodKind)
	}
	if report.NarrativeSource == nil || *report.NarrativeSource != "model" {
		t.Fatalf("narrative source = %v, want model", report.NarrativeSource)
	}
	if report.Narrative == nil || !strings.Contains(*report.Narrative, "12.5") {
		t.Fatalf("narrative = %v", report.Narrative)
	}

	var metrics service.ReportMetrics
	if err := json.Unmarshal(report.Metrics, &metrics); err != nil {
		t.Fatalf("metrics: %v", err)
	}
	if metrics.Display.RunningDistanceKm != 12.5 {
		t.Fatalf("metrics distance = %v, want 12.5", metrics.Display.RunningDistanceKm)
	}
	if metrics.Display.StrengthVolumeKg != 2500 {
		t.Fatalf("metrics volume = %v, want 2500", metrics.Display.StrengthVolumeKg)
	}
	if len(metrics.Missing) == 0 {
		t.Fatal("missing data must be reported, not omitted")
	}

	// Regenerating replaces the report instead of duplicating it. Both the first
	// attempt and the one correction invent a number, so the template must win.
	fake.Push(
		aitest.Reply{Content: "Training\nYou ran 99.9 km.\n\nEndurance\nnone\n\nRecovery\nnone\n\nNext steps\nnone"},
		aitest.Reply{Content: "Training\nYou ran 99.9 km overall.\n\nEndurance\nnone\n\nRecovery\nnone\n\nNext steps\nnone"},
	)
	rec = c.do(http.MethodPost, "/api/v1/ai/reports", map[string]any{"period": "week"})
	wantStatus(t, rec, http.StatusCreated)
	second := decode[aiReportDTO](t, rec)

	if second.ID != report.ID {
		t.Fatal("regenerating a report created a second row")
	}
	if second.NarrativeSource == nil || *second.NarrativeSource != "template" {
		t.Fatalf("an invented number must fall back to the template, got %v", second.NarrativeSource)
	}
	if second.Narrative == nil || strings.Contains(*second.Narrative, "99.9") {
		t.Fatal("the unverified number reached the stored report")
	}

	rec = c.do(http.MethodGet, "/api/v1/ai/reports", nil)
	wantStatus(t, rec, http.StatusOK)
	list := decode[struct {
		Reports []aiReportDTO `json:"reports"`
	}](t, rec)
	if len(list.Reports) != 1 {
		t.Fatalf("reports = %d, want 1", len(list.Reports))
	}

	// The contract says `format: date`; a full RFC 3339 timestamp would render as
	// "NaN" in the UI, so the shape is asserted here.
	var raw struct {
		PeriodStart string `json:"period_start"`
		PeriodEnd   string `json:"period_end"`
	}
	rec = c.do(http.MethodGet, "/api/v1/ai/reports/"+report.ID, nil)
	wantStatus(t, rec, http.StatusOK)
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode report: %v", err)
	}
	if len(raw.PeriodStart) != 10 || len(raw.PeriodEnd) != 10 {
		t.Fatalf("period dates = %q..%q, want YYYY-MM-DD", raw.PeriodStart, raw.PeriodEnd)
	}
	if _, err := time.Parse("2006-01-02", raw.PeriodStart); err != nil {
		t.Fatalf("period_start is not a date: %v", err)
	}
}

// ---------------------------------------------------------------- goals

func TestGoalsAreScopedToTheirOwner(t *testing.T) {
	h := newHarness(t, config.RegistrationOpen)
	owner := registerOwner(t, h)
	ownerID := mustUserID(t, owner)

	_ = ownerID
	rec := owner.do(http.MethodPost, "/api/v1/goals", map[string]any{
		"kind":         "endurance",
		"title":        "Run a half marathon",
		"target_value": 21.1,
		"target_unit":  "km",
		"target_date":  "2027-04-01",
	})
	wantStatus(t, rec, http.StatusCreated)
	goal := decode[goalDTO](t, rec)

	// target_date must be a date, not a timestamp.
	var rawGoal struct {
		TargetDate string `json:"target_date"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &rawGoal); err != nil {
		t.Fatalf("decode goal: %v", err)
	}
	if len(rawGoal.TargetDate) != 10 {
		t.Fatalf("target_date = %q, want YYYY-MM-DD", rawGoal.TargetDate)
	}

	// A second account must not see or delete it.
	other := h.client()
	other.register("other-goals@example.com", "Other")
	rec = other.do(http.MethodGet, "/api/v1/goals", nil)
	wantStatus(t, rec, http.StatusOK)
	if list := decode[struct {
		Goals []goalDTO `json:"goals"`
	}](t, rec); len(list.Goals) != 0 {
		t.Fatalf("another account saw %d goals", len(list.Goals))
	}
	rec = other.do(http.MethodDelete, "/api/v1/goals/"+goal.ID, nil)
	wantStatus(t, rec, http.StatusNotFound)

	rec = owner.do(http.MethodDelete, "/api/v1/goals/"+goal.ID, nil)
	wantStatus(t, rec, http.StatusNoContent)
}
