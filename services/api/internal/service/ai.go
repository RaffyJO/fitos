// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai"
	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/secretbox"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// AI error surface. Handlers map these onto problem documents.
var (
	// ErrAIDisabled means the operator has not enabled the AI layer.
	ErrAIDisabled = errors.New("service: AI is not enabled on this instance")
	// ErrAINotConfigured means this account has no provider yet.
	ErrAINotConfigured = errors.New("service: no AI provider is configured for this account")
	// ErrAIKeyRejected means the provider refused the stored key.
	ErrAIKeyRejected = errors.New("service: the AI provider rejected the API key")
	// ErrAIUnsupported means the configured model cannot call tools, which the
	// coach requires. It is never downgraded to a best-effort chat.
	ErrAIUnsupported = errors.New("service: the configured model cannot call tools")
	// ErrAIBudgetExceeded means today's token budget is spent.
	ErrAIBudgetExceeded = errors.New("service: the daily AI token budget is exhausted")
	// ErrAITimeout means the provider did not answer in time.
	ErrAITimeout = errors.New("service: the AI provider timed out")
	// ErrAIRateLimited means the provider asked us to slow down.
	ErrAIRateLimited = errors.New("service: the AI provider is rate limiting")
	// ErrAIUnavailable means a provider failure FitOS cannot classify further.
	ErrAIUnavailable = errors.New("service: the AI provider is unavailable")
	// ErrProposalDecided means a plan proposal was already approved or discarded.
	ErrProposalDecided = errors.New("service: this plan proposal was already decided")
)

const (
	aadAIKey = "ai.api_key"
	// maxMessageRunes bounds a chat message. Free text from an athlete is also a
	// prompt-injection vector, so it is capped and sent as data.
	maxMessageRunes = 4000
)

// AIService owns provider configuration, chat orchestration and reports.
type AIService struct {
	store   *store.Store
	cfg     *config.Config
	log     *slog.Logger
	keys    *secretbox.Keyring
	version string
}

// NewAIService wires the service. keys may be nil when AI is disabled.
func NewAIService(st *store.Store, cfg *config.Config, log *slog.Logger, keys *secretbox.Keyring, version string) *AIService {
	return &AIService{store: st, cfg: cfg, log: log, keys: keys, version: version}
}

// Enabled reports whether the operator enabled the AI layer.
func (a *AIService) Enabled() bool { return a.cfg.AIEnabled }

// ---------------------------------------------------------------- settings

// AIConfigInput is the writable provider configuration.
type AIConfigInput struct {
	Provider         string  `json:"provider"`
	BaseURL          string  `json:"base_url"`
	Model            string  `json:"model"`
	APIKey           string  `json:"api_key"`
	MaxOutputTokens  int     `json:"max_output_tokens"`
	RequestTimeoutMS int     `json:"request_timeout_ms"`
	Temperature      float64 `json:"temperature"`
}

// AIOverview is what the settings screen renders.
type AIOverview struct {
	Enabled            bool            `json:"enabled"`
	Configured         bool            `json:"configured"`
	Settings           *store.AISettings `json:"settings"`
	TokensUsedToday    int             `json:"tokens_used_today"`
	DailyTokenBudget   int             `json:"daily_token_budget"`
	Presets            []ai.Preset     `json:"presets"`
	RequiresToolCalling bool           `json:"requires_tool_calling"`
}

// Overview returns the account's provider state plus the presets to offer.
func (a *AIService) Overview(ctx context.Context, userID string) (AIOverview, error) {
	out := AIOverview{
		Enabled:             a.cfg.AIEnabled,
		Presets:             ai.Presets,
		DailyTokenBudget:    a.cfg.AIDailyTokenBudget,
		RequiresToolCalling: true,
	}
	if !a.cfg.AIEnabled {
		return out, nil
	}

	used, err := a.store.AITokensUsedToday(ctx, userID)
	if err != nil {
		return AIOverview{}, err
	}
	out.TokensUsedToday = used

	settings, err := a.store.GetAISettings(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return out, nil
	}
	if err != nil {
		return AIOverview{}, err
	}
	out.Configured = true
	out.Settings = &settings
	return out, nil
}

// Configure validates, seals and stores a provider configuration, then probes it
// so the stored capabilities are observed rather than assumed.
func (a *AIService) Configure(ctx context.Context, userID string, in AIConfigInput) (store.AISettings, error) {
	if !a.cfg.AIEnabled {
		return store.AISettings{}, ErrAIDisabled
	}
	if a.keys == nil {
		return store.AISettings{}, ErrAIDisabled
	}

	kind := strings.TrimSpace(strings.ToLower(in.Provider))
	if _, ok := ai.PresetFor(kind); !ok {
		return store.AISettings{}, validation("provider", "choose one of the supported providers")
	}

	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	if baseURL == "" {
		return store.AISettings{}, validation("base_url", "the API base URL is required")
	}
	if !strings.HasPrefix(baseURL, "https://") && !strings.HasPrefix(baseURL, "http://") {
		return store.AISettings{}, validation("base_url", "the base URL must start with https:// or http://")
	}
	if len(baseURL) > 300 {
		return store.AISettings{}, validation("base_url", "the base URL is too long")
	}

	model := strings.TrimSpace(in.Model)
	if model == "" {
		return store.AISettings{}, validation("model", "the model id is required")
	}
	if len(model) > 120 {
		return store.AISettings{}, validation("model", "the model id is too long")
	}

	maxTokens := in.MaxOutputTokens
	if maxTokens == 0 {
		maxTokens = a.cfg.AIMaxOutputTokens
	}
	if maxTokens < 64 || maxTokens > 8192 {
		return store.AISettings{}, validation("max_output_tokens", "must be between 64 and 8192")
	}

	timeoutMS := in.RequestTimeoutMS
	if timeoutMS == 0 {
		timeoutMS = int(a.cfg.AITimeout / time.Millisecond)
	}
	if timeoutMS < 1000 || timeoutMS > 120000 {
		return store.AISettings{}, validation("request_timeout_ms", "must be between 1000 and 120000")
	}

	temperature := in.Temperature
	if temperature < 0 || temperature > 2 {
		return store.AISettings{}, validation("temperature", "must be between 0 and 2")
	}

	// An empty key means "keep the stored one", so the form does not have to
	// resend a secret to change the model.
	var keyEnc []byte
	var last4 string
	if strings.TrimSpace(in.APIKey) != "" {
		key := strings.TrimSpace(in.APIKey)
		if len(key) > 4096 {
			return store.AISettings{}, validation("api_key", "the key is too long")
		}
		sealed, err := a.keys.Seal([]byte(key), secretbox.AAD(aadAIKey, userID, a.cfg.EncryptionKeyID))
		if err != nil {
			return store.AISettings{}, fmt.Errorf("service: seal ai key: %w", err)
		}
		keyEnc = sealed
		last4 = lastFour(key)
	} else {
		existing, err := a.store.GetAISettings(ctx, userID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) {
				return store.AISettings{}, validation("api_key", "the API key is required the first time")
			}
			return store.AISettings{}, err
		}
		keyEnc = existing.APIKeyEnc
		last4 = existing.KeyLast4
	}

	plainKey, err := a.keys.Open(keyEnc, secretbox.AAD(aadAIKey, userID, a.cfg.EncryptionKeyID))
	if err != nil {
		return store.AISettings{}, fmt.Errorf("service: open ai key: %w", err)
	}

	caps, probeErr := a.probe(ctx, userID, ai.OpenAIConfig{
		Kind:          kind,
		BaseURL:       baseURL,
		APIKey:        string(plainKey),
		Model:         model,
		Timeout:       time.Duration(timeoutMS) * time.Millisecond,
		UserAgent:     a.userAgent(),
		SessionHeader: sessionHeaderFor(kind, baseURL),
	})

	capJSON, _ := json.Marshal(caps)
	status := store.AIStatusOK
	var lastErr *string
	if probeErr != nil {
		status = store.AIStatusError
		message := probeErr.Error()
		lastErr = &message
		if ai.IsKind(probeErr, ai.KindAuth) {
			status = store.AIStatusNeedsKey
		}
	} else if !caps.ToolCalling {
		// Credentials work but the coach cannot run without tools.
		status = store.AIStatusError
		message := "the model answered but did not call the tool it was given, so it cannot read your records"
		lastErr = &message
	}
	now := time.Now().UTC()

	saved, err := a.store.SaveAISettings(ctx, store.AISettings{
		UserID:           userID,
		Provider:         kind,
		BaseURL:          baseURL,
		Model:            model,
		APIKeyEnc:        keyEnc,
		KeyID:            a.cfg.EncryptionKeyID,
		KeyLast4:         last4,
		MaxOutputTokens:  maxTokens,
		RequestTimeoutMS: timeoutMS,
		Temperature:      temperature,
		Capabilities:     capJSON,
		Status:           status,
		LastError:        lastErr,
		LastCheckedAt:    &now,
	})
	if err != nil {
		return store.AISettings{}, err
	}
	if probeErr != nil {
		// The configuration is stored even when the probe fails, so the athlete
		// can see what was rejected and fix it without retyping everything.
		a.log.Warn("ai provider probe failed", "provider", kind, "error", probeErr)
	}
	return saved, nil
}

// Recheck re-runs the capability probe against the stored configuration.
func (a *AIService) Recheck(ctx context.Context, userID string) (store.AISettings, error) {
	provider, settings, err := a.providerFor(ctx, userID)
	if err != nil {
		return store.AISettings{}, err
	}

	caps := provider.Capabilities()
	probeErr := error(nil)
	if fresh, err := a.probeWith(ctx, provider, settings); err != nil {
		probeErr = err
	} else {
		caps = fresh
	}

	capJSON, _ := json.Marshal(caps)
	status := store.AIStatusOK
	var lastErr *string
	if probeErr != nil {
		status = store.AIStatusError
		message := probeErr.Error()
		lastErr = &message
		if ai.IsKind(probeErr, ai.KindAuth) {
			status = store.AIStatusNeedsKey
		}
	} else if !caps.ToolCalling {
		status = store.AIStatusError
		message := "the model did not call the tool it was given"
		lastErr = &message
	}
	if err := a.store.UpdateAIProbe(ctx, userID, capJSON, status, lastErr); err != nil {
		return store.AISettings{}, err
	}
	return a.store.GetAISettings(ctx, userID)
}

// Disconnect removes the provider configuration and the stored key.
func (a *AIService) Disconnect(ctx context.Context, userID string) error {
	return a.store.DeleteAISettings(ctx, userID)
}

// probe asks the model to call one harmless tool. A model that answers in prose
// instead is recorded as not supporting tool calling.
func (a *AIService) probe(ctx context.Context, userID string, cfg ai.OpenAIConfig) (ai.Capabilities, error) {
	provider, err := ai.NewOpenAI(cfg)
	if err != nil {
		return ai.Capabilities{}, err
	}
	return a.probeWith(ctx, provider, store.AISettings{UserID: userID, MaxOutputTokens: 64})
}

func (a *AIService) probeWith(ctx context.Context, provider *ai.OpenAI, settings store.AISettings) (ai.Capabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, a.cfg.AITimeout)
	defer cancel()

	maxTokens := settings.MaxOutputTokens
	if maxTokens <= 0 || maxTokens > 128 {
		maxTokens = 64
	}

	res, err := provider.Chat(ctx, ai.ChatRequest{
		System: "You are a capability probe. Call the get_goals tool exactly once and do not answer in prose.",
		Messages: []ai.Message{{
			Role:    "user",
			Content: "Call get_goals now.",
		}},
		Tools:     []ai.ToolSpec{toolNamed("get_goals")},
		MaxTokens: maxTokens,
		// Some gateways refuse a request without a session id, so the probe
		// carries one too — the same way a real call would.
		Session: "probe-" + settings.UserID,
	})
	if err != nil {
		return ai.Capabilities{}, err
	}

	caps := ai.Capabilities{
		ToolCalling:      len(res.ToolCalls) > 0,
		StructuredOutput: false,
		Streaming:        false,
		MaxOutputTokens:  settings.MaxOutputTokens,
	}
	return caps, nil
}

func toolNamed(name string) ai.ToolSpec {
	for _, tool := range coachTools() {
		if tool.Name == name {
			return tool
		}
	}
	return ai.ToolSpec{Name: name, Description: "no-op"}
}

// providerFor builds a provider from stored settings, decrypting the key.
func (a *AIService) providerFor(ctx context.Context, userID string) (*ai.OpenAI, store.AISettings, error) {
	if !a.cfg.AIEnabled {
		return nil, store.AISettings{}, ErrAIDisabled
	}
	if a.keys == nil {
		return nil, store.AISettings{}, ErrAIDisabled
	}

	settings, err := a.store.GetAISettings(ctx, userID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, store.AISettings{}, ErrAINotConfigured
		}
		return nil, store.AISettings{}, err
	}

	key, err := a.keys.Open(settings.APIKeyEnc, secretbox.AAD(aadAIKey, userID, settings.KeyID))
	if err != nil {
		return nil, store.AISettings{}, fmt.Errorf("service: open ai key: %w", err)
	}

	timeout := time.Duration(settings.RequestTimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = a.cfg.AITimeout
	}

	provider, err := ai.NewOpenAI(ai.OpenAIConfig{
		Kind:    settings.Provider,
		BaseURL: settings.BaseURL,
		APIKey:  string(key),
		Model:   settings.Model,
		Timeout: timeout,
		// A generic HTTP-library agent is what some gateways deprioritise, so
		// FitOS identifies itself.
		UserAgent:     a.userAgent(),
		SessionHeader: sessionHeaderFor(settings.Provider, settings.BaseURL),
	})
	if err != nil {
		return nil, store.AISettings{}, err
	}

	var caps ai.Capabilities
	if len(settings.Capabilities) > 0 {
		_ = json.Unmarshal(settings.Capabilities, &caps)
	}
	return provider.WithCapabilities(caps), settings, nil
}

// mapProviderError turns a provider failure into the service error the handler
// understands, preserving retry hints in the log.
func (a *AIService) mapProviderError(err error) error {
	switch {
	case ai.IsKind(err, ai.KindAuth):
		return fmt.Errorf("%w: %v", ErrAIKeyRejected, err)
	case ai.IsKind(err, ai.KindRateLimited):
		return fmt.Errorf("%w: %v", ErrAIRateLimited, err)
	case ai.IsKind(err, ai.KindTimeout):
		return fmt.Errorf("%w: %v", ErrAITimeout, err)
	case ai.IsKind(err, ai.KindNotConfigured):
		return fmt.Errorf("%w: %v", ErrAINotConfigured, err)
	case ai.IsKind(err, ai.KindUnsupported):
		return fmt.Errorf("%w: %v", ErrAIUnsupported, err)
	default:
		return fmt.Errorf("%w: %v", ErrAIUnavailable, err)
	}
}

func lastFour(s string) string {
	runes := []rune(s)
	if len(runes) <= 4 {
		return string(runes)
	}
	return string(runes[len(runes)-4:])
}

// userAgent names FitOS to the provider. OpenCode Go's terms ask a client to
// identify itself rather than present a generic SDK agent.
func (a *AIService) userAgent() string {
	version := strings.TrimSpace(a.version)
	if version == "" || version == "dev" {
		return "fitos/1.0 (+self-hosted)"
	}
	return "fitos/" + version + " (+self-hosted)"
}

// sessionHeaderFor returns the header a provider wants a stable session id in.
//
// OpenCode documents x-opencode-session for routing and prompt caching. The
// host check covers an account configured as "custom" but still pointed at
// OpenCode, which is how the gateway was first reached in the field.
func sessionHeaderFor(kind, baseURL string) string {
	if preset, ok := ai.PresetFor(kind); ok && preset.SessionHeader != "" {
		return preset.SessionHeader
	}
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || parsed.Host == "" {
		return ""
	}
	host := strings.ToLower(parsed.Hostname())
	if host == "opencode.ai" || strings.HasSuffix(host, ".opencode.ai") {
		return "x-opencode-session"
	}
	return ""
}
