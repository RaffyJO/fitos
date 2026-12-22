// SPDX-License-Identifier: AGPL-3.0-or-later

// Package config loads and validates every setting the service needs.
// Loading fails fast: a process that boots with invalid configuration is a
// process that will fail at 3am instead.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// RegistrationMode controls who may create an account.
type RegistrationMode string

const (
	// RegistrationOpen lets anyone register.
	RegistrationOpen RegistrationMode = "open"
	// RegistrationInvite requires a single-use invite code (production default).
	RegistrationInvite RegistrationMode = "invite"
	// RegistrationClosed blocks self-service registration entirely.
	RegistrationClosed RegistrationMode = "closed"
)

// Config is the fully validated runtime configuration.
type Config struct {
	AppEnv      string
	HTTPAddr    string
	PublicURL   string
	DatabaseURL string

	SessionSecret []byte
	SessionTTL    time.Duration

	RegistrationMode RegistrationMode

	// Feature flags. AI remains unimplemented; Garmin is implemented but off by
	// default and gated on the terms review (docs/decisions.md D1, D4).
	GarminEnabled      bool
	GarminAllowMultiUser bool
	GarminBaseURL      string
	GarminTokenURL     string
	GarminSyncMinutes  int
	GarminMinInterval  time.Duration
	AIEnabled          bool

	// AI cost and failure control (docs/architecture.md §7.6). Every value is
	// validated in Load, so a service never sees a nonsensical budget.
	AIMaxOutputTokens  int
	AITimeout          time.Duration
	AITurnTimeout      time.Duration
	AIDailyTokenBudget int
	AIMaxToolRounds    int
	AIMaxToolCalls     int
	AIRateLimit        int

	// EncryptionKey is base64 of 32 bytes, used to seal Garmin credentials.
	EncryptionKey string
	EncryptionKeyID string

	LogLevel        slog.Level
	ShutdownTimeout time.Duration

	// AuthRateLimit is the number of authentication attempts allowed per IP
	// per minute.
	AuthRateLimit int

	// TrustedProxies lists CIDRs whose X-Forwarded-For may be believed. Empty
	// means "trust nothing", so ClientIP is the socket peer.
	TrustedProxies []string

	SecureCookies  bool
	CookieName     string
	CSRFCookieName string
}

// Getenv is the environment lookup used by Load, so tests can supply a map.
type Getenv func(string) string

// Load reads and validates configuration from getenv.
func Load(getenv Getenv) (*Config, error) {
	var problems []string

	cfg := &Config{
		AppEnv:          strings.TrimSpace(getenv("APP_ENV")),
		HTTPAddr:        strings.TrimSpace(getenv("HTTP_ADDR")),
		PublicURL:       strings.TrimRight(strings.TrimSpace(getenv("PUBLIC_URL")), "/"),
		DatabaseURL:     strings.TrimSpace(getenv("DATABASE_URL")),
		ShutdownTimeout: 15 * time.Second,
		AuthRateLimit:   10,
		SessionTTL:      30 * 24 * time.Hour,
	}

	if cfg.AppEnv == "" {
		cfg.AppEnv = "development"
	}
	switch cfg.AppEnv {
	case "development", "test", "production":
	default:
		problems = append(problems, fmt.Sprintf("APP_ENV must be development, test or production (got %q)", cfg.AppEnv))
	}

	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = ":8080"
	}

	if cfg.DatabaseURL == "" {
		problems = append(problems, "DATABASE_URL is required")
	} else if !strings.HasPrefix(cfg.DatabaseURL, "postgres://") && !strings.HasPrefix(cfg.DatabaseURL, "postgresql://") {
		problems = append(problems, "DATABASE_URL must be a postgres:// or postgresql:// URL")
	}

	secret := getenv("SESSION_SECRET")
	if len(secret) < 32 {
		problems = append(problems, "SESSION_SECRET is required and must be at least 32 bytes")
	}
	cfg.SessionSecret = []byte(secret)

	if raw := getenv("SESSION_TTL"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			problems = append(problems, fmt.Sprintf("SESSION_TTL must be a positive duration (got %q)", raw))
		} else {
			cfg.SessionTTL = d
		}
	}

	if raw := getenv("AUTH_RATE_LIMIT"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			problems = append(problems, fmt.Sprintf("AUTH_RATE_LIMIT must be a positive integer (got %q)", raw))
		} else {
			cfg.AuthRateLimit = n
		}
	}

	for _, part := range strings.Split(getenv("TRUSTED_PROXIES"), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(part); err != nil {
			problems = append(problems, fmt.Sprintf("TRUSTED_PROXIES entry %q is not a CIDR block", part))
			continue
		}
		cfg.TrustedProxies = append(cfg.TrustedProxies, part)
	}

	if raw := getenv("SHUTDOWN_TIMEOUT"); raw != "" {
		d, err := time.ParseDuration(raw)
		if err != nil || d <= 0 {
			problems = append(problems, fmt.Sprintf("SHUTDOWN_TIMEOUT must be a positive duration (got %q)", raw))
		} else {
			cfg.ShutdownTimeout = d
		}
	}

	switch strings.ToLower(getenv("LOG_LEVEL")) {
	case "":
		cfg.LogLevel = slog.LevelInfo
	case "debug":
		cfg.LogLevel = slog.LevelDebug
	case "info":
		cfg.LogLevel = slog.LevelInfo
	case "warn":
		cfg.LogLevel = slog.LevelWarn
	case "error":
		cfg.LogLevel = slog.LevelError
	default:
		problems = append(problems, "LOG_LEVEL must be debug, info, warn or error")
	}

	if cfg.PublicURL == "" {
		if cfg.AppEnv == "production" {
			problems = append(problems, "PUBLIC_URL is required in production")
		} else {
			cfg.PublicURL = "http://localhost:5173"
		}
	}
	if cfg.PublicURL != "" {
		u, err := url.Parse(cfg.PublicURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			problems = append(problems, fmt.Sprintf("PUBLIC_URL must be an absolute http(s) URL (got %q)", cfg.PublicURL))
		} else if cfg.AppEnv == "production" && u.Scheme != "https" {
			problems = append(problems, "PUBLIC_URL must use https in production (session cookies are Secure)")
		}
	}

	mode := RegistrationMode(strings.ToLower(strings.TrimSpace(getenv("REGISTRATION_MODE"))))
	if mode == "" {
		if cfg.AppEnv == "production" {
			mode = RegistrationInvite
		} else {
			mode = RegistrationOpen
		}
	}
	switch mode {
	case RegistrationOpen, RegistrationInvite, RegistrationClosed:
	default:
		problems = append(problems, fmt.Sprintf("REGISTRATION_MODE must be open, invite or closed (got %q)", mode))
	}
	if cfg.AppEnv == "production" && mode == RegistrationOpen && !parseBool(getenv("ALLOW_OPEN_REGISTRATION")) {
		problems = append(problems, "REGISTRATION_MODE=open is refused in production; set ALLOW_OPEN_REGISTRATION=true to override")
	}
	cfg.RegistrationMode = mode

	cfg.GarminEnabled = parseBool(getenv("GARMIN_ENABLED"))
	cfg.GarminAllowMultiUser = parseBool(getenv("GARMIN_ALLOW_MULTI_USER"))
	cfg.GarminBaseURL = strings.TrimRight(strings.TrimSpace(getenv("GARMIN_BASE_URL")), "/")
	cfg.GarminTokenURL = strings.TrimSpace(getenv("GARMIN_TOKEN_URL"))
	// Both overrides exist for testing against a local stub. A common mistake is
	// pasting the API key into one of them, which would only surface a day later
	// when the token expires — so it is rejected at startup instead.
	for name, value := range map[string]string{
		"GARMIN_BASE_URL":  cfg.GarminBaseURL,
		"GARMIN_TOKEN_URL": cfg.GarminTokenURL,
	} {
		if value == "" {
			continue
		}
		parsed, err := url.Parse(value)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
			problems = append(problems, fmt.Sprintf(
				"%s must be an absolute http(s) URL, not a key or a path (got %d characters)",
				name, len(value)))
		}
	}
	cfg.GarminSyncMinutes = 30
	if raw := getenv("GARMIN_SYNC_MINUTES"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 5 || n > 1440 {
			problems = append(problems, fmt.Sprintf("GARMIN_SYNC_MINUTES must be between 5 and 1440 (got %q)", raw))
		} else {
			cfg.GarminSyncMinutes = n
		}
	}

	// Garmin publishes no rate limit, so FitOS paces itself. The interval is
	// configurable because it is our invention, not Garmin's contract.
	cfg.GarminMinInterval = 250 * time.Millisecond
	if raw := getenv("GARMIN_MIN_INTERVAL_MS"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 0 || n > 10000 {
			problems = append(problems, fmt.Sprintf("GARMIN_MIN_INTERVAL_MS must be between 0 and 10000 (got %q)", raw))
		} else {
			cfg.GarminMinInterval = time.Duration(n) * time.Millisecond
		}
	}

	cfg.EncryptionKey = strings.TrimSpace(getenv("ENCRYPTION_KEY"))
	cfg.EncryptionKeyID = strings.TrimSpace(getenv("ENCRYPTION_KEY_ID"))
	if cfg.EncryptionKeyID == "" {
		cfg.EncryptionKeyID = "v1"
	}
	if cfg.GarminEnabled {
		if cfg.EncryptionKey == "" {
			problems = append(problems, "ENCRYPTION_KEY is required when GARMIN_ENABLED=true (base64 of 32 bytes)")
		} else if raw, err := base64.StdEncoding.DecodeString(cfg.EncryptionKey); err != nil || len(raw) != 32 {
			problems = append(problems, "ENCRYPTION_KEY must be base64 of exactly 32 bytes")
		}
	}

	cfg.AIEnabled = parseBool(getenv("AI_ENABLED"))
	if cfg.AIEnabled {
		// AI needs the same envelope encryption as Garmin: provider keys are
		// stored per account and must never be readable from a database copy.
		if cfg.EncryptionKey == "" {
			problems = append(problems, "ENCRYPTION_KEY is required when AI_ENABLED=true (base64 of 32 bytes)")
		}

		cfg.AIMaxOutputTokens = 1024
		if raw := getenv("AI_MAX_OUTPUT_TOKENS"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 64 || n > 8192 {
				problems = append(problems, fmt.Sprintf("AI_MAX_OUTPUT_TOKENS must be 64..8192 (got %q)", raw))
			} else {
				cfg.AIMaxOutputTokens = n
			}
		}

		cfg.AITimeout = 20 * time.Second
		if raw := getenv("AI_REQUEST_TIMEOUT"); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil || d < time.Second || d > 2*time.Minute {
				problems = append(problems, fmt.Sprintf("AI_REQUEST_TIMEOUT must be 1s..2m (got %q)", raw))
			} else {
				cfg.AITimeout = d
			}
		}

		cfg.AITurnTimeout = 5 * time.Minute
		if raw := getenv("AI_TURN_TIMEOUT"); raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil || d < cfg.AITimeout || d > 30*time.Minute {
				problems = append(problems, fmt.Sprintf("AI_TURN_TIMEOUT must be between AI_REQUEST_TIMEOUT and 30m (got %q)", raw))
			} else {
				cfg.AITurnTimeout = d
			}
		}

		// 0 means no cap. The daily budget protects a shared instance from a
		// runaway bill; on a personal instance the owner normally wants none.
		cfg.AIDailyTokenBudget = 0
		if raw := getenv("AI_DAILY_TOKEN_BUDGET"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 0 || n > 100000000 {
				problems = append(problems, fmt.Sprintf("AI_DAILY_TOKEN_BUDGET must be 0 (unlimited) or a positive number (got %q)", raw))
			} else {
				cfg.AIDailyTokenBudget = n
			}
		}

		// These two are runaway guards, not budgets: a model that loops without
		// progress must not spin forever. The defaults are far above what a normal
		// turn needs (a plan review is ~7 calls), so hitting them means a bug.
		cfg.AIMaxToolRounds = 24
		if raw := getenv("AI_MAX_TOOL_ROUNDS"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 100 {
				problems = append(problems, fmt.Sprintf("AI_MAX_TOOL_ROUNDS must be 1..100 (got %q)", raw))
			} else {
				cfg.AIMaxToolRounds = n
			}
		}

		cfg.AIMaxToolCalls = 60
		if raw := getenv("AI_MAX_TOOL_CALLS"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 500 {
				problems = append(problems, fmt.Sprintf("AI_MAX_TOOL_CALLS must be 1..500 (got %q)", raw))
			} else {
				cfg.AIMaxToolCalls = n
			}
		}

		cfg.AIRateLimit = 12
		if raw := getenv("AI_RATE_LIMIT"); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 600 {
				problems = append(problems, fmt.Sprintf("AI_RATE_LIMIT must be 1..600 per minute (got %q)", raw))
			} else {
				cfg.AIRateLimit = n
			}
		}
	}

	https := strings.HasPrefix(cfg.PublicURL, "https://")
	cfg.SecureCookies = https || cfg.AppEnv == "production"
	if https {
		cfg.CookieName = "__Host-fitos_session"
		cfg.CSRFCookieName = "__Host-fitos_csrf"
	} else {
		cfg.CookieName = "fitos_session"
		cfg.CSRFCookieName = "fitos_csrf"
	}

	if len(problems) > 0 {
		return nil, errors.New("invalid configuration:\n  - " + strings.Join(problems, "\n  - "))
	}
	return cfg, nil
}

func parseBool(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// IsProduction reports whether hardening checks apply.
func (c *Config) IsProduction() bool { return c.AppEnv == "production" }
