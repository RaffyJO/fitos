// SPDX-License-Identifier: AGPL-3.0-or-later

package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) Getenv {
	return func(k string) string { return m[k] }
}

func validEnv() map[string]string {
	return map[string]string{
		"DATABASE_URL":   "postgres://fitos:pw@localhost:5432/fitos",
		"SESSION_SECRET": strings.Repeat("s", 32),
		"PUBLIC_URL":     "http://localhost:5173",
	}
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := Load(env(validEnv()))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.AppEnv != "development" {
		t.Errorf("AppEnv = %q, want development", cfg.AppEnv)
	}
	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.RegistrationMode != RegistrationOpen {
		t.Errorf("RegistrationMode = %q, want open in development", cfg.RegistrationMode)
	}
	if cfg.SessionTTL != 30*24*time.Hour {
		t.Errorf("SessionTTL = %v", cfg.SessionTTL)
	}
	if cfg.SecureCookies {
		t.Error("SecureCookies must be false over plain http")
	}
	if cfg.CookieName != "fitos_session" {
		t.Errorf("CookieName = %q", cfg.CookieName)
	}
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
	m := validEnv()
	delete(m, "DATABASE_URL")
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "DATABASE_URL") {
		t.Fatalf("expected DATABASE_URL error, got %v", err)
	}
}

func TestLoadRejectsShortSessionSecret(t *testing.T) {
	m := validEnv()
	m["SESSION_SECRET"] = "short"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "SESSION_SECRET") {
		t.Fatalf("expected SESSION_SECRET error, got %v", err)
	}
}

func TestLoadProductionDefaults(t *testing.T) {
	m := validEnv()
	m["APP_ENV"] = "production"
	m["PUBLIC_URL"] = "https://fitos.example.com"

	cfg, err := Load(env(m))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.RegistrationMode != RegistrationInvite {
		t.Errorf("production must default to invite registration, got %q", cfg.RegistrationMode)
	}
	if !cfg.SecureCookies {
		t.Error("production must use Secure cookies")
	}
	if cfg.CookieName != "__Host-fitos_session" {
		t.Errorf("production cookie name = %q", cfg.CookieName)
	}
}

func TestLoadProductionRequiresHTTPS(t *testing.T) {
	m := validEnv()
	m["APP_ENV"] = "production"
	m["PUBLIC_URL"] = "http://fitos.example.com"
	_, err := Load(env(m))
	if err == nil || !strings.Contains(err.Error(), "https") {
		t.Fatalf("expected https requirement, got %v", err)
	}
}

func TestLoadRefusesOpenRegistrationInProduction(t *testing.T) {
	m := validEnv()
	m["APP_ENV"] = "production"
	m["PUBLIC_URL"] = "https://fitos.example.com"
	m["REGISTRATION_MODE"] = "open"

	// Fail fast rather than silently downgrading: an operator who asked for
	// open registration must know it did not take effect.
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "ALLOW_OPEN_REGISTRATION") {
		t.Fatalf("expected an explicit override error, got %v", err)
	}

	m["ALLOW_OPEN_REGISTRATION"] = "true"
	cfg, err := Load(env(m))
	if err != nil {
		t.Fatalf("unexpected error with override: %v", err)
	}
	if cfg.RegistrationMode != RegistrationOpen {
		t.Errorf("explicit override must be honoured, got %q", cfg.RegistrationMode)
	}
}

func TestLoadRejectsEnabledUnimplementedFeaturesInProduction(t *testing.T) {
	m := validEnv()
	m["APP_ENV"] = "production"
	m["PUBLIC_URL"] = "https://fitos.example.com"
	m["GARMIN_ENABLED"] = "true"

	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "GARMIN_ENABLED") {
		t.Fatalf("expected GARMIN_ENABLED error, got %v", err)
	}
}

func TestLoadParsesTrustedProxies(t *testing.T) {
	m := validEnv()
	m["TRUSTED_PROXIES"] = "10.0.0.0/8, 192.168.0.0/16"

	cfg, err := Load(env(m))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(cfg.TrustedProxies) != 2 {
		t.Fatalf("TrustedProxies = %v", cfg.TrustedProxies)
	}

	m["TRUSTED_PROXIES"] = "not-a-cidr"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "TRUSTED_PROXIES") {
		t.Fatalf("expected TRUSTED_PROXIES error, got %v", err)
	}
}

func TestLoadRejectsAnAPIKeyPastedIntoAGarminURL(t *testing.T) {
	// The mistake this guards: a key placed in GARMIN_TOKEN_URL would only fail
	// when the cached token expires, a day later, with a confusing error.
	m := validEnv()
	m["GARMIN_BASE_URL"] = "GCDC_0123456789abcdef"

	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "GARMIN_BASE_URL") {
		t.Fatalf("expected a GARMIN_BASE_URL error, got %v", err)
	}

	delete(m, "GARMIN_BASE_URL")
	m["GARMIN_TOKEN_URL"] = "GCDC_0123456789abcdef"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "GARMIN_TOKEN_URL") {
		t.Fatalf("expected a GARMIN_TOKEN_URL error, got %v", err)
	}
}

func TestLoadAcceptsAGarminStubURL(t *testing.T) {
	m := validEnv()
	m["GARMIN_BASE_URL"] = "http://localhost:9099"
	m["GARMIN_TOKEN_URL"] = "http://localhost:9099/personalapitoken-service/personal-api/personal-api-key/token"

	if _, err := Load(env(m)); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestLoadRequiresAnEncryptionKeyWhenGarminIsEnabled(t *testing.T) {
	m := validEnv()
	m["GARMIN_ENABLED"] = "true"

	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "ENCRYPTION_KEY") {
		t.Fatalf("expected an ENCRYPTION_KEY error, got %v", err)
	}

	m["ENCRYPTION_KEY"] = strings.Repeat("A", 43) + "="
	if _, err := Load(env(m)); err != nil {
		t.Fatalf("a valid 32-byte key must be accepted: %v", err)
	}

	m["ENCRYPTION_KEY"] = "too-short"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "ENCRYPTION_KEY") {
		t.Fatalf("expected an ENCRYPTION_KEY error, got %v", err)
	}
}
func TestLoadRejectsBadRegistrationMode(t *testing.T) {
	m := validEnv()
	m["REGISTRATION_MODE"] = "everyone"
	if _, err := Load(env(m)); err == nil || !strings.Contains(err.Error(), "REGISTRATION_MODE") {
		t.Fatalf("expected REGISTRATION_MODE error, got %v", err)
	}
}
