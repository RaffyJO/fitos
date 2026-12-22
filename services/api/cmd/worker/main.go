// SPDX-License-Identifier: AGPL-3.0-or-later

// Command worker runs background jobs: Garmin synchronisation today, reports and
// AI work in later phases. It shares the API's schema and store.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/secretbox"
	"github.com/fitos-app/fitos/services/api/internal/migrate"
	"github.com/fitos-app/fitos/services/api/internal/platform/logging"
	"github.com/fitos-app/fitos/services/api/internal/service"
	"github.com/fitos-app/fitos/services/api/internal/store"
	"github.com/fitos-app/fitos/services/api/migrations"
)

// Job kinds this build understands.
const (
	jobGarminSync     = "garmin.sync"
	jobGarminBackfill = "garmin.backfill"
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
	log.Info("starting fitos worker", "env", cfg.AppEnv, "garmin_enabled", cfg.GarminEnabled)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer st.Close()

	if _, err := migrate.Up(ctx, st.Pool(), migrations.FS, log); err != nil {
		return err
	}

	var keys *secretbox.Keyring
	if cfg.GarminEnabled {
		keys, err = secretbox.LoadKeyring(cfg.EncryptionKey, cfg.EncryptionKeyID)
		if err != nil {
			return fmt.Errorf("worker: %w", err)
		}
	}
	garminService := service.NewGarminService(st, cfg, log, keys)

	workerID := hostname() + "-" + strconv.Itoa(os.Getpid())
	log = log.With("worker_id", workerID)

	// A previous worker may have died holding a job.
	if n, err := st.RequeueStaleJobs(ctx, 15*time.Minute); err != nil {
		log.Error("cannot requeue stale jobs", "error", err)
	} else if n > 0 {
		log.Info("requeued stale jobs", "count", n)
	}

	go schedule(ctx, st, cfg, log)

	poll := time.NewTimer(0)
	defer poll.Stop()

	for {
		select {
		case <-ctx.Done():
			log.Info("worker stopping")
			return nil
		case <-poll.C:
		}

		job, err := st.ClaimJob(ctx, workerID)
		if err != nil {
			log.Error("cannot claim job", "error", err)
			poll.Reset(5 * time.Second)
			continue
		}
		if job == nil {
			poll.Reset(2 * time.Second)
			continue
		}

		started := time.Now()
		err = dispatch(ctx, garminService, job)
		if err != nil {
			log.Error("job failed", "kind", job.Kind, "attempt", job.Attempts, "error", err)
			if failErr := st.FailJob(ctx, job.ID, err.Error(), retryDelay(job.Attempts)); failErr != nil {
				log.Error("cannot record job failure", "error", failErr)
			}
		} else {
			log.Info("job finished",
				"kind", job.Kind,
				"attempt", job.Attempts,
				"duration_ms", time.Since(started).Milliseconds())
			if err := st.CompleteJob(ctx, job.ID); err != nil {
				log.Error("cannot complete job", "error", err)
			}
		}

		poll.Reset(250 * time.Millisecond)
	}
}

// dispatch routes a job. Unknown kinds fail loudly rather than being dropped.
func dispatch(ctx context.Context, garminService *service.GarminService, job *store.Job) error {
	connectionID, _ := job.Payload["connection_id"].(string)
	if connectionID == "" {
		return errors.New("job has no connection_id")
	}

	switch job.Kind {
	case jobGarminSync:
		return garminService.Sync(ctx, connectionID, "incremental", 0)
	case jobGarminBackfill:
		days := 90
		switch v := job.Payload["days"].(type) {
		case float64:
			days = int(v)
		case int:
			days = v
		case string:
			if parsed, err := strconv.Atoi(v); err == nil {
				days = parsed
			}
		}
		return garminService.Sync(ctx, connectionID, "backfill", days)
	default:
		return fmt.Errorf("unknown job kind %q", job.Kind)
	}
}

// schedule enqueues incremental syncs for connections that are due.
func schedule(ctx context.Context, st *store.Store, cfg *config.Config, log *slog.Logger) {
	if !cfg.GarminEnabled {
		return
	}
	interval := time.Duration(cfg.GarminSyncMinutes) * time.Minute
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}

		due, err := st.ConnectionsDueForSync(ctx, interval)
		if err != nil {
			log.Error("cannot list connections due for sync", "error", err)
			continue
		}
		for _, conn := range due {
			if _, err := st.EnqueueJob(ctx, jobGarminSync, map[string]any{
				"connection_id": conn.ID,
				"user_id":       conn.UserID,
				"kind":          "incremental",
			}, time.Now(), "user_id"); err != nil {
				log.Error("cannot enqueue scheduled sync", "connection_id", conn.ID, "error", err)
			}
		}
		if len(due) > 0 {
			log.Info("scheduled garmin syncs", "count", len(due))
		}
	}
}

func retryDelay(attempts int) time.Duration {
	switch {
	case attempts <= 1:
		return 30 * time.Second
	case attempts == 2:
		return 2 * time.Minute
	default:
		return 10 * time.Minute
	}
}

func hostname() string {
	name, err := os.Hostname()
	if err != nil || name == "" {
		return "worker"
	}
	return name
}
