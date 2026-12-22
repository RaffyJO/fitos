// SPDX-License-Identifier: AGPL-3.0-or-later

// Package garmin implements the Garmin Connect Personal API client.
//
// The contract it follows is recorded in docs/garmin-integration.md. The client
// never logs a key, a token, or a response body, and it distinguishes
// authentication failures from temporary ones so the caller knows whether a
// human is required.
package garmin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Documented paths (docs/garmin-integration.md §3).
const (
	tokenPath          = "/personalapitoken-service/personal-api/personal-api-key/token"
	activitiesPath     = "/activitylist-service/activities/search/activities"
	activityPathFormat = "/activity-service/activity/%d"
	dailySummaryPath   = "/usersummary-service/usersummary/daily"
	sleepRangePath     = "/sleep-service/sleep/dailySleepSummariesByDate"
	sleepOnePath       = "/sleep-service/sleep/dailySleep"
	hrvRangePathFormat = "/hrv-service/hrv/daily/%s/%s"
	weightRangeFormat  = "/weight-service/weight/range/%s/%s"

	// DefaultBaseURL is the production host declared by the specification.
	DefaultBaseURL = "https://personal.connectapi.garmin.com"

	// maxSleepRangeDays is the longest span the sleep range endpoint accepts. It
	// is not in the specification: measured against the live API on 2026-10-29, a
	// 32-day span answered 200 and a 35-day span answered 400 with an empty body,
	// while 90 days of HRV and weight succeeded. A backfill therefore has to be
	// chunked, which is why SleepRange does not send the window as given.
	maxSleepRangeDays = 31

	// tokenMargin re-exchanges well before expiry. Tokens last 24h and there are
	// no refresh tokens, so a pre-emptive exchange is the only way to avoid a
	// failed request mid-sync. One hour matches Garmin's reference client.
	tokenMargin = time.Hour

	// pageSize is chosen below the spec's default of 99 because no maximum is
	// documented.
	pageSize = 50
)

// Config tunes the client.
type Config struct {
	BaseURL     string
	TokenURL    string
	Timeout     time.Duration
	MinInterval time.Duration
	MaxAttempts int
	MaxPages    int
	UserAgent   string
}

// DefaultConfig returns the production configuration.
func DefaultConfig() Config {
	return Config{
		BaseURL:     DefaultBaseURL,
		Timeout:     30 * time.Second,
		MinInterval: 250 * time.Millisecond,
		MaxAttempts: 4,
		MaxPages:    20,
		UserAgent:   "FitOS/0.1 (+self-hosted)",
	}
}

// Token is an access token and its expiry.
type Token struct {
	Value     string
	ExpiresAt time.Time
}

// Client is bound to one personal API key, which is one Garmin account.
type Client struct {
	cfg    Config
	http   *http.Client
	apiKey string

	mu          sync.Mutex
	token       Token
	lastRequest time.Time

	persist func(Token) error
	now     func() time.Time
	sleep   func(context.Context, time.Duration) error
}

// New builds a client. apiKey must be non-empty.
func New(apiKey string, cfg Config) (*Client, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, &Error{Kind: KindNotConfigured, Op: "new", Message: "no API key supplied"}
	}
	if cfg.BaseURL == "" {
		cfg.BaseURL = DefaultBaseURL
	}
	if cfg.TokenURL == "" {
		cfg.TokenURL = strings.TrimRight(cfg.BaseURL, "/") + tokenPath
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}
	if cfg.MaxAttempts <= 0 {
		cfg.MaxAttempts = 4
	}
	if cfg.MaxPages <= 0 {
		cfg.MaxPages = 20
	}
	if cfg.UserAgent == "" {
		cfg.UserAgent = DefaultConfig().UserAgent
	}

	return &Client{
		cfg:    cfg,
		apiKey: apiKey,
		http: &http.Client{
			Timeout: cfg.Timeout,
			// Never follow redirects: a redirect on an authenticated request is
			// not something the API documents, and following one would resend
			// the token to another host.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
		now:   time.Now,
		sleep: sleepCtx,
	}, nil
}

// OnToken registers a callback invoked whenever a token is obtained. It is how
// the caller persists the token encrypted, so a restart does not force a new
// exchange.
func (c *Client) OnToken(fn func(Token) error) { c.persist = fn }

// SeedToken supplies a previously stored token.
func (c *Client) SeedToken(t Token) {
	if t.Value != "" && t.ExpiresAt.After(c.now()) {
		c.mu.Lock()
		c.token = t
		c.mu.Unlock()
	}
}

// Token returns a valid access token, exchanging the API key when necessary.
func (c *Client) Token(ctx context.Context) (Token, error) {
	c.mu.Lock()
	current := c.token
	c.mu.Unlock()

	if current.Value != "" && c.now().Add(tokenMargin).Before(current.ExpiresAt) {
		return current, nil
	}
	return c.exchange(ctx)
}

// exchange performs the documented token call:
//
//	POST /personalapitoken-service/personal-api/personal-api-key/token
//	Authorization: ApiKey <personal-api-key>
func (c *Client) exchange(ctx context.Context) (Token, error) {
	var lastErr error

	for attempt := 0; attempt < c.cfg.MaxAttempts; attempt++ {
		if attempt > 0 {
			if err := c.sleep(ctx, backoff(attempt)); err != nil {
				return Token{}, err
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.cfg.TokenURL, nil)
		if err != nil {
			return Token{}, permanentErr("token", "cannot build request", 0)
		}
		req.Header.Set("Authorization", "ApiKey "+c.apiKey)
		// Accept: */* is what Garmin's own client sends here. The response is a
		// bare JWT, so asking for application/json makes the gateway answer
		// 406 Not Acceptable (docs/garmin-integration.md §2).
		req.Header.Set("Accept", "*/*")
		req.Header.Set("User-Agent", c.cfg.UserAgent)

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = temporaryErr("token", "network error", 0, err)
			if ctx.Err() != nil {
				return Token{}, lastErr
			}
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = temporaryErr("token", "cannot read response", resp.StatusCode, readErr)
			continue
		}

		switch {
		case resp.StatusCode == http.StatusBadRequest,
			resp.StatusCode == http.StatusUnauthorized,
			resp.StatusCode == http.StatusForbidden:
			// The token endpoint's only input is the key, and Garmin answers 400
			// (not 401) for a key it will not accept. Treat all three as the
			// athlete's key being refused: retrying cannot help, and "replace your
			// key" is the only useful message.
			return Token{}, authErr("token", "the personal API key was rejected", resp.StatusCode)
		case resp.StatusCode == http.StatusTooManyRequests:
			lastErr = rateLimitErr("token", retryAfter(resp.Header))
			continue
		case resp.StatusCode >= 500:
			lastErr = temporaryErr("token", "Garmin token endpoint unavailable", resp.StatusCode, nil)
			continue
		case resp.StatusCode < 200 || resp.StatusCode > 299:
			return Token{}, permanentErr("token", "unexpected status from token endpoint", resp.StatusCode)
		}

		var parsed tokenResponse
		if err := json.Unmarshal(body, &parsed); err == nil && parsed.token() != "" {
			// Defensive only: the documented body is not JSON (see token.go).
			expires := c.now().Add(24 * time.Hour)
			if ttl, ok := parsed.ttl(); ok && ttl > 0 {
				expires = c.now().Add(time.Duration(ttl) * time.Second)
			}
			tok := Token{Value: parsed.token(), ExpiresAt: expires}
			c.mu.Lock()
			c.token = tok
			c.mu.Unlock()
			if c.persist != nil {
				_ = c.persist(tok)
			}
			return tok, nil
		}

		tok, parseErr := parseTokenBody(body, c.now())
		if parseErr != nil {
			return Token{}, parseErr
		}

		c.mu.Lock()
		c.token = tok
		c.mu.Unlock()

		if c.persist != nil {
			if err := c.persist(tok); err != nil {
				// Persisting is an optimisation; a failure must not break the sync.
				_ = err
			}
		}
		return tok, nil
	}

	if lastErr == nil {
		lastErr = temporaryErr("token", "no attempts were made", 0, nil)
	}
	return Token{}, lastErr
}

func (c *Client) invalidateToken() {
	c.mu.Lock()
	c.token = Token{}
	c.mu.Unlock()
}

// getJSON performs an authenticated GET and decodes the body.
func (c *Client) getJSON(ctx context.Context, op, path string, query url.Values, out any) error {
	endpoint := strings.TrimRight(c.cfg.BaseURL, "/") + path
	if len(query) > 0 {
		endpoint += "?" + query.Encode()
	}

	var lastErr error
	reauthenticated := false

	for attempt := 0; attempt < c.cfg.MaxAttempts; attempt++ {
		if err := c.wait(ctx); err != nil {
			return err
		}

		tok, err := c.Token(ctx)
		if err != nil {
			return err
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
		if err != nil {
			return permanentErr(op, "cannot build request", 0)
		}
		req.Header.Set("Authorization", "Bearer "+tok.Value)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.cfg.UserAgent)

		resp, err := c.http.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return temporaryErr(op, "request cancelled", 0, err)
			}
			lastErr = temporaryErr(op, "network error", 0, err)
			continue
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			lastErr = temporaryErr(op, "cannot read response", resp.StatusCode, readErr)
			continue
		}

		switch {
		case resp.StatusCode >= 200 && resp.StatusCode <= 299:
			if len(body) == 0 || out == nil {
				return nil
			}
			if err := json.Unmarshal(body, out); err != nil {
				// Name the offending field: a shape change is a bug report, and
				// "did not match the schema" alone is not actionable. Only the
				// field name and JSON type are recorded, never a value.
				detail := "response did not match the documented schema"
				var typeErr *json.UnmarshalTypeError
				if errors.As(err, &typeErr) && typeErr.Field != "" {
					detail += fmt.Sprintf(": field %s is %s, expected %s", typeErr.Field, typeErr.Value, typeErr.Type)
				}
				return &Error{
					Kind:    KindUnsupported,
					Op:      op,
					Status:  resp.StatusCode,
					Message: detail,
					Err:     err,
				}
			}
			return nil

		case resp.StatusCode == http.StatusUnauthorized:
			if !reauthenticated {
				reauthenticated = true
				c.invalidateToken()
				if _, err := c.Token(ctx); err != nil {
					return err
				}
				continue
			}
			return authErr(op, "token rejected after re-authentication", resp.StatusCode)

		case resp.StatusCode == http.StatusForbidden:
			return permanentErr(op, "the key is not permitted to read this resource", resp.StatusCode)

		case resp.StatusCode == http.StatusTooManyRequests:
			lastErr = rateLimitErr(op, retryAfter(resp.Header))
			if err := c.sleep(ctx, lastErr.(*Error).RetryAfter); err != nil {
				return lastErr
			}
			continue

		case resp.StatusCode >= 500:
			lastErr = temporaryErr(op, "Garmin server error", resp.StatusCode, nil)
			continue

		default:
			return permanentErr(op, "unexpected status", resp.StatusCode)
		}
	}

	if lastErr == nil {
		lastErr = temporaryErr(op, "no attempts were made", 0, nil)
	}
	return lastErr
}

// wait enforces the client's own spacing between requests, because Garmin
// publishes no rate limit (docs/garmin-integration.md §5).
func (c *Client) wait(ctx context.Context) error {
	c.mu.Lock()
	last := c.lastRequest
	c.mu.Unlock()

	if !last.IsZero() && c.cfg.MinInterval > 0 {
		if d := c.cfg.MinInterval - c.now().Sub(last); d > 0 {
			if err := c.sleep(ctx, d); err != nil {
				return err
			}
		}
	}

	c.mu.Lock()
	c.lastRequest = c.now()
	c.mu.Unlock()
	return nil
}

// ---------------------------------------------------------------- resources

// Activities matches GET /activitylist-service/activities/search/activities.
// It pages until a short page, capped at MaxPages so an unbounded backlog cannot
// spin forever.
func (c *Client) Activities(ctx context.Context, from, to time.Time) ([]SummarizedActivity, error) {
	var all []SummarizedActivity

	for page := 0; page < c.cfg.MaxPages; page++ {
		query := url.Values{}
		query.Set("start", strconv.Itoa(page*pageSize))
		query.Set("limit", strconv.Itoa(pageSize))
		query.Set("sortOrder", "desc")
		if !from.IsZero() {
			query.Set("startDate", from.Format("2006-01-02"))
		}
		if !to.IsZero() {
			query.Set("endDate", to.Format("2006-01-02"))
		}

		var batch []SummarizedActivity
		if err := c.getJSON(ctx, "activities", activitiesPath, query, &batch); err != nil {
			return all, err
		}
		all = append(all, batch...)
		if len(batch) < pageSize {
			break
		}
	}
	return all, nil
}

// ActivityDetail matches GET /activity-service/activity/{activityId}.
func (c *Client) ActivityDetail(ctx context.Context, activityID int64) (ActivityDetail, error) {
	var detail ActivityDetail
	path := fmt.Sprintf(activityPathFormat, activityID)
	err := c.getJSON(ctx, "activity_detail", path, nil, &detail)
	return detail, err
}

// DailySummary matches GET /usersummary-service/usersummary/daily.
func (c *Client) DailySummary(ctx context.Context, date time.Time) (DailySummary, error) {
	query := url.Values{}
	query.Set("calendarDate", date.Format("2006-01-02"))

	var summary DailySummary
	err := c.getJSON(ctx, "daily_summary", dailySummaryPath, query, &summary)
	return summary, err
}

// SleepRange matches GET /sleep-service/sleep/dailySleepSummariesByDate.
//
// The endpoint refuses a window longer than maxSleepRangeDays with a bare 400, so
// a backfill span is split into chunks of that size. If Garmin rejects a chunk
// that is already short — the limit is undocumented and may shrink — the
// documented single-day resource is used for each date instead of losing the
// whole window. Days are returned in order and are not de-duplicated here: the
// store upserts on the sleep date.
func (c *Client) SleepRange(ctx context.Context, from, to time.Time) ([]SleepDay, error) {
	var all []SleepDay

	for start := from; !start.After(to); {
		end := start.AddDate(0, 0, maxSleepRangeDays-1)
		if end.After(to) {
			end = to
		}

		days, err := c.sleepRangeChunk(ctx, start, end)
		if err != nil {
			if !IsKind(err, KindPermanent) {
				return all, err
			}
			if days, err = c.sleepByDay(ctx, start, end); err != nil {
				return all, err
			}
		}
		all = append(all, days...)
		start = end.AddDate(0, 0, 1)
	}
	return all, nil
}

func (c *Client) sleepRangeChunk(ctx context.Context, from, to time.Time) ([]SleepDay, error) {
	query := url.Values{}
	query.Set("startDate", from.Format("2006-01-02"))
	query.Set("endDate", to.Format("2006-01-02"))

	var days []SleepDay
	err := c.getJSON(ctx, "sleep", sleepRangePath, query, &days)
	return days, err
}

// SleepForDate matches GET /sleep-service/sleep/dailySleep. The query parameter
// is `date`; the pet names `calendarDate` and `sleepDate` are refused with 400.
func (c *Client) SleepForDate(ctx context.Context, date time.Time) (SleepDay, error) {
	query := url.Values{}
	query.Set("date", date.Format("2006-01-02"))

	var day SleepDay
	err := c.getJSON(ctx, "sleep", sleepOnePath, query, &day)
	return day, err
}

// sleepByDay is the fallback used when the range endpoint refuses a chunk.
func (c *Client) sleepByDay(ctx context.Context, from, to time.Time) ([]SleepDay, error) {
	var days []SleepDay

	for date := from; !date.After(to); date = date.AddDate(0, 0, 1) {
		day, err := c.SleepForDate(ctx, date)
		if err != nil {
			return days, err
		}
		days = append(days, day)
	}
	return days, nil
}

// HRVRange matches GET /hrv-service/hrv/daily/{fromDate}/{toDate}.
func (c *Client) HRVRange(ctx context.Context, from, to time.Time) ([]HRVDay, error) {
	path := fmt.Sprintf(hrvRangePathFormat, from.Format("2006-01-02"), to.Format("2006-01-02"))

	var payload HRVResponse
	if err := c.getJSON(ctx, "hrv", path, nil, &payload); err != nil {
		return nil, err
	}
	return payload.Summaries, nil
}

// WeightRange matches GET /weight-service/weight/range/{startDate}/{endDate}.
func (c *Client) WeightRange(ctx context.Context, from, to time.Time) (WeightResponse, error) {
	path := fmt.Sprintf(weightRangeFormat, from.Format("2006-01-02"), to.Format("2006-01-02"))

	var payload WeightResponse
	err := c.getJSON(ctx, "weight", path, nil, &payload)
	return payload, err
}

// ---------------------------------------------------------------- helpers

func retryAfter(h http.Header) time.Duration {
	raw := strings.TrimSpace(h.Get("Retry-After"))
	if raw == "" {
		return 2 * time.Second
	}
	if seconds, err := strconv.Atoi(raw); err == nil && seconds >= 0 {
		return time.Duration(seconds) * time.Second
	}
	if when, err := http.ParseTime(raw); err == nil {
		if d := time.Until(when); d > 0 {
			return d
		}
	}
	return 2 * time.Second
}

func backoff(attempt int) time.Duration {
	base := time.Duration(1<<uint(attempt-1)) * 500 * time.Millisecond
	if base > 8*time.Second {
		base = 8 * time.Second
	}
	// Jitter prevents two workers from synchronising their retries.
	jitter := time.Duration(rand.Int63n(int64(250 * time.Millisecond)))
	return base + jitter
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// IsUnsupported reports whether a response shape was not understood.
func IsUnsupported(err error) bool { return IsKind(err, KindUnsupported) }
