// SPDX-License-Identifier: AGPL-3.0-or-later

// Package ai is the provider boundary. Domain logic never imports a vendor SDK;
// it speaks this interface, and capability differences are declared rather than
// assumed (docs/architecture.md §7.7, docs/decisions.md D3).
package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// Capabilities describes what a configured provider/model can actually do. The
// values are observed by a probe, never inferred from a vendor name.
type Capabilities struct {
	ToolCalling      bool `json:"tool_calling"`
	StructuredOutput bool `json:"structured_output"`
	Streaming        bool `json:"streaming"`
	MaxContextTokens int  `json:"max_context_tokens,omitempty"`
	MaxOutputTokens  int  `json:"max_output_tokens,omitempty"`
}

// Message is one turn sent to the provider.
type Message struct {
	// Role is system, user, assistant or tool.
	Role    string
	Content string
	// ToolCalls is set on an assistant message that requested tools.
	ToolCalls []ToolCall
	// ToolCallID is set on a tool message and matches the request it answers.
	ToolCallID string
	// Name is the tool name on a tool message.
	Name string
}

// ToolCall is a tool invocation requested by the model. Arguments is the raw
// JSON string the model produced and is validated before use.
type ToolCall struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// ToolSpec is a tool declaration in JSON Schema, as sent to the provider.
type ToolSpec struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

// ChatRequest is one provider call. System is sent as the first system message.
type ChatRequest struct {
	System      string
	Messages    []Message
	Tools       []ToolSpec
	MaxTokens   int
	Temperature float64
	// Session is a stable identifier for this conversation. Adapters that are
	// configured with a SessionHeader send it there; OpenCode's Go plan uses
	// x-opencode-session for routing and prompt caching.
	Session string
}

// Usage is the token accounting the provider reported, if any.
type Usage struct {
	PromptTokens     int
	CompletionTokens int
}

// ChatResponse is one provider reply. A reply with ToolCalls and no Content asks
// the caller to run those tools and call again.
type ChatResponse struct {
	Content   string
	ToolCalls []ToolCall
	Usage     Usage
	Model     string
}

// Provider is the whole vendor surface FitOS needs.
type Provider interface {
	// Name is the configured provider kind, e.g. "openrouter".
	Name() string
	// Capabilities reports what the last probe observed.
	Capabilities() Capabilities
	// Chat performs one non-streaming completion.
	Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
}

// ErrorKind classifies a provider failure so callers can decide between retry,
// re-keying, and a plain apology.
type ErrorKind string

const (
	// KindTimeout means the provider did not answer inside the deadline.
	KindTimeout ErrorKind = "timeout"
	// KindRateLimited means the provider asked us to slow down.
	KindRateLimited ErrorKind = "rate_limited"
	// KindAuth means the key was rejected.
	KindAuth ErrorKind = "auth"
	// KindProvider means the provider returned an unusable response.
	KindProvider ErrorKind = "provider_error"
	// KindUnsupported means the model cannot do what the feature requires.
	KindUnsupported ErrorKind = "unsupported"
	// KindNotConfigured means the athlete has not configured a provider.
	KindNotConfigured ErrorKind = "not_configured"
)

// Error is the only error type this package returns.
type Error struct {
	Kind       ErrorKind
	Status     int
	RetryAfter time.Duration
	Message    string
	Err        error
}

func (e *Error) Error() string {
	if e.Status != 0 {
		return fmt.Sprintf("ai: %s: %s (status %d)", e.Kind, e.Message, e.Status)
	}
	return fmt.Sprintf("ai: %s: %s", e.Kind, e.Message)
}

func (e *Error) Unwrap() error { return e.Err }

// KindOf reports the error kind, defaulting to KindProvider.
func KindOf(err error) ErrorKind {
	var target *Error
	if errors.As(err, &target) {
		return target.Kind
	}
	return KindProvider
}

// IsKind reports whether err is a classified provider error of that kind.
func IsKind(err error, kind ErrorKind) bool {
	var target *Error
	return errors.As(err, &target) && target.Kind == kind
}

func permanent(kind ErrorKind, status int, msg string) *Error {
	return &Error{Kind: kind, Status: status, Message: msg}
}

func temporary(msg string, err error) *Error {
	return &Error{Kind: KindProvider, Message: msg, Err: err}
}

// Preset is a starting point a provider can be configured from. Base URLs are
// each vendor's published OpenAI-compatibility surface; every field stays
// editable because a compatibility layer is not a contract FitOS can enforce.
type Preset struct {
	Kind         string `json:"kind"`
	Label        string `json:"label"`
	BaseURL      string `json:"base_url"`
	ExampleModel string `json:"example_model"`
	DocsHint     string `json:"docs_hint"`
	// SessionHeader, when set, is the header this provider wants a stable
	// per-conversation id in. Only set it where the provider documents it.
	SessionHeader string `json:"session_header,omitempty"`
}

// Presets lists the provider kinds the UI offers. Order is the UI order.
var Presets = []Preset{
	{
		Kind:         "openai",
		Label:        "OpenAI",
		BaseURL:      "https://api.openai.com/v1",
		ExampleModel: "gpt-4o-mini",
		DocsHint:     "Platform API key. The coach needs a model that supports tool calling.",
	},
	{
		Kind:         "anthropic",
		Label:        "Anthropic (OpenAI-compatible)",
		BaseURL:      "https://api.anthropic.com/v1",
		ExampleModel: "claude-3-5-haiku-latest",
		DocsHint:     "Anthropic's OpenAI SDK compatibility layer; not every parameter maps one-to-one.",
	},
	{
		Kind:         "google",
		Label:        "Google Gemini (OpenAI-compatible)",
		BaseURL:      "https://generativelanguage.googleapis.com/v1beta/openai",
		ExampleModel: "gemini-2.0-flash",
		DocsHint:     "Gemini's OpenAI compatibility layer; some fields are ignored.",
	},
	{
		Kind:         "openrouter",
		Label:        "OpenRouter",
		BaseURL:      "https://openrouter.ai/api/v1",
		ExampleModel: "openai/gpt-4o-mini",
		DocsHint:     "Model ids are namespaced, e.g. vendor/model. Pick one that supports tools.",
	},
	{
		Kind:          "opencode",
		Label:         "OpenCode",
		BaseURL:       "https://opencode.ai/zen/go/v1",
		ExampleModel:  "",
		DocsHint:      "OpenCode's OpenAI-compatible gateway (the Go plan uses /zen/go/v1). FitOS sends the required x-opencode-session header.",
		SessionHeader: "x-opencode-session",
	},
	{
		Kind:         "custom",
		Label:        "Custom OpenAI-compatible endpoint",
		BaseURL:      "",
		ExampleModel: "",
		DocsHint:     "Any server exposing POST {base_url}/chat/completions, including local vLLM or Ollama.",
	},
}

// PresetFor returns the preset for a provider kind.
func PresetFor(kind string) (Preset, bool) {
	for _, preset := range Presets {
		if preset.Kind == kind {
			return preset, true
		}
	}
	return Preset{}, false
}
