// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/fitos-app/fitos/services/api/internal/garmin"
)

// Sync run statuses.
const (
	RunRunning   = "running"
	RunSucceeded = "succeeded"
	RunPartial   = "partial"
	RunFailed    = "failed"
	RunSkipped   = "skipped"
)

// ErrSyncRunning means a run for this connection is already live.
var ErrSyncRunning = errors.New("store: a sync is already running")

// GarminConnection is the stored link between an account and Garmin.
// Ciphertexts are never serialised.
type GarminConnection struct {
	ID                  string     `json:"id"`
	UserID              string     `json:"-"`
	Provider            string     `json:"provider"`
	KeyID               string     `json:"key_id"`
	KeyLast4            string     `json:"key_last4"`
	Status              string     `json:"status"`
	LastError           *string    `json:"last_error"`
	LastSyncedAt        *time.Time `json:"last_synced_at"`
	ActivitiesSyncedAt  *time.Time `json:"activities_synced_at"`
	HealthSyncedThrough *time.Time `json:"health_synced_through"`
	TokenExpiresAt      *time.Time `json:"token_expires_at"`
	CreatedAt           time.Time  `json:"created_at"`
	UpdatedAt           time.Time  `json:"updated_at"`

	APIKeyEnc      []byte `json:"-"`
	AccessTokenEnc []byte `json:"-"`
}

// SaveConnection stores a new key, replacing any active connection.
func (s *Store) SaveConnection(ctx context.Context, userID, id string, keyEnc []byte, keyID, last4 string) (GarminConnection, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return GarminConnection{}, fmt.Errorf("store: begin save connection: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// Replace the active row wholesale: a new key is a new credential, and the
	// old token must not survive it.
	if _, err := tx.Exec(ctx,
		`delete from garmin_connections where user_id = $1 and provider = 'garmin'`, userID); err != nil {
		return GarminConnection{}, fmt.Errorf("store: clear connection: %w", err)
	}

	var out GarminConnection
	err = tx.QueryRow(ctx, `
		insert into garmin_connections (id, user_id, api_key_enc, key_id, key_last4, status)
		values ($1, $2, $3, $4, $5, 'connected')
		returning id, user_id, provider, key_id, coalesce(key_last4, ''), status, last_error,
		          last_synced_at, activities_synced_at, health_synced_through, token_expires_at,
		          created_at, updated_at, api_key_enc, access_token_enc`,
		id, userID, keyEnc, keyID, last4,
	).Scan(&out.ID, &out.UserID, &out.Provider, &out.KeyID, &out.KeyLast4, &out.Status, &out.LastError,
		&out.LastSyncedAt, &out.ActivitiesSyncedAt, &out.HealthSyncedThrough, &out.TokenExpiresAt,
		&out.CreatedAt, &out.UpdatedAt, &out.APIKeyEnc, &out.AccessTokenEnc)
	if err != nil {
		return GarminConnection{}, fmt.Errorf("store: insert connection: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return GarminConnection{}, fmt.Errorf("store: commit connection: %w", err)
	}
	return out, nil
}

// GetConnection returns the active connection for an account.
func (s *Store) GetConnection(ctx context.Context, userID string) (GarminConnection, error) {
	var out GarminConnection
	err := s.pool.QueryRow(ctx, `
		select id, user_id, provider, key_id, coalesce(key_last4, ''), status, last_error,
		       last_synced_at, activities_synced_at, health_synced_through, token_expires_at,
		       created_at, updated_at, api_key_enc, access_token_enc
		from garmin_connections where user_id = $1 and is_active
		order by created_at desc limit 1`, userID,
	).Scan(&out.ID, &out.UserID, &out.Provider, &out.KeyID, &out.KeyLast4, &out.Status, &out.LastError,
		&out.LastSyncedAt, &out.ActivitiesSyncedAt, &out.HealthSyncedThrough, &out.TokenExpiresAt,
		&out.CreatedAt, &out.UpdatedAt, &out.APIKeyEnc, &out.AccessTokenEnc)
	if errors.Is(err, pgx.ErrNoRows) {
		return GarminConnection{}, ErrNotFound
	}
	if err != nil {
		return GarminConnection{}, fmt.Errorf("store: get connection: %w", err)
	}
	return out, nil
}

// GetConnectionByID is used by the worker, which has no session.
func (s *Store) GetConnectionByID(ctx context.Context, id string) (GarminConnection, error) {
	var out GarminConnection
	err := s.pool.QueryRow(ctx, `
		select id, user_id, provider, key_id, coalesce(key_last4, ''), status, last_error,
		       last_synced_at, activities_synced_at, health_synced_through, token_expires_at,
		       created_at, updated_at, api_key_enc, access_token_enc
		from garmin_connections where id = $1 and is_active`, id,
	).Scan(&out.ID, &out.UserID, &out.Provider, &out.KeyID, &out.KeyLast4, &out.Status, &out.LastError,
		&out.LastSyncedAt, &out.ActivitiesSyncedAt, &out.HealthSyncedThrough, &out.TokenExpiresAt,
		&out.CreatedAt, &out.UpdatedAt, &out.APIKeyEnc, &out.AccessTokenEnc)
	if errors.Is(err, pgx.ErrNoRows) {
		return GarminConnection{}, ErrNotFound
	}
	if err != nil {
		return GarminConnection{}, fmt.Errorf("store: get connection by id: %w", err)
	}
	return out, nil
}

// SaveToken persists an encrypted access token.
func (s *Store) SaveToken(ctx context.Context, connectionID string, tokenEnc []byte, expiresAt time.Time) error {
	_, err := s.pool.Exec(ctx, `
		update garmin_connections
		set access_token_enc = $2, token_expires_at = $3, updated_at = now()
		where id = $1`, connectionID, tokenEnc, expiresAt)
	if err != nil {
		return fmt.Errorf("store: save token: %w", err)
	}
	return nil
}

// SetConnectionStatus records the outcome that the UI shows.
func (s *Store) SetConnectionStatus(ctx context.Context, connectionID, status string, lastError *string) error {
	_, err := s.pool.Exec(ctx, `
		update garmin_connections
		set status = $2, last_error = $3, updated_at = now()
		where id = $1`, connectionID, status, lastError)
	if err != nil {
		return fmt.Errorf("store: set connection status: %w", err)
	}
	return nil
}

// MarkSynced advances the checkpoints. Nil arguments leave a checkpoint alone.
// It deliberately does not touch `status`: that field is owned by
// SetConnectionStatus, and a successful resource must not un-park a connection
// whose credentials were rejected.
func (s *Store) MarkSynced(ctx context.Context, connectionID string, syncedAt time.Time, activitiesAt *time.Time, healthThrough *time.Time) error {
	_, err := s.pool.Exec(ctx, `
		update garmin_connections set
			last_synced_at = $2,
			activities_synced_at = coalesce($3, activities_synced_at),
			health_synced_through = coalesce($4::date, health_synced_through),
			updated_at = now()
		where id = $1`, connectionID, syncedAt, activitiesAt, healthThrough)
	if err != nil {
		return fmt.Errorf("store: mark synced: %w", err)
	}
	return nil
}

// DeleteConnection removes the connection, its token and its run history.
func (s *Store) DeleteConnection(ctx context.Context, userID string) error {
	tag, err := s.pool.Exec(ctx, `delete from garmin_connections where user_id = $1`, userID)
	if err != nil {
		return fmt.Errorf("store: delete connection: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------- runs

// SyncRun is one audited execution.
type SyncRun struct {
	ID         string         `json:"id"`
	Kind       string         `json:"kind"`
	Status     string         `json:"status"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at"`
	Stats      map[string]any `json:"stats"`
	ErrorCode  *string        `json:"error_code"`
	ErrorDetail *string       `json:"error_detail"`
}

// StartRun opens a run. The partial unique index makes a second concurrent run
// for the same connection impossible, even across processes.
func (s *Store) StartRun(ctx context.Context, connectionID, userID, kind string) (string, error) {
	var id string
	err := s.pool.QueryRow(ctx, `
		insert into garmin_sync_runs (connection_id, user_id, kind, status)
		values ($1, $2, $3, 'running')
		returning id`, connectionID, userID, kind).Scan(&id)
	if err != nil {
		var pgErr interface{ SQLState() string }
		if errors.As(err, &pgErr) && pgErr.SQLState() == "23505" {
			return "", ErrSyncRunning
		}
		return "", fmt.Errorf("store: start run: %w", err)
	}
	return id, nil
}

// FinishRun closes a run with its counters.
func (s *Store) FinishRun(ctx context.Context, runID, status string, stats map[string]any, errCode, errDetail *string) error {
	if stats == nil {
		stats = map[string]any{}
	}
	_, err := s.pool.Exec(ctx, `
		update garmin_sync_runs
		set status = $2, finished_at = now(), stats = $3, error_code = $4, error_detail = $5
		where id = $1`, runID, status, stats, errCode, errDetail)
	if err != nil {
		return fmt.Errorf("store: finish run: %w", err)
	}
	return nil
}

// ListSyncRuns returns recent runs for an account.
func (s *Store) ListSyncRuns(ctx context.Context, userID string, limit int) ([]SyncRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		select id, kind, status, started_at, finished_at, stats, error_code, error_detail
		from garmin_sync_runs where user_id = $1
		order by started_at desc limit $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list runs: %w", err)
	}
	defer rows.Close()

	out := make([]SyncRun, 0, limit)
	for rows.Next() {
		var run SyncRun
		if err := rows.Scan(&run.ID, &run.Kind, &run.Status, &run.StartedAt, &run.FinishedAt,
			&run.Stats, &run.ErrorCode, &run.ErrorDetail); err != nil {
			return nil, fmt.Errorf("store: scan run: %w", err)
		}
		out = append(out, run)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("store: iterate runs: %w", err)
	}
	return out, nil
}

// ---------------------------------------------------------------- upserts

// UpsertActivities writes a batch idempotently.
func (s *Store) UpsertActivities(ctx context.Context, userID string, records []garmin.ActivityRecord) (int, error) {
	if len(records) == 0 {
		return 0, nil
	}

	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("store: begin activities: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	written := 0
	for _, r := range records {
		tag, err := tx.Exec(ctx, `
			insert into garmin_activities
				(user_id, activity_id, name, type_key, event_type_key, start_time_gmt, start_time_local,
				 local_date, local_date_source, duration_s, elapsed_s, moving_s, distance_m, calories,
				 avg_hr, max_hr, avg_power, max_power, norm_power, elevation_gain_m, steps,
				 aerobic_te, anaerobic_te, tss, vo2max, manufacturer, lap_count)
			values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26,$27)
			on conflict (user_id, activity_id) do update set
				name = excluded.name,
				type_key = excluded.type_key,
				event_type_key = excluded.event_type_key,
				start_time_gmt = excluded.start_time_gmt,
				start_time_local = excluded.start_time_local,
				local_date = excluded.local_date,
				local_date_source = excluded.local_date_source,
				duration_s = excluded.duration_s,
				elapsed_s = excluded.elapsed_s,
				moving_s = excluded.moving_s,
				distance_m = excluded.distance_m,
				calories = excluded.calories,
				avg_hr = excluded.avg_hr,
				max_hr = excluded.max_hr,
				avg_power = excluded.avg_power,
				max_power = excluded.max_power,
				norm_power = excluded.norm_power,
				elevation_gain_m = excluded.elevation_gain_m,
				steps = excluded.steps,
				aerobic_te = excluded.aerobic_te,
				anaerobic_te = excluded.anaerobic_te,
				tss = excluded.tss,
				vo2max = excluded.vo2max,
				manufacturer = coalesce(excluded.manufacturer, garmin_activities.manufacturer),
				lap_count = coalesce(excluded.lap_count, garmin_activities.lap_count),
				synced_at = now()`,
			userID, r.ActivityID, r.Name, r.TypeKey, r.EventTypeKey, r.StartGMT, r.StartLocal,
			r.LocalDate, r.LocalDateSource, r.DurationS, r.ElapsedS, r.MovingS, r.DistanceM, r.Calories,
			r.AvgHR, r.MaxHR, r.AvgPower, r.MaxPower, r.NormPower, r.ElevationGainM, r.Steps,
			r.AerobicTE, r.AnaerobicTE, r.TSS, r.VO2Max, r.Manufacturer, r.LapCount)
		if err != nil {
			return 0, fmt.Errorf("store: upsert activity %d: %w", r.ActivityID, err)
		}
		written += int(tag.RowsAffected())
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("store: commit activities: %w", err)
	}
	return written, nil
}

// ActivitiesNeedingDetail returns the Garmin activity ids whose detail has not
// been fetched, newest first.
func (s *Store) ActivitiesNeedingDetail(ctx context.Context, userID string, limit int) ([]int64, error) {
	if limit <= 0 || limit > 50 {
		limit = 10
	}
	rows, err := s.pool.Query(ctx, `
		select activity_id from garmin_activities
		where user_id = $1 and detail_synced_at is null
		order by start_time_gmt desc nulls last
		limit $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: activities needing detail: %w", err)
	}
	defer rows.Close()

	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("store: scan activity id: %w", err)
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// SaveActivityDetail stores the detail snapshot and its laps.
func (s *Store) SaveActivityDetail(ctx context.Context, userID string, detail garmin.ActivityDetail, laps []garmin.LapRecord, manufacturer *string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin detail: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	var rowID string
	err = tx.QueryRow(ctx, `
		update garmin_activities set
			manufacturer = coalesce($3, manufacturer),
			lap_count = coalesce($4, lap_count),
			detail_synced_at = now()
		where user_id = $1 and activity_id = $2
		returning id`, userID, detail.ActivityID, manufacturer, detail.MetadataDTO.LapCount.Int32()).Scan(&rowID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("store: update detail: %w", err)
	}

	if _, err := tx.Exec(ctx, `delete from garmin_activity_laps where activity_row_id = $1`, rowID); err != nil {
		return fmt.Errorf("store: clear laps: %w", err)
	}
	for _, lap := range laps {
		if _, err := tx.Exec(ctx, `
			insert into garmin_activity_laps
				(activity_row_id, lap_index, start_time_gmt, distance_m, duration_s, avg_hr, max_hr, avg_power)
			values ($1,$2,$3,$4,$5,$6,$7,$8)`,
			rowID, lap.Index, lap.StartGMT, lap.DistanceM, lap.DurationS, lap.AvgHR, lap.MaxHR, lap.AvgPower,
		); err != nil {
			return fmt.Errorf("store: insert lap: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit detail: %w", err)
	}
	return nil
}

// UpsertDaily writes one day of health metrics.
func (s *Store) UpsertDaily(ctx context.Context, userID string, r garmin.DailyRecord) error {
	_, err := s.pool.Exec(ctx, `
		insert into daily_metrics
			(user_id, metric_date, steps, step_goal, distance_m, total_calories, active_calories,
			 bmr_calories, resting_hr, min_hr, max_hr, avg_stress, max_stress, stress_qualifier,
			 body_battery_charged, body_battery_drained, body_battery_highest, body_battery_lowest,
			 body_battery_at_wake, spo2_avg, spo2_lowest, respiration_avg,
			 moderate_intensity_minutes, vigorous_intensity_minutes, floors_ascended, hydration_ml)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,$18,$19,$20,$21,$22,$23,$24,$25,$26)
		on conflict (user_id, metric_date) do update set
			steps = excluded.steps,
			step_goal = excluded.step_goal,
			distance_m = excluded.distance_m,
			total_calories = excluded.total_calories,
			active_calories = excluded.active_calories,
			bmr_calories = excluded.bmr_calories,
			resting_hr = excluded.resting_hr,
			min_hr = excluded.min_hr,
			max_hr = excluded.max_hr,
			avg_stress = excluded.avg_stress,
			max_stress = excluded.max_stress,
			stress_qualifier = excluded.stress_qualifier,
			body_battery_charged = excluded.body_battery_charged,
			body_battery_drained = excluded.body_battery_drained,
			body_battery_highest = excluded.body_battery_highest,
			body_battery_lowest = excluded.body_battery_lowest,
			body_battery_at_wake = excluded.body_battery_at_wake,
			spo2_avg = excluded.spo2_avg,
			spo2_lowest = excluded.spo2_lowest,
			respiration_avg = excluded.respiration_avg,
			moderate_intensity_minutes = excluded.moderate_intensity_minutes,
			vigorous_intensity_minutes = excluded.vigorous_intensity_minutes,
			floors_ascended = excluded.floors_ascended,
			hydration_ml = excluded.hydration_ml,
			synced_at = now()`,
		userID, r.Date, r.Steps, r.StepGoal, r.DistanceM, r.TotalCalories, r.ActiveCalories,
		r.BMRCalories, r.RestingHR, r.MinHR, r.MaxHR, r.AvgStress, r.MaxStress, r.StressQualifier,
		r.BodyBatteryCharged, r.BodyBatteryDrained, r.BodyBatteryHighest, r.BodyBatteryLowest,
		r.BodyBatteryAtWake, r.SpO2Avg, r.SpO2Lowest, r.RespirationAvg,
		r.ModerateIntensity, r.VigorousIntensity, r.FloorsAscended, r.HydrationML)
	if err != nil {
		return fmt.Errorf("store: upsert daily: %w", err)
	}
	return nil
}

// UpsertSleep writes one night.
func (s *Store) UpsertSleep(ctx context.Context, userID string, r garmin.SleepRecord) error {
	_, err := s.pool.Exec(ctx, `
		insert into sleep_sessions
			(user_id, sleep_date, start_gmt, end_gmt, total_s, nap_s, deep_s, light_s, rem_s,
			 awake_s, awake_count, avg_hr, avg_spo2, lowest_spo2, avg_respiration, avg_stress)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		on conflict (user_id, sleep_date) do update set
			start_gmt = excluded.start_gmt,
			end_gmt = excluded.end_gmt,
			total_s = excluded.total_s,
			nap_s = excluded.nap_s,
			deep_s = excluded.deep_s,
			light_s = excluded.light_s,
			rem_s = excluded.rem_s,
			awake_s = excluded.awake_s,
			awake_count = excluded.awake_count,
			avg_hr = excluded.avg_hr,
			avg_spo2 = excluded.avg_spo2,
			lowest_spo2 = excluded.lowest_spo2,
			avg_respiration = excluded.avg_respiration,
			avg_stress = excluded.avg_stress,
			synced_at = now()`,
		userID, r.Date, r.StartGMT, r.EndGMT, r.TotalS, r.NapS, r.DeepS, r.LightS, r.RemS,
		r.AwakeS, r.AwakeCount, r.AvgHR, r.AvgSpO2, r.LowestSpO2, r.AvgResp, r.AvgStress)
	if err != nil {
		return fmt.Errorf("store: upsert sleep: %w", err)
	}
	return nil
}

// UpsertHRV writes one night's HRV summary.
func (s *Store) UpsertHRV(ctx context.Context, userID string, r garmin.HRVRecord) error {
	_, err := s.pool.Exec(ctx, `
		insert into hrv_readings
			(user_id, hrv_date, last_night_avg, weekly_avg, last_night_5min_high,
			 baseline_low_upper, baseline_balanced_low, baseline_balanced_upper, status, feedback)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)
		on conflict (user_id, hrv_date) do update set
			last_night_avg = excluded.last_night_avg,
			weekly_avg = excluded.weekly_avg,
			last_night_5min_high = excluded.last_night_5min_high,
			baseline_low_upper = excluded.baseline_low_upper,
			baseline_balanced_low = excluded.baseline_balanced_low,
			baseline_balanced_upper = excluded.baseline_balanced_upper,
			status = excluded.status,
			feedback = excluded.feedback,
			synced_at = now()`,
		userID, r.Date, r.LastNightAvg, r.WeeklyAvg, r.LastNightHigh,
		r.BaselineLowUpper, r.BaselineBalancedLow, r.BaselineBalancedUpper, r.Status, r.Feedback)
	if err != nil {
		return fmt.Errorf("store: upsert hrv: %w", err)
	}
	return nil
}

// UpsertGarminWeight writes a Garmin weigh-in without disturbing a manual entry
// for the same day: they are different sources and the unique indexes keep them
// apart.
func (s *Store) UpsertGarminWeight(ctx context.Context, userID string, r garmin.WeightRecord) error {
	_, err := s.pool.Exec(ctx, `
		insert into body_weight_entries (user_id, measured_on, weight_kg, source, source_key)
		values ($1, $2, $3, 'garmin', $4)
		on conflict (user_id, source_key) where source_key is not null do update set
			weight_kg = excluded.weight_kg,
			measured_on = excluded.measured_on,
			updated_at = now(),
			version = body_weight_entries.version + 1`,
		userID, r.Date, r.WeightKg, r.SourceKey)
	if err != nil {
		return fmt.Errorf("store: upsert weight: %w", err)
	}
	return nil
}
