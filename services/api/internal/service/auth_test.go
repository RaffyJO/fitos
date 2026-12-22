// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"strings"
	"testing"
)

func TestValidatePassword(t *testing.T) {
	cases := []struct {
		name     string
		pw       string
		email    string
		display  string
		wantErr  string
	}{
		{name: "ok", pw: "correct-horse-battery", email: "a@b.co", display: "Sam"},
		{name: "too short", pw: "short", wantErr: "at least 12"},
		{name: "too long", pw: strings.Repeat("a", 257), wantErr: "at most 256"},
		{name: "equals email", pw: "person@example.com", email: "person@example.com", wantErr: "email address"},
		{name: "equals display name", pw: "samantha smith", display: "Samantha Smith", wantErr: "display name"},
		{name: "single repeated rune", pw: strings.Repeat("a", 12), wantErr: "repeat a single character"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidatePassword(tc.pw, tc.email, tc.display)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatalf("expected an error containing %q", tc.wantErr)
			}
			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("error = %q, want it to contain %q", err, tc.wantErr)
			}
		})
	}
}

func TestValidateRegistrationFields(t *testing.T) {
	err := validateRegistration(RegisterInput{
		Email:       "not-an-email",
		DisplayName: "",
		Password:    "short",
	})
	validation, ok := err.(*ValidationError)
	if !ok {
		t.Fatalf("expected *ValidationError, got %T", err)
	}
	for _, field := range []string{"email", "display_name", "password"} {
		if _, present := validation.Fields[field]; !present {
			t.Errorf("missing validation message for %q: %v", field, validation.Fields)
		}
	}

	if err := validateRegistration(RegisterInput{
		Email:       "person@example.com",
		DisplayName: "Sam",
		Password:    "correct-horse-battery",
	}); err != nil {
		t.Fatalf("valid input rejected: %v", err)
	}
}

func TestValidationErrorMessageIsReadable(t *testing.T) {
	validation := &ValidationError{Fields: map[string]string{"email": "required"}}
	if !strings.Contains(validation.Error(), "email") {
		t.Fatalf("error message must name the field: %s", validation.Error())
	}
}
