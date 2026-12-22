// SPDX-License-Identifier: AGPL-3.0-or-later

// Package aitest provides an in-process OpenAI-compatible server. It exists so
// the core suite never needs a paid API call, and so the app can be exercised
// end to end without a provider account (cmd/mockai serves it on a port).
package aitest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai"
)

// Reply is one scripted completion.
type Reply struct {
	Content   string
	ToolCalls []ai.ToolCall
	Prompt    int
	CompletionTokens int
	// Status, when set, makes the server answer with that HTTP status instead.
	Status int
	// Body, when set, replaces the JSON body of an error response.
	Body string
	// Delay slows the answer down, for timeout tests.
	Delay time.Duration
}

// Request is a recorded provider call, for assertions.
type Request struct {
	Model      string           `json:"model"`
	Messages   []map[string]any `json:"messages"`
	Tools      []map[string]any `json:"tools"`
	ToolChoice string           `json:"tool_choice"`
	MaxTokens  int              `json:"max_tokens"`
	// Headers is a copy of the request headers, so a test can assert identity and
	// session headers without reaching into the transport.
	Headers http.Header `json:"-"`
}

// Server is a scripted OpenAI-compatible endpoint.
type Server struct {
	HTTP *httptest.Server

	mu       sync.Mutex
	script   []Reply
	requests []Request
	// Coach makes the server behave like a minimal assistant that calls one tool
	// and then answers from its result. Used by the standalone mock for manual
	// checks; tests normally script replies instead.
	Coach bool
}

// New starts a server. Call Close when done (httptest does it in tests).
func New() *Server {
	s := &Server{}
	s.HTTP = httptest.NewServer(s.Handler())
	return s
}

// NewHandler returns the bare handler, for a standalone process (cmd/mockai).
func NewHandler(coach bool) http.Handler {
	s := &Server{Coach: coach}
	return s.Handler()
}

// Handler exposes the server's mux.
func (s *Server) Handler() http.Handler {
	return http.HandlerFunc(s.serve)
}

// URL is the API root to configure as the provider base URL.
func (s *Server) URL() string { return s.HTTP.URL + "/v1" }

// Close stops the server.
func (s *Server) Close() { s.HTTP.Close() }

// Push queues replies. When the queue is empty the server answers with a plain
// sentence rather than failing, so a forgotten script shows up as odd text and
// not as a confusing 500.
func (s *Server) Push(replies ...Reply) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.script = append(s.script, replies...)
}

// Requests returns the recorded calls.
func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Request, len(s.requests))
	copy(out, s.requests)
	return out
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if !strings.HasSuffix(r.URL.Path, "/chat/completions") {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"message":"unknown path"}}`))
		return
	}

	var raw struct {
		Model      string           `json:"model"`
		Messages   []map[string]any `json:"messages"`
		Tools      []map[string]any `json:"tools"`
		ToolChoice string           `json:"tool_choice"`
		MaxTokens  int              `json:"max_tokens"`
	}
	if err := json.NewDecoder(r.Body).Decode(&raw); err != nil {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":{"message":"unreadable request"}}`))
		return
	}

	s.mu.Lock()
	s.requests = append(s.requests, Request{
		Model:      raw.Model,
		Messages:   raw.Messages,
		Tools:      raw.Tools,
		ToolChoice: raw.ToolChoice,
		MaxTokens:  raw.MaxTokens,
		Headers:    r.Header.Clone(),
	})
	coach := s.Coach
	var reply Reply
	if len(s.script) > 0 {
		reply = s.script[0]
		s.script = s.script[1:]
	}
	s.mu.Unlock()

	if reply.Delay > 0 {
		select {
		case <-time.After(reply.Delay):
		case <-r.Context().Done():
			return
		}
	}

	if reply.Status != 0 {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(reply.Status)
		body := reply.Body
		if body == "" {
			body = `{"error":{"message":"scripted failure"}}`
		}
		_, _ = w.Write([]byte(body))
		return
	}

	if reply.Content == "" && len(reply.ToolCalls) == 0 {
		if coach {
			reply = coachReply(raw.Messages, raw.Tools)
		} else {
			reply = Reply{Content: "I do not have anything to add."}
		}
	}

	writeCompletion(w, raw.Model, reply)
}

// coachReply mimics a capable model: call one tool first, then answer from the
// tool result. Numbers in the answer come from the tool payload, which is what
// makes the mock useful for checking that deterministic metrics reach the model.
func coachReply(messages []map[string]any, tools []map[string]any) Reply {
	var (
		lastUser     string
		lastToolName string
		toolResult   string
	)
	for _, m := range messages {
		role, _ := m["role"].(string)
		content, _ := m["content"].(string)
		switch role {
		case "user":
			lastUser = content
		case "tool":
			lastToolName = content
			toolResult = content
		}
	}
	_ = lastToolName

	// A question about a plan walks the same path a real model would: read the
	// catalogue, then propose using a real exercise id.
	if toolResult == "" && strings.Contains(strings.ToLower(lastUser), "plan") {
		if name := hasTool(tools, "get_exercise_catalogue"); name != "" {
			return Reply{ToolCalls: []ai.ToolCall{{ID: "call_mock_cat", Name: name, Arguments: `{"limit":2}`}}}
		}
	}
	if strings.Contains(toolResult, `"id":`) && strings.Contains(strings.ToLower(lastUser), "plan") {
		if id := firstExerciseID(toolResult); id != "" {
			args, _ := json.Marshal(map[string]any{
				"name":      "Mock two day plan",
				"goal":      "consistency",
				"rationale": "A mock draft, so the approval flow can be exercised end to end.",
				"days": []any{
					map[string]any{"name": "Day A", "exercises": []any{map[string]any{
						"exercise_id": id, "sets": 3, "reps_min": 5, "reps_max": 8, "rest_seconds": 120,
					}}},
					map[string]any{"name": "Day B", "exercises": []any{map[string]any{
						"exercise_id": id, "sets": 4, "reps_min": 8, "reps_max": 12,
					}}},
				},
			})
			return Reply{ToolCalls: []ai.ToolCall{{
				ID:        "call_mock_plan",
				Name:      hasTool(tools, "propose_plan"),
				Arguments: string(args),
			}}}
		}
	}

	if toolResult == "" && len(tools) > 0 {
		name := toolName(tools[0])
		args := `{"from":"","to":""}`
		if name == "get_goals" || name == "get_exercise_catalogue" {
			args = `{}`
		}
		return Reply{ToolCalls: []ai.ToolCall{{ID: "call_mock_1", Name: name, Arguments: args}}}
	}

	summary := toolResult
	if len(summary) > 900 {
		summary = summary[:900] + "…"
	}
	return Reply{
		Content: "Here is what your records show. " + summary +
			"\n\nThis is descriptive, not medical advice, and a change in one metric does not prove another caused it.",
		Prompt:           120,
		CompletionTokens: 80,
	}
}

// hasTool returns the tool's name when it is available, else "".
func hasTool(tools []map[string]any, want string) string {
	for _, tool := range tools {
		if toolName(tool) == want {
			return want
		}
	}
	return ""
}

// firstExerciseID pulls the first catalogue id out of a tool payload.
func firstExerciseID(payload string) string {
	const marker = `"id":"`
	index := strings.Index(payload, marker)
	if index < 0 {
		return ""
	}
	rest := payload[index+len(marker):]
	end := strings.Index(rest, `"`)
	if end < 0 {
		return ""
	}
	return rest[:end]
}

func toolName(tool map[string]any) string {
	fn, _ := tool["function"].(map[string]any)
	name, _ := fn["name"].(string)
	return name
}

func writeCompletion(w http.ResponseWriter, model string, reply Reply) {
	message := map[string]any{"role": "assistant", "content": reply.Content}
	if len(reply.ToolCalls) > 0 {
		calls := make([]map[string]any, 0, len(reply.ToolCalls))
		for _, call := range reply.ToolCalls {
			calls = append(calls, map[string]any{
				"id":   call.ID,
				"type": "function",
				"function": map[string]any{
					"name":      call.Name,
					"arguments": call.Arguments,
				},
			})
		}
		message["tool_calls"] = calls
		if reply.Content == "" {
			message["content"] = nil
		}
	}

	body, _ := json.Marshal(map[string]any{
		"id":    "chatcmpl-mock",
		"object": "chat.completion",
		"model": model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       message,
			"finish_reason": finishReason(reply),
		}},
		"usage": map[string]any{
			"prompt_tokens":     reply.Prompt,
			"completion_tokens": reply.CompletionTokens,
			"total_tokens":      reply.Prompt + reply.CompletionTokens,
		},
	})

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(body)
}

func finishReason(reply Reply) string {
	if len(reply.ToolCalls) > 0 {
		return "tool_calls"
	}
	return "stop"
}
