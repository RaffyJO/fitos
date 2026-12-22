// SPDX-License-Identifier: AGPL-3.0-or-later

package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// OpenAIConfig configures the OpenAI-compatible adapter.
type OpenAIConfig struct {
	// Kind is the stored provider kind, used for logging and capability records.
	Kind string
	// BaseURL is the API root, e.g. https://api.openai.com/v1.
	BaseURL string
	APIKey  string
	Model   string
	// Timeout bounds one HTTP call. The caller's context usually bounds it sooner.
	Timeout time.Duration
	// HTTPClient is optional; a client with a timeout is created when nil.
	HTTPClient *http.Client
	// UserAgent identifies this client. Some gateways reject or deprioritise a
	// generic SDK/HTTP-library agent, so FitOS names itself.
	UserAgent string
	// SessionHeader, when set, carries ChatRequest.Session on every request.
	SessionHeader string
	// ExtraHeaders are added after the standard ones. Protected headers
	// (Authorization, Content-Type, Host, …) are ignored so a configuration
	// cannot replace the credential it was meant to accompany.
	ExtraHeaders map[string]string
}

// OpenAI is the adapter for every provider that speaks POST /chat/completions.
type OpenAI struct {
	cfg        OpenAIConfig
	http       *http.Client
	caps       Capabilities
	endpoint   string
	maxPayload int64
}

const maxResponseBytes = 1 << 20

// NewOpenAI validates the configuration and builds the adapter.
func NewOpenAI(cfg OpenAIConfig) (*OpenAI, error) {
	base := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if base == "" {
		return nil, permanent(KindNotConfigured, 0, "no API base URL is configured")
	}
	parsed, err := url.Parse(base)
	if err != nil || (parsed.Scheme != "https" && parsed.Scheme != "http") || parsed.Host == "" {
		return nil, permanent(KindNotConfigured, 0, "the API base URL must be an http(s) URL")
	}
	if strings.TrimSpace(cfg.APIKey) == "" {
		return nil, permanent(KindNotConfigured, 0, "no API key is configured")
	}
	if strings.TrimSpace(cfg.Model) == "" {
		return nil, permanent(KindNotConfigured, 0, "no model is configured")
	}

	client := cfg.HTTPClient
	if client == nil {
		timeout := cfg.Timeout
		if timeout <= 0 {
			timeout = 20 * time.Second
		}
		client = &http.Client{Timeout: timeout}
	}

	return &OpenAI{
		cfg:      cfg,
		http:     client,
		endpoint: base + "/chat/completions",
		// Capabilities start empty: a model is only credited with tool calling
		// once a probe observes it.
		caps:       Capabilities{Streaming: false, StructuredOutput: false},
		maxPayload: maxResponseBytes,
	}, nil
}

// Name implements Provider.
func (o *OpenAI) Name() string { return o.cfg.Kind }

// Capabilities implements Provider.
func (o *OpenAI) Capabilities() Capabilities { return o.caps }

// WithCapabilities records the result of a probe.
func (o *OpenAI) WithCapabilities(caps Capabilities) *OpenAI {
	o.caps = caps
	return o
}

// Endpoint is the resolved completion URL, logged without the key.
func (o *OpenAI) Endpoint() string { return o.endpoint }

// ---------------------------------------------------------------- wire types

type wireMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
}

type wireToolCall struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Function struct {
		Name      string `json:"name"`
		Arguments string `json:"arguments"`
	} `json:"function"`
}

type wireTool struct {
	Type     string `json:"type"`
	Function struct {
		Name        string          `json:"name"`
		Description string          `json:"description"`
		Parameters  json.RawMessage `json:"parameters"`
	} `json:"function"`
}

type wireRequest struct {
	Model       string        `json:"model"`
	Messages    []wireMessage `json:"messages"`
	Tools       []wireTool    `json:"tools,omitempty"`
	ToolChoice  string        `json:"tool_choice,omitempty"`
	MaxTokens   int           `json:"max_tokens,omitempty"`
	Temperature float64       `json:"temperature,omitempty"`
	Stream      bool          `json:"stream"`
}

type wireResponse struct {
	Model   string `json:"model"`
	Choices []struct {
		Message struct {
			Content   *string        `json:"content"`
			ToolCalls []wireToolCall `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
	} `json:"usage"`
	Error *struct {
		Message string          `json:"message"`
		Type    string          `json:"type"`
		Code    json.RawMessage `json:"code"`
	} `json:"error"`
}

// Chat implements Provider.
func (o *OpenAI) Chat(ctx context.Context, req ChatRequest) (ChatResponse, error) {
	body, err := json.Marshal(o.wireRequest(req))
	if err != nil {
		return ChatResponse{}, temporary("could not encode the request", err)
	}

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, o.endpoint, bytes.NewReader(body))
	if err != nil {
		return ChatResponse{}, temporary("could not build the request", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")
	httpReq.Header.Set("Authorization", "Bearer "+o.cfg.APIKey)
	// Some gateways (OpenRouter) use these to attribute traffic; harmless and
	// ignored elsewhere.
	httpReq.Header.Set("X-Title", "FitOS")
	httpReq.Header.Set("HTTP-Referer", "https://fitos.local")
	o.applyHeaders(httpReq, req.Session)

	res, err := o.http.Do(httpReq)
	if err != nil {
		if isTimeout(err) || errors.Is(err, context.DeadlineExceeded) {
			return ChatResponse{}, &Error{Kind: KindTimeout, Message: "the AI provider did not answer in time", Err: err}
		}
		if errors.Is(err, context.Canceled) {
			return ChatResponse{}, &Error{Kind: KindTimeout, Message: "the request was cancelled", Err: err}
		}
		return ChatResponse{}, temporary("could not reach the AI provider", err)
	}
	defer func() { _ = res.Body.Close() }()

	raw, err := io.ReadAll(io.LimitReader(res.Body, o.maxPayload))
	if err != nil {
		if isTimeout(err) {
			return ChatResponse{}, &Error{Kind: KindTimeout, Message: "the AI provider response timed out", Err: err}
		}
		return ChatResponse{}, temporary("could not read the AI provider response", err)
	}

	if res.StatusCode < 200 || res.StatusCode > 299 {
		return ChatResponse{}, classifyStatus(res.StatusCode, res.Header, raw)
	}

	var parsed wireResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return ChatResponse{}, temporary("the AI provider returned a body that is not JSON", err)
	}
	if parsed.Error != nil && parsed.Error.Message != "" {
		return ChatResponse{}, permanent(KindProvider, res.StatusCode, "the AI provider reported an error: "+truncate(parsed.Error.Message, 200))
	}
	if len(parsed.Choices) == 0 {
		// An empty choices array is what some gateways return instead of a status
		// code when a model is unavailable. It is not retryable as-is.
		return ChatResponse{}, permanent(KindProvider, res.StatusCode, "the AI provider returned no completion")
	}

	choice := parsed.Choices[0]
	out := ChatResponse{
		Usage: Usage{
			PromptTokens:     parsed.Usage.PromptTokens,
			CompletionTokens: parsed.Usage.CompletionTokens,
		},
		Model: parsed.Model,
	}
	if out.Model == "" {
		out.Model = o.cfg.Model
	}
	if choice.Message.Content != nil {
		out.Content = strings.TrimSpace(*choice.Message.Content)
	}
	for _, call := range choice.Message.ToolCalls {
		name := call.Function.Name
		if call.Function.Arguments == "" {
			call.Function.Arguments = "{}"
		}
		out.ToolCalls = append(out.ToolCalls, ToolCall{
			ID:        firstNonEmpty(call.ID, newCallID(len(out.ToolCalls))),
			Name:      name,
			Arguments: call.Function.Arguments,
		})
	}
	return out, nil
}

// applyHeaders sets the client identity, the provider's session header and any
// configured extras. Protected headers are never overridden.
func (o *OpenAI) applyHeaders(req *http.Request, session string) {
	agent := strings.TrimSpace(o.cfg.UserAgent)
	if agent == "" {
		agent = "fitos/1.0 (+self-hosted)"
	}
	req.Header.Set("User-Agent", agent)

	if header := strings.TrimSpace(o.cfg.SessionHeader); header != "" && safeHeaderName(header) {
		if id := strings.TrimSpace(session); id != "" {
			req.Header.Set(header, id)
		}
	}

	for name, value := range o.cfg.ExtraHeaders {
		if !safeHeaderName(name) || protectedHeader(name) {
			continue
		}
		req.Header.Set(name, value)
	}
}

// safeHeaderName rejects anything that is not a plain token, so a configuration
// cannot smuggle a newline into the request.
func safeHeaderName(name string) bool {
	if name == "" || len(name) > 64 {
		return false
	}
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
		default:
			return false
		}
	}
	return true
}

// protectedHeader lists the headers a configuration must not replace.
func protectedHeader(name string) bool {
	switch strings.ToLower(name) {
	case "authorization", "content-type", "content-length", "host", "cookie",
		"set-cookie", "connection", "transfer-encoding", "accept-encoding":
		return true
	}
	return false
}

func (o *OpenAI) wireRequest(req ChatRequest) wireRequest {
	out := wireRequest{
		Model:       o.cfg.Model,
		MaxTokens:   req.MaxTokens,
		Temperature: req.Temperature,
		Stream:      false,
	}

	if strings.TrimSpace(req.System) != "" {
		out.Messages = append(out.Messages, wireMessage{Role: "system", Content: req.System})
	}
	for _, m := range req.Messages {
		msg := wireMessage{
			Role:       m.Role,
			Content:    m.Content,
			ToolCallID: m.ToolCallID,
			Name:       m.Name,
		}
		for _, call := range m.ToolCalls {
			wire := wireToolCall{ID: call.ID, Type: "function"}
			wire.Function.Name = call.Name
			wire.Function.Arguments = call.Arguments
			msg.ToolCalls = append(msg.ToolCalls, wire)
		}
		out.Messages = append(out.Messages, msg)
	}

	for _, tool := range req.Tools {
		wire := wireTool{Type: "function"}
		wire.Function.Name = tool.Name
		wire.Function.Description = tool.Description
		wire.Function.Parameters = tool.Parameters
		out.Tools = append(out.Tools, wire)
	}
	if len(out.Tools) > 0 {
		out.ToolChoice = "auto"
	}
	return out
}

func classifyStatus(status int, header http.Header, body []byte) error {
	detail := providerMessage(body)

	switch {
	case status == http.StatusTooManyRequests:
		return &Error{
			Kind:       KindRateLimited,
			Status:     status,
			RetryAfter: retryAfter(header),
			Message:    firstNonEmpty(detail, "the AI provider is rate limiting"),
		}
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return permanent(KindAuth, status, firstNonEmpty(detail, "the AI provider rejected the API key"))
	case status == http.StatusRequestTimeout, status == http.StatusGatewayTimeout:
		return &Error{Kind: KindTimeout, Status: status, Message: firstNonEmpty(detail, "the AI provider timed out")}
	case status == http.StatusNotFound:
		return permanent(KindProvider, status, firstNonEmpty(detail, "the model or endpoint was not found"))
	case status >= 500:
		return &Error{Kind: KindProvider, Status: status, Message: firstNonEmpty(detail, "the AI provider is unavailable")}
	default:
		return permanent(KindProvider, status, firstNonEmpty(detail, "the AI provider refused the request"))
	}
}

// providerMessage pulls a human-readable message out of a provider error body
// without assuming one vendor's envelope.
func providerMessage(body []byte) string {
	var envelope struct {
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(body, &envelope); err == nil {
		if envelope.Error != nil && envelope.Error.Message != "" {
			return truncate(envelope.Error.Message, 200)
		}
		if envelope.Message != "" {
			return truncate(envelope.Message, 200)
		}
	}
	trimmed := strings.TrimSpace(string(body))
	if trimmed == "" {
		return ""
	}
	return truncate(trimmed, 120)
}

func retryAfter(header http.Header) time.Duration {
	raw := strings.TrimSpace(header.Get("Retry-After"))
	if raw == "" {
		return 0
	}
	if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		if d := time.Until(when); d > 0 {
			return d
		}
	}
	return 0
}

func isTimeout(err error) bool {
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var netErr interface{ Timeout() bool }
	if errors.As(err, &netErr) {
		return netErr.Timeout()
	}
	return false
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func newCallID(index int) string {
	return fmt.Sprintf("call_%d_%d", time.Now().UnixNano(), index)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
