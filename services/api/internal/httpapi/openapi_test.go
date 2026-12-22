// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi

import (
	"io"
	"log/slog"
	"os"
	"sort"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// TestRouterMatchesOpenAPISpec fails when a route exists in code but not in the
// contract, or the contract promises a route that no longer exists. Drift
// between the spec and the handlers is the most common integration bug in a
// two-language project, so it is a build failure rather than a review note.
func TestRouterMatchesOpenAPISpec(t *testing.T) {
	cfg := &config.Config{
		AppEnv:         "test",
		PublicURL:      "http://localhost:5173",
		SessionSecret:  []byte("0123456789abcdef0123456789abcdef"),
		CookieName:     "fitos_session",
		CSRFCookieName: "fitos_csrf",
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	// A zero-value store is enough: NewRouter only stores the dependency, and no
	// handler runs during route enumeration.
	router, err := NewRouter(cfg, log, &store.Store{}, nil,
		service.NewGarminService(&store.Store{}, cfg, log, nil),
		service.NewAIService(&store.Store{}, cfg, log, nil, Version))
	if err != nil {
		t.Fatalf("build router: %v", err)
	}

	codeRoutes := map[string]bool{}
	for _, route := range router.Routes() {
		if route.Method == "HEAD" {
			continue
		}
		codeRoutes[route.Method+" "+normalizePath(route.Path)] = true
	}

	raw, err := os.ReadFile("../../openapi.yaml")
	if err != nil {
		t.Fatalf("read spec: %v", err)
	}
	var spec struct {
		Paths map[string]map[string]any `yaml:"paths"`
	}
	if err := yaml.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse spec: %v", err)
	}

	specRoutes := map[string]bool{}
	for path, operations := range spec.Paths {
		for method := range operations {
			switch method {
			case "get", "post", "put", "patch", "delete":
				specRoutes[strings.ToUpper(method)+" "+path] = true
			}
		}
	}

	var onlyCode, onlySpec []string
	for route := range codeRoutes {
		if !specRoutes[route] {
			onlyCode = append(onlyCode, route)
		}
	}
	for route := range specRoutes {
		if !codeRoutes[route] {
			onlySpec = append(onlySpec, route)
		}
	}
	sort.Strings(onlyCode)
	sort.Strings(onlySpec)

	for _, route := range onlyCode {
		t.Errorf("route implemented but missing from openapi.yaml: %s", route)
	}
	for _, route := range onlySpec {
		t.Errorf("route documented but not implemented: %s", route)
	}
	if len(codeRoutes) == 0 {
		t.Fatal("no routes were enumerated")
	}
}

// normalizePath converts Gin's ":param" syntax to OpenAPI's "{param}".
func normalizePath(p string) string {
	parts := strings.Split(p, "/")
	for i, part := range parts {
		if strings.HasPrefix(part, ":") {
			parts[i] = "{" + strings.TrimPrefix(part, ":") + "}"
		}
	}
	return strings.Join(parts, "/")
}
