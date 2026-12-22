// SPDX-License-Identifier: AGPL-3.0-or-later

package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/fitos-app/fitos/services/api/internal/config"
	"github.com/fitos-app/fitos/services/api/internal/crypto/secretbox"
	"github.com/fitos-app/fitos/services/api/internal/garmin"
	"github.com/fitos-app/fitos/services/api/internal/platform/ids"
	"github.com/fitos-app/fitos/services/api/internal/store"
)

// Errors the HTTP layer maps to specific responses.
var (
	ErrGarminDisabled    = errors.New("service: garmin integration is disabled")
	ErrGarminMultiUser   = errors.New("service: garmin is limited to the instance owner")
	ErrGarminKeyRejected = errors.New("service: garmin rejected the api key")
	ErrGarminUnavailable = errors.New("service: garmin is temporarily unavailable")
)

const (
	aadAPIKey      = "garmin.api_key"
	aadAccessToken = "garmin.access_token"

	// overlapWindow re-reads a few days that were already synced: Garmin can
	// update an activity after it appears, and an idempotent upsert makes the
	// extra read free of risk.
	overlapWindow = 3 * 24 * time.Hour

	// firstRunLookback bounds the very first incremental sync.
	firstRunLookback = 30 * 24 * time.Hour

	// maxIncrementalHealthDays bounds one incremental run.
	maxIncrementalHealthDays = 31

	// maxDetailsPerRun bounds activity-detail calls, which cost more requests.
	maxDetailsPerRun = 10
)

// GarminService owns the connection lifecycle and the sync orchestration.
type GarminService struct {
	store *store.Store
	cfg   *config.Config
	log   *slog.Logger
	keys  *secretbox.Keyring
	now   func() time.Time
}

// NewGarminService wires the service. keys may be nil when the feature is off.
func NewGarminService(st *store.Store, cfg *config.Config, log *slog.Logger, keys *secretbox.Keyring) *GarminService {
	return &GarminService{store: st, cfg: cfg, log: log, keys: keys, now: time.Now}
}

// Enabled reports whether the feature is switched on.
func (g *GarminService) Enabled() bool { return g.cfg.GarminEnabled && g.keys != nil }

// Allow reports whether this account may connect. Garmin's Personal API is
// intended for an individual's own data, so multi-account use is an explicit
// opt-in (docs/decisions.md D1).
func (g *GarminService) Allow(u store.User) error {
	if !g.Enabled() {
		return ErrGarminDisabled
	}
	if !u.IsOwner() && !g.cfg.GarminAllowMultiUser {
		return ErrGarminMultiUser
	}
	return nil
}

// Connect validates the key with a real token exchange, then stores it
// encrypted. An unverified key is never persisted.
func (g *GarminService) Connect(ctx context.Context, user store.User, apiKey string) (store.GarminConnection, error) {
	if err := g.Allow(user); err != nil {
		return store.GarminConnection{}, err
	}
	apiKey = strings.TrimSpace(apiKey)
	if apiKey == "" {
		return store.GarminConnection{}, &ValidationError{Fields: map[string]string{"api_key": "required"}}
	}
	if len(apiKey) < 8 || len(apiKey) > 512 {
		return store.GarminConnection{}, &ValidationError{Fields: map[string]string{"api_key": "does not look like a personal API key"}}
	}

	client, err := g.clientFor(apiKey, "", nil, user.ID)
	if err != nil {
		return store.GarminConnection{}, err
	}

	tok, err := client.Token(ctx)
	if err != nil {
		switch {
		case garmin.IsAuth(err):
			return store.GarminConnection{}, ErrGarminKeyRejected
		case garmin.IsKind(err, garmin.KindRateLimited):
			return store.GarminConnection{}, ErrGarminUnavailable
		default:
			g.log.Warn("garmin key validation failed", "error", err)
			return store.GarminConnection{}, ErrGarminUnavailable
		}
	}

	keyEnc, err := g.keys.Seal([]byte(apiKey), secretbox.AAD(aadAPIKey, user.ID, g.cfg.EncryptionKeyID))
	if err != nil {
		return store.GarminConnection{}, fmt.Errorf("service: seal api key: %w", err)
	}
	tokenEnc, err := g.keys.Seal([]byte(tok.Value), secretbox.AAD(aadAccessToken, user.ID, g.cfg.EncryptionKeyID))
	if err != nil {
		return store.GarminConnection{}, fmt.Errorf("service: seal token: %w", err)
	}

	conn, err := g.store.SaveConnection(ctx, user.ID, ids.New(), keyEnc, g.cfg.EncryptionKeyID, last4(apiKey))
	if err != nil {
		return store.GarminConnection{}, err
	}
	if err := g.store.SaveToken(ctx, conn.ID, tokenEnc, tok.ExpiresAt); err != nil {
		return store.GarminConnection{}, err
	}
	conn.TokenExpiresAt = &tok.ExpiresAt

	g.audit(ctx, user.ID, "garmin.connected", conn.ID)
	return conn, nil
}

// Connection returns the active connection for an account.
func (g *GarminService) Connection(ctx context.Context, userID string) (*store.GarminConnection, error) {
	conn, err := g.store.GetConnection(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &conn, nil
}

// Disconnect deletes the connection and everything derived from it.
func (g *GarminService) Disconnect(ctx context.Context, userID string) error {
	if err := g.store.DeleteConnection(ctx, userID); err != nil {
		return err
	}
	g.audit(ctx, userID, "garmin.disconnected", userID)
	return nil
}

// EnqueueSync asks the worker to run an incremental sync.
func (g *GarminService) EnqueueSync(ctx context.Context, userID string) (string, error) {
	conn, err := g.store.GetConnection(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return "", store.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	return g.store.EnqueueJob(ctx, "garmin.sync", map[string]any{
		"connection_id": conn.ID,
		"user_id":       userID,
		"kind":          "incremental",
	}, g.now(), "user_id")
}

// EnqueueBackfill asks the worker to re-read a bounded window.
func (g *GarminService) EnqueueBackfill(ctx context.Context, userID string, days int) (string, error) {
	conn, err := g.store.GetConnection(ctx, userID)
	if errors.Is(err, store.ErrNotFound) {
		return "", store.ErrNotFound
	}
	if err != nil {
		return "", err
	}
	if days < 1 || days > 365 {
		return "", &ValidationError{Fields: map[string]string{"days": "must be between 1 and 365"}}
	}
	return g.store.EnqueueJob(ctx, "garmin.backfill", map[string]any{
		"connection_id": conn.ID,
		"user_id":       userID,
		"kind":          "backfill",
		"days":          days,
	}, g.now(), "user_id")
}

// Runs lists recent sync attempts for the UI.
func (g *GarminService) Runs(ctx context.Context, userID string, limit int) ([]store.SyncRun, error) {
	return g.store.ListSyncRuns(ctx, userID, limit)
}

// Sync executes one run. It is called by the worker and never by a request
// handler, so a slow Garmin cannot hold an HTTP connection open.
func (g *GarminService) Sync(ctx context.Context, connectionID, kind string, days int) error {
	conn, err := g.store.GetConnectionByID(ctx, connectionID)
	if errors.Is(err, store.ErrNotFound) {
		return nil // disconnected while queued: nothing to do
	}
	if err != nil {
		return err
	}
	if conn.Status == "needs_rekey" {
		return nil // waiting on the athlete; a scheduler must not keep trying
	}

	runID, err := g.store.StartRun(ctx, conn.ID, conn.UserID, kind)
	if errors.Is(err, store.ErrSyncRunning) {
		g.log.Info("garmin sync already running", "connection_id", conn.ID)
		return nil
	}
	if err != nil {
		return err
	}

	stats := &syncStats{}
	failures := []string{}
	var fatalCode, fatalDetail string
	transient := false

	finish := func() {
		status := store.RunSucceeded
		switch {
		case fatalCode != "":
			status = store.RunFailed
		case len(failures) > 0:
			status = store.RunPartial
		}
		var code, detail *string
		if fatalCode != "" {
			code, detail = &fatalCode, &fatalDetail
		}
		payload := map[string]any{
			"activities":       stats.Activities,
			"activity_details": stats.ActivityDetails,
			"daily":            stats.Daily,
			"days_failed":      stats.DaysFailed,
			"sleep":            stats.Sleep,
			"hrv":              stats.HRV,
			"weight":           stats.Weight,
			"skipped":          stats.Skipped,
			"failed_resources": failures,
		}
		if err := g.store.FinishRun(context.WithoutCancel(ctx), runID, status, payload, code, detail); err != nil {
			g.log.Error("cannot finish garmin run", "error", err)
		}
	}

	client, err := g.clientForConnection(ctx, conn)
	if err != nil {
		fatalCode, fatalDetail = "connection_unreadable", "the stored credential could not be decrypted"
		finish()
		return err
	}

	today := g.now().UTC()
	from, healthFrom := g.window(conn, kind, days, today)

	// Activities first: they are the primary value of the integration.
	updatedActivities := false
	if err := g.syncActivities(ctx, client, conn, from, today, stats); err != nil {
		fatal, wasTransient := g.handleFailure(ctx, conn, err, &fatalCode, &fatalDetail, &failures, "activities")
		transient = transient || wasTransient
		if fatal {
			finish()
			return err
		}
	} else {
		updatedActivities = true
	}

	if err := g.syncDetails(ctx, client, conn, stats); err != nil {
		fatal, wasTransient := g.handleFailure(ctx, conn, err, &fatalCode, &fatalDetail, &failures, "activity_details")
		transient = transient || wasTransient
		if fatal {
			finish()
			return err
		}
	}

	healthThrough, healthErr := g.syncHealth(ctx, client, conn, healthFrom, today, stats)
	if healthErr != nil {
		fatal, wasTransient := g.handleFailure(ctx, conn, healthErr, &fatalCode, &fatalDetail, &failures, "health")
		transient = transient || wasTransient
		if fatal {
			finish()
			return healthErr
		}
	}

	// Checkpoints advance only for resources that succeeded, so a partial run
	// resumes from the right place instead of skipping the failed days.
	var activitiesAt *time.Time
	if updatedActivities {
		at := today
		activitiesAt = &at
	}
	if err := g.store.MarkSynced(context.WithoutCancel(ctx), conn.ID, g.now().UTC(), activitiesAt, healthThrough); err != nil {
		g.log.Error("cannot advance garmin checkpoint", "error", err)
	}

	// Only a run that reached the end may clear a previous error state.
	if fatalCode == "" {
		if err := g.store.SetConnectionStatus(context.WithoutCancel(ctx), conn.ID, "connected", nil); err != nil {
			g.log.Error("cannot mark connection healthy", "error", err)
		}
	}

	finish()
	g.audit(ctx, conn.UserID, "garmin.sync", runID)

	// A transient failure (Garmin 5xx, rate limit, network) should be retried by
	// the queue with backoff instead of waiting for the next scheduled sync. A
	// shape we cannot parse is not retried: the identical request would fail the
	// identical way.
	if transient && fatalCode == "" {
		return fmt.Errorf("service: garmin sync partially failed with a temporary error")
	}
	return nil
}

// window decides what to read.
func (g *GarminService) window(conn store.GarminConnection, kind string, days int, today time.Time) (from, healthFrom time.Time) {
	start := today.AddDate(0, 0, -maxIncrementalHealthDays+1)

	if kind == "backfill" && days > 0 {
		return startOfDayUTC(today.AddDate(0, 0, -days+1)), startOfDayUTC(today.AddDate(0, 0, -days+1))
	}

	if conn.ActivitiesSyncedAt != nil {
		from = conn.ActivitiesSyncedAt.Add(-overlapWindow)
	} else {
		from = today.Add(-firstRunLookback)
	}
	if conn.HealthSyncedThrough != nil {
		healthFrom = conn.HealthSyncedThrough.AddDate(0, 0, -1)
	} else {
		healthFrom = start
	}
	if healthFrom.Before(start) {
		healthFrom = start
	}
	return from, healthFrom
}

func (g *GarminService) syncActivities(ctx context.Context, client *garmin.Client, conn store.GarminConnection, from, to time.Time, stats *syncStats) error {
	items, err := client.Activities(ctx, from, to)
	if err != nil {
		return err
	}

	records := make([]garmin.ActivityRecord, 0, len(items))
	loc := g.userLocation(ctx, conn.UserID)
	for _, item := range items {
		// The local date is derived in the athlete's zone: an activity that
		// starts at 23:50 belongs to that day, even though the instant is the
		// next day in UTC. This is the same policy analytics applies.
		rec, skips := garmin.NormalizeActivity(item, loc)
		stats.Skipped += len(skips)
		if len(skips) > 0 {
			continue
		}
		records = append(records, rec)
	}

	written, err := g.store.UpsertActivities(ctx, conn.UserID, records)
	if err != nil {
		return err
	}
	stats.Activities += written
	return nil
}

func (g *GarminService) syncDetails(ctx context.Context, client *garmin.Client, conn store.GarminConnection, stats *syncStats) error {
	ids, err := g.store.ActivitiesNeedingDetail(ctx, conn.UserID, maxDetailsPerRun)
	if err != nil {
		return err
	}
	for _, id := range ids {
		detail, err := client.ActivityDetail(ctx, id)
		if err != nil {
			return err
		}
		laps := garmin.NormalizeLaps(detail)
		manufacturer := detail.MetadataDTO.Manufacturer.Ptr()
		if err := g.store.SaveActivityDetail(ctx, conn.UserID, detail, laps, manufacturer); err != nil {
			return err
		}
		stats.ActivityDetails++
	}
	return nil
}

// syncHealth reads daily metrics, sleep, HRV and weight.
//
// The four resources are independent on purpose: a payload FitOS cannot read for
// one day must not cost the athlete their sleep, HRV and weight for the whole
// window. That is exactly what happened on the first live run — a strict decode
// on one daily summary stopped everything after it.
func (g *GarminService) syncHealth(ctx context.Context, client *garmin.Client, conn store.GarminConnection, from, to time.Time, stats *syncStats) (*time.Time, error) {
	lastComplete, dailyErr := g.syncDaily(ctx, client, conn, from, to, stats)

	// An authentication failure makes every later call pointless.
	if dailyErr != nil && garmin.IsAuth(dailyErr) {
		return lastComplete, dailyErr
	}

	sleepErr := g.syncSleep(ctx, client, conn, from, to, stats)
	if sleepErr != nil && garmin.IsAuth(sleepErr) {
		return lastComplete, sleepErr
	}

	hrvErr := g.syncHRV(ctx, client, conn, from, to, stats)
	if hrvErr != nil && garmin.IsAuth(hrvErr) {
		return lastComplete, hrvErr
	}

	weightErr := g.syncWeight(ctx, client, conn, from, to, stats)

	return lastComplete, firstErr(dailyErr, sleepErr, hrvErr, weightErr)
}

// syncDaily reads one documented call per date. A day that fails is recorded and
// skipped; the loop continues, because the next day is a different payload.
func (g *GarminService) syncDaily(ctx context.Context, client *garmin.Client, conn store.GarminConnection, from, to time.Time, stats *syncStats) (*time.Time, error) {
	lastComplete := (*time.Time)(nil)
	var firstFailure error

	day := startOfDayUTC(from)
	end := startOfDayUTC(to)

	for !day.After(end) {
		summary, err := client.DailySummary(ctx, day)
		if err != nil {
			if garmin.IsAuth(err) {
				return lastComplete, err
			}
			stats.DaysFailed++
			if firstFailure == nil {
				firstFailure = fmt.Errorf("daily summary %s: %w", day.Format("2006-01-02"), err)
			}
			day = day.AddDate(0, 0, 1)
			continue
		}

		rec, skips := garmin.NormalizeDaily(summary)
		stats.Skipped += len(skips)
		if len(skips) == 0 {
			if err := g.store.UpsertDaily(ctx, conn.UserID, rec); err != nil {
				return lastComplete, err
			}
			stats.Daily++
			d := day
			lastComplete = &d
		}
		day = day.AddDate(0, 0, 1)
	}

	return lastComplete, firstFailure
}

func (g *GarminService) syncSleep(ctx context.Context, client *garmin.Client, conn store.GarminConnection, from, to time.Time, stats *syncStats) error {
	sleep, err := client.SleepRange(ctx, startOfDayUTC(from), startOfDayUTC(to))
	// A range is read in chunks, so a failure can still leave whole chunks in
	// hand. Writing them before returning the error keeps a later retry cheap.
	for _, s := range sleep {
		rec, skips := garmin.NormalizeSleep(s)
		stats.Skipped += len(skips)
		if len(skips) > 0 {
			continue
		}
		if writeErr := g.store.UpsertSleep(ctx, conn.UserID, rec); writeErr != nil {
			return writeErr
		}
		stats.Sleep++
	}
	return err
}

func (g *GarminService) syncHRV(ctx context.Context, client *garmin.Client, conn store.GarminConnection, from, to time.Time, stats *syncStats) error {
	hrv, err := client.HRVRange(ctx, startOfDayUTC(from), startOfDayUTC(to))
	if err != nil {
		return err
	}
	for _, h := range hrv {
		rec, skips := garmin.NormalizeHRV(h)
		stats.Skipped += len(skips)
		if len(skips) > 0 {
			continue
		}
		if err := g.store.UpsertHRV(ctx, conn.UserID, rec); err != nil {
			return err
		}
		stats.HRV++
	}
	return nil
}

func (g *GarminService) syncWeight(ctx context.Context, client *garmin.Client, conn store.GarminConnection, from, to time.Time, stats *syncStats) error {
	weight, err := client.WeightRange(ctx, startOfDayUTC(from), startOfDayUTC(to))
	if err != nil {
		return err
	}
	records, skips := garmin.NormalizeWeight(weight)
	stats.Skipped += len(skips)
	for _, w := range records {
		if err := g.store.UpsertGarminWeight(ctx, conn.UserID, w); err != nil {
			return err
		}
		stats.Weight++
	}
	return nil
}

// firstErr returns the first non-nil error.
func firstErr(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

// handleFailure classifies an error and reports whether it is fatal (stop the
// run and park the connection) and whether it is transient (worth a retry).
func (g *GarminService) handleFailure(ctx context.Context, conn store.GarminConnection, err error, fatalCode, fatalDetail *string, failures *[]string, resource string) (fatal, transient bool) {
	switch {
	case garmin.IsAuth(err):
		msg := "Garmin rejected the credentials; the API key must be replaced."
		*fatalCode, *fatalDetail = "authentication_failed", msg
		if setErr := g.store.SetConnectionStatus(context.WithoutCancel(ctx), conn.ID, "needs_rekey", &msg); setErr != nil {
			g.log.Error("cannot mark connection", "error", setErr)
		}
		g.log.Warn("garmin credentials rejected", "connection_id", conn.ID)
		return true, false

	case garmin.IsKind(err, garmin.KindNotConfigured):
		*fatalCode, *fatalDetail = "not_configured", "the connection is not usable"
		return true, false

	case garmin.IsUnsupported(err):
		// A shape we do not understand is a bug or an upstream change; the rest
		// of the sync still runs, but repeating it immediately would not help.
		*failures = append(*failures, resource+":unsupported_response")
		g.log.Error("garmin response did not match the documented schema", "resource", resource, "error", err)
		return false, false

	case garmin.IsKind(err, garmin.KindPermanent):
		// A 4xx that is not about credentials: record it, do not retry it.
		*failures = append(*failures, resource+":permanent_failure")
		g.log.Warn("garmin resource refused", "resource", resource, "error", err)
		return false, false

	default:
		*failures = append(*failures, resource+":temporary_failure")
		g.log.Warn("garmin resource failed", "resource", resource, "error", err)
		return false, true
	}
}

// ---------------------------------------------------------------- client

func (g *GarminService) clientFor(apiKey, token string, expiresAt *time.Time, userID string) (*garmin.Client, error) {
	garminCfg := garmin.DefaultConfig()
	if g.cfg.GarminBaseURL != "" {
		garminCfg.BaseURL = g.cfg.GarminBaseURL
	}
	if g.cfg.GarminTokenURL != "" {
		garminCfg.TokenURL = g.cfg.GarminTokenURL
	}
	if g.cfg.GarminMinInterval > 0 {
		garminCfg.MinInterval = g.cfg.GarminMinInterval
	}

	client, err := garmin.New(apiKey, garminCfg)
	if err != nil {
		return nil, err
	}
	if token != "" && expiresAt != nil {
		client.SeedToken(garmin.Token{Value: token, ExpiresAt: *expiresAt})
	}
	_ = userID
	return client, nil
}

func (g *GarminService) clientForConnection(ctx context.Context, conn store.GarminConnection) (*garmin.Client, error) {
	key, err := g.keys.Open(conn.APIKeyEnc, secretbox.AAD(aadAPIKey, conn.UserID, conn.KeyID))
	if err != nil {
		return nil, err
	}

	var token string
	if len(conn.AccessTokenEnc) > 0 {
		plain, err := g.keys.Open(conn.AccessTokenEnc, secretbox.AAD(aadAccessToken, conn.UserID, conn.KeyID))
		if err == nil {
			token = string(plain)
		}
		// An unreadable token is ignored: the key can mint a new one.
	}

	client, err := g.clientFor(string(key), token, conn.TokenExpiresAt, conn.UserID)
	if err != nil {
		return nil, err
	}

	client.OnToken(func(t garmin.Token) error {
		sealed, err := g.keys.Seal([]byte(t.Value), secretbox.AAD(aadAccessToken, conn.UserID, conn.KeyID))
		if err != nil {
			return err
		}
		return g.store.SaveToken(context.WithoutCancel(ctx), conn.ID, sealed, t.ExpiresAt)
	})
	return client, nil
}

func (g *GarminService) audit(ctx context.Context, userID, action, entityID string) {
	if err := g.store.Audit(context.WithoutCancel(ctx), store.AuditEvent{
		UserID:   &userID,
		Action:   action,
		Entity:   "garmin_connection",
		EntityID: entityID,
	}); err != nil {
		g.log.Error("audit write failed", "action", action, "error", err)
	}
}

// userLocation returns the athlete's time zone, falling back to UTC when the
// setting is missing or unusable. Every calendar-date derivation goes through
// it, so an activity never lands on a different day than the dashboard expects.
func (g *GarminService) userLocation(ctx context.Context, userID string) *time.Location {
	settings, err := g.store.Settings(ctx, userID)
	if err != nil {
		return time.UTC
	}
	loc, locErr := time.LoadLocation(settings.Timezone)
	if locErr != nil {
		return time.UTC
	}
	return loc
}

// syncStats is the run's audited payload.
type syncStats struct {
	Activities      int
	ActivityDetails int
	Daily           int
	DaysFailed      int
	Sleep           int
	HRV             int
	Weight          int
	Skipped         int
}

func startOfDayUTC(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func last4(s string) string {
	if len(s) <= 4 {
		return ""
	}
	return s[len(s)-4:]
}
