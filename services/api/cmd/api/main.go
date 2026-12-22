// SPDX-License-Identifier: AGPL-3.0-or-later

// Command api serves the FitOS HTTP API. It is the only process that listens on
// a socket; the worker (a later phase) shares the same module and database.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // IANA zones for user settings in a scratch/distroless image

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/secretbox"
	"github.com/fitos-app/fitos/services/api/internal/httpapi"
	"github.com/fitos-app/fitos/services/api/internal/migrate"
	"github.com/fitos-app/fitos/services/api/internal/platform/logging"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
	"github.com/fitos-app/fitos/services/api/migrations"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load(os.Getenv)
	if err != nil {
		return err
	}

	log := logging.New(os.Stdout, cfg.LogLevel)
	log.Info("starting fitos api",
		"env", cfg.AppEnv,
		"addr", cfg.HTTPAddr,
		"public_url", cfg.PublicURL,
		"registration_mode", string(cfg.RegistrationMode),
	)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	switch subcommand() {
	case "migrate":
		res, err := migrate.Up(ctx, st.Pool(), migrations.FS, log)
		if err != nil {
			return err
		}
		log.Info("migrations complete",
			"applied", res.Applied, "skipped", len(res.Skipped))
		return nil
	case "version":
		fmt.Println(httpapi.Version)
		return nil
	case "healthcheck":
		// Distroless images have no shell or curl, so the binary probes itself.
		return selfHealthcheck(cfg)
	case "":
		// fall through to serving
	default:
		return fmt.Errorf("unknown command %q (supported: migrate, version, healthcheck)", subcommand())
	}

	// Serving implies migrating: a container that starts against an old schema
	// is worse than one that refuses to start.
	if _, err := migrate.Up(ctx, st.Pool(), migrations.FS, log); err != nil {
		return err
	}

	auth := service.NewAuth(st, cfg, log)

	var keys *secretbox.Keyring
	if cfg.GarminEnabled || cfg.AIEnabled {
		keys, err = secretbox.LoadKeyring(cfg.EncryptionKey, cfg.EncryptionKeyID)
		if err != nil {
			return fmt.Errorf("api: %w", err)
		}
	}
	garminService := service.NewGarminService(st, cfg, log, keys)
	aiService := service.NewAIService(st, cfg, log, keys, httpapi.Version)

	router, err := httpapi.NewRouter(cfg, log, st, auth, garminService, aiService)
	if err != nil {
		return err
	}

	// A chat turn can legitimately take minutes: the model may run several tool
	// rounds before it answers, and the turn has its own deadline. The server's
	// write deadline has to outlast that, or a slow provider looks like a gateway
	// timeout at 30 s and the answer is lost after the work was done.
	writeTimeout := 60 * time.Second
	if cfg.AIEnabled {
		writeTimeout = cfg.AITurnTimeout + 30*time.Second
	}

	srv := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      writeTimeout,
		IdleTimeout:       60 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()
	log.Info("listening", "addr", cfg.HTTPAddr)

	janitor := startJanitor(ctx, st, log)

	select {
	case <-ctx.Done():
		log.Info("shutdown requested")
	case err := <-errCh:
		janitor.stop()
		return fmt.Errorf("http server: %w", err)
	}
	janitor.stop()

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("graceful shutdown: %w", err)
	}
	log.Info("stopped")
	return nil
}

func subcommand() string {
	if len(os.Args) < 2 {
		return ""
	}
	return os.Args[1]
}

// selfHealthcheck calls the local /healthz endpoint. It exists so a container
// orchestrator can healthcheck a distroless image without a shell.
func selfHealthcheck(cfg *config.Config) error {
	host := cfg.HTTPAddr
	if strings.HasPrefix(host, ":") {
		host = "127.0.0.1" + host
	}

	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get("http://" + host + "/healthz")
	if err != nil {
		return fmt.Errorf("healthcheck: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("healthcheck: status %d", resp.StatusCode)
	}
	return nil
}

// janitor periodically deletes session rows that can no longer authenticate.
// It is deliberately tiny: no scheduler dependency, no extra process.
type janitorHandle struct{ cancel context.CancelFunc }

func (j janitorHandle) stop() { j.cancel() }

func startJanitor(ctx context.Context, st *store.Store, log *slog.Logger) janitorHandle {
	ctx, cancel := context.WithCancel(ctx)
	go func() {
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				n, err := st.DeleteExpiredSessions(ctx)
				if err != nil {
					log.Error("session janitor failed", "error", err)
					continue
				}
				if n > 0 {
					log.Info("session janitor removed records", "count", n)
				}
			}
		}
	}()
	return janitorHandle{cancel: cancel}
}
