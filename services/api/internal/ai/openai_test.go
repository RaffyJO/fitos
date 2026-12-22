// SPDX-License-Identifier: AGPL-3.0-or-later

package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai"
	"github.com/fitos-app/fitos/services/api/internal/ai/aitest"
)

func newClient(t *testing.T, server *aitest.Server, timeout time.Duration) *ai.OpenAI {
	t.Helper()
	client, err := ai.NewOpenAI(ai.OpenAIConfig{
		Kind:    "custom",
		BaseURL: server.URL(),
		APIKey:  "test-key",
		Model:   "mock-model",
		Timeout: timeout,
	})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	return client
}

func TestChatSendsTheToolsAndReadsToolCalls(t *testing.T) {
	server := aitest.New()
	defer server.Close()

	server.Push(aitest.Reply{
		ToolCalls: []ai.ToolCall{{ID: "call_1", Name: "get_goals", Arguments: `{}`}},
	})

	client := newClient(t, server, 5*time.Second)
	res, err := client.Chat(context.Background(), ai.ChatRequest{
		System:   "system text",
		Messages: []ai.Message{{Role: "user", Content: "how is my training"}},
		Tools: []ai.ToolSpec{{
			Name:        "get_goals",
			Description: "read goals",
			Parameters:  json.RawMessage(`{"type":"object","properties":{}}`),
		}},
		MaxTokens:   256,
		Temperature: 0.3,
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if len(res.ToolCalls) != 1 || res.ToolCalls[0].Name != "get_goals" {
		t.Fatalf("tool calls = %+v, want one get_goals call", res.ToolCalls)
	}

	requests := server.Requests()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	sent := requests[0]
	if sent.Model != "mock-model" {
		t.Fatalf("model = %q, want mock-model", sent.Model)
	}
	if sent.ToolChoice != "auto" {
		t.Fatalf("tool_choice = %q, want auto", sent.ToolChoice)
	}
	if len(sent.Tools) != 1 {
		t.Fatalf("tools sent = %d, want 1", len(sent.Tools))
	}
	if sent.MaxTokens != 256 {
		t.Fatalf("max_tokens = %d, want 256", sent.MaxTokens)
	}
	// The system prompt must be the first message, before the athlete's text.
	if role, _ := sent.Messages[0]["role"].(string); role != "system" {
		t.Fatalf("first message role = %q, want system", role)
	}
	if content, _ := sent.Messages[0]["content"].(string); content != "system text" {
		t.Fatalf("system content = %q", content)
	}
}

func TestChatReturnsUsageAndContent(t *testing.T) {
	server := aitest.New()
	defer server.Close()
	server.Push(aitest.Reply{Content: "  You ran 12 km.  ", Prompt: 120, CompletionTokens: 40})

	client := newClient(t, server, 5*time.Second)
	res, err := client.Chat(context.Background(), ai.ChatRequest{Messages: []ai.Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}
	if res.Content != "You ran 12 km." {
		t.Fatalf("content = %q", res.Content)
	}
	if res.Usage.PromptTokens != 120 || res.Usage.CompletionTokens != 40 {
		t.Fatalf("usage = %+v", res.Usage)
	}
}

func TestChatMapsProviderFailures(t *testing.T) {
	cases := []struct {
		name   string
		status int
		body   string
		want   ai.ErrorKind
	}{
		{"unauthorized", http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, ai.KindAuth},
		{"forbidden", http.StatusForbidden, `{"error":{"message":"no"}}`, ai.KindAuth},
		{"rate limited", http.StatusTooManyRequests, `{"error":{"message":"slow down"}}`, ai.KindRateLimited},
		{"gateway timeout", http.StatusGatewayTimeout, ``, ai.KindTimeout},
		{"server error", http.StatusInternalServerError, ``, ai.KindProvider},
		{"bad request", http.StatusBadRequest, `{"error":{"message":"unsupported parameter"}}`, ai.KindProvider},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := aitest.New()
			defer server.Close()
			server.Push(aitest.Reply{Status: tc.status, Body: tc.body})

			client := newClient(t, server, 5*time.Second)
			_, err := client.Chat(context.Background(), ai.ChatRequest{Messages: []ai.Message{{Role: "user", Content: "hi"}}})
			if err == nil {
				t.Fatal("expected an error")
			}
			if got := ai.KindOf(err); got != tc.want {
				t.Fatalf("kind = %q, want %q (%v)", got, tc.want, err)
			}
		})
	}
}

func TestChatTimesOutUnderItsDeadline(t *testing.T) {
	server := aitest.New()
	defer server.Close()
	server.Push(aitest.Reply{Content: "too late", Delay: 2 * time.Second})

	client := newClient(t, server, 5*time.Second)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()

	_, err := client.Chat(ctx, ai.ChatRequest{Messages: []ai.Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected a timeout")
	}
	if !ai.IsKind(err, ai.KindTimeout) {
		t.Fatalf("kind = %q, want timeout (%v)", ai.KindOf(err), err)
	}
}

func TestChatRejectsAnEmptyChoicesArray(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[]}`))
	}))
	defer server.Close()

	client, err := ai.NewOpenAI(ai.OpenAIConfig{Kind: "custom", BaseURL: server.URL, APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	_, err = client.Chat(context.Background(), ai.ChatRequest{Messages: []ai.Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("an empty choices array must be an error, not an empty answer")
	}
	if !ai.IsKind(err, ai.KindProvider) {
		t.Fatalf("kind = %q, want provider", ai.KindOf(err))
	}
}

func TestNewOpenAIValidatesConfiguration(t *testing.T) {
	cases := []struct {
		name string
		cfg  ai.OpenAIConfig
	}{
		{"no base url", ai.OpenAIConfig{Kind: "custom", APIKey: "k", Model: "m"}},
		{"not a url", ai.OpenAIConfig{Kind: "custom", BaseURL: "api.example.com", APIKey: "k", Model: "m"}},
		{"no key", ai.OpenAIConfig{Kind: "custom", BaseURL: "https://example.com", Model: "m"}},
		{"no model", ai.OpenAIConfig{Kind: "custom", BaseURL: "https://example.com", APIKey: "k"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ai.NewOpenAI(tc.cfg); err == nil {
				t.Fatal("expected a configuration error")
			} else if !ai.IsKind(err, ai.KindNotConfigured) {
				t.Fatalf("kind = %q, want not_configured", ai.KindOf(err))
			}
		})
	}
}

func TestChatSendsAFitOSUserAgentAndTheSessionHeader(t *testing.T) {
	server := aitest.New()
	defer server.Close()
	server.Push(aitest.Reply{Content: "ok"})

	client, err := ai.NewOpenAI(ai.OpenAIConfig{
		Kind:          "opencode",
		BaseURL:       server.URL(),
		APIKey:        "sk-test",
		Model:         "mock-model",
		Timeout:       5 * time.Second,
		UserAgent:     "fitos/0.3.0 (+self-hosted)",
		SessionHeader: "x-opencode-session",
		ExtraHeaders: map[string]string{
			"x-custom-routing": "eu",
			// Must be ignored: a configuration cannot replace the credential.
			"Authorization": "Bearer attacker",
			"Content-Type":  "text/plain",
		},
	})
	if err != nil {
		t.Fatalf("client: %v", err)
	}

	_, err = client.Chat(context.Background(), ai.ChatRequest{
		Messages: []ai.Message{{Role: "user", Content: "hi"}},
		Session:  "conversation-123",
	})
	if err != nil {
		t.Fatalf("chat: %v", err)
	}

	headers := server.Requests()[0].Headers
	if got := headers.Get("User-Agent"); got != "fitos/0.3.0 (+self-hosted)" {
		t.Fatalf("User-Agent = %q, want the FitOS identity", got)
	}
	if got := headers.Get("x-opencode-session"); got != "conversation-123" {
		t.Fatalf("x-opencode-session = %q, want the conversation id", got)
	}
	if got := headers.Get("Authorization"); got != "Bearer sk-test" {
		t.Fatalf("Authorization = %q, a configured header replaced the credential", got)
	}
	if got := headers.Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := headers.Get("x-custom-routing"); got != "eu" {
		t.Fatalf("a configured extra header was dropped: %q", got)
	}
}

func TestSessionHeaderIsOmittedWhenThereIsNoSession(t *testing.T) {
	server := aitest.New()
	defer server.Close()
	server.Push(aitest.Reply{Content: "ok"})

	client, err := ai.NewOpenAI(ai.OpenAIConfig{
		Kind:          "opencode",
		BaseURL:       server.URL(),
		APIKey:        "k",
		Model:         "m",
		UserAgent:     "fitos/test",
		SessionHeader: "x-opencode-session",
	})
	if err != nil {
		t.Fatalf("client: %v", err)
	}

	if _, err := client.Chat(context.Background(), ai.ChatRequest{
		Messages: []ai.Message{{Role: "user", Content: "hi"}},
	}); err != nil {
		t.Fatalf("chat: %v", err)
	}

	headers := server.Requests()[0].Headers
	if got := headers.Get("x-opencode-session"); got != "" {
		t.Fatalf("x-opencode-session = %q, want it absent without a session", got)
	}
	if got := headers.Get("User-Agent"); got != "fitos/test" {
		t.Fatalf("User-Agent = %q", got)
	}
}

func TestCapabilitiesStartEmptyUntilProbed(t *testing.T) {
	server := aitest.New()
	defer server.Close()

	client := newClient(t, server, time.Second)
	caps := client.Capabilities()
	if caps.ToolCalling {
		t.Fatal("tool calling must not be assumed before a probe")
	}
	client.WithCapabilities(ai.Capabilities{ToolCalling: true})
	if !client.Capabilities().ToolCalling {
		t.Fatal("capabilities were not recorded")
	}
}

func TestErrorTruncationKeepsTheMessageShort(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(strings.Repeat("x", 4000)))
	}))
	defer server.Close()

	client, err := ai.NewOpenAI(ai.OpenAIConfig{Kind: "custom", BaseURL: server.URL, APIKey: "k", Model: "m"})
	if err != nil {
		t.Fatalf("client: %v", err)
	}
	_, err = client.Chat(context.Background(), ai.ChatRequest{Messages: []ai.Message{{Role: "user", Content: "hi"}}})
	if err == nil {
		t.Fatal("expected an error")
	}
	var providerErr *ai.Error
	if !errors.As(err, &providerErr) {
		t.Fatalf("error type = %T", err)
	}
	if len(providerErr.Message) > 200 {
		t.Fatalf("error message was not truncated: %d bytes", len(providerErr.Message))
	}
	if errors.Is(err, io.EOF) {
		t.Fatal("unreachable")
	}
}
