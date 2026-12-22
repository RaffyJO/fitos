// SPDX-License-Identifier: AGPL-3.0-or-later

package logging

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

func TestSensitiveAttributesAreRedacted(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelDebug)

	log.Info("login attempt",
		"password", "hunter2",
		"api_key", "gk_live_123",
		"authorization", "Bearer abc",
		"cookie", "fitos_session=xyz",
		"invite_code", "deadbeef",
		"email", "person@example.com",
		"user_id", "0f0f",
	)

	out := buf.String()
	for _, leaked := range []string{"hunter2", "gk_live_123", "Bearer abc", "fitos_session=xyz", "deadbeef"} {
		if strings.Contains(out, leaked) {
			t.Errorf("log output leaked %q:\n%s", leaked, out)
		}
	}
	if strings.Count(out, Redacted) < 5 {
		t.Errorf("expected at least 5 redactions, got %d:\n%s", strings.Count(out, Redacted), out)
	}

	// Non-sensitive fields must survive, or the log is useless.
	if !strings.Contains(out, "person@example.com") {
		t.Error("non-sensitive fields must not be redacted")
	}
	if !strings.Contains(out, "0f0f") {
		t.Error("user_id must not be redacted")
	}
}

func TestOutputIsJSON(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelInfo)
	log.Info("hello", "n", 1)

	var decoded map[string]any
	if err := json.Unmarshal(buf.Bytes(), &decoded); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, buf.String())
	}
	if decoded["msg"] != "hello" {
		t.Errorf("msg = %v", decoded["msg"])
	}
}

func TestLevelFiltering(t *testing.T) {
	var buf bytes.Buffer
	log := New(&buf, slog.LevelWarn)
	log.Info("should be dropped")
	if buf.Len() != 0 {
		t.Fatalf("expected no output, got %s", buf.String())
	}
	log.Warn("should appear")
	if buf.Len() == 0 {
		t.Fatal("expected warn output")
	}
}
