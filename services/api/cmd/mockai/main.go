// SPDX-License-Identifier: AGPL-3.0-or-later

// Command mockai serves an OpenAI-compatible endpoint for local development, so
// the coach can be exercised without a paid provider account.
//
//	go run ./cmd/mockai -addr :9099
//
// Then configure the provider in Settings with base URL
// http://host.docker.internal:9099/v1 (Docker Desktop) or http://localhost:9099/v1
// when the API runs on the host. It answers by calling one allowlisted tool and
// quoting the deterministic result; it is a test double, not a model.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/ai/aitest"
)

func main() {
	addr := flag.String("addr", ":9099", "address to listen on")
	flag.Parse()

	server := &http.Server{
		Addr:              *addr,
		Handler:           aitest.NewHandler(true),
		ReadHeaderTimeout: 10 * time.Second,
	}

	log.Printf("mock OpenAI-compatible provider on http://localhost%s/v1 (base URL for FitOS)", *addr)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("mockai: %v", err)
	}
}
