// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"testing"
	"time"
)

func TestRateLimiterAllowsUpToLimit(t *testing.T) {
	l := NewRateLimiter(3)
	now := time.Now()
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if ok, _ := l.Allow("k"); !ok {
			t.Fatalf("attempt %d must be allowed", i+1)
		}
	}
	ok, retry := l.Allow("k")
	if ok {
		t.Fatal("fourth attempt must be blocked")
	}
	if retry <= 0 {
		t.Fatalf("retry-after = %v, want a positive duration", retry)
	}
}

func TestRateLimiterResetsAfterWindow(t *testing.T) {
	l := NewRateLimiter(1)
	now := time.Now()
	l.now = func() time.Time { return now }

	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("first attempt must be allowed")
	}
	if ok, _ := l.Allow("k"); ok {
		t.Fatal("second attempt within the window must be blocked")
	}

	now = now.Add(61 * time.Second)
	if ok, _ := l.Allow("k"); !ok {
		t.Fatal("attempt after the window must be allowed")
	}
}

func TestRateLimiterIsKeyedIndependently(t *testing.T) {
	l := NewRateLimiter(1)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("a must be allowed")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("a must now be blocked")
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("b must be unaffected by a")
	}
}

func TestOriginOf(t *testing.T) {
	cases := map[string]string{
		"https://fitos.example.com":     "https://fitos.example.com",
		"https://fitos.example.com/app": "https://fitos.example.com",
		"http://localhost:5173":         "http://localhost:5173",
	}
	for in, want := range cases {
		if got := originOf(in); got != want {
			t.Errorf("originOf(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestIsUnsafeMethod(t *testing.T) {
	for _, m := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		if !isUnsafeMethod(m) {
			t.Errorf("%s must be treated as unsafe", m)
		}
	}
	for _, m := range []string{"GET", "HEAD", "OPTIONS"} {
		if isUnsafeMethod(m) {
			t.Errorf("%s must be treated as safe", m)
		}
	}
}
