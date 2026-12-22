// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// AI settings statuses.
const (
	AIStatusUnverified = "unverified"
	AIStatusOK         = "ok"
	AIStatusNeedsKey   = "needs_key"
	AIStatusError      = "error"
)

// AISettings is one account's provider configuration. The key is never
// serialised: only its last four characters and an id are exposed.
type AISettings struct {
	UserID           string          `json:"-"`
	Provider         string          `json:"provider"`
	BaseURL          string          `json:"base_url"`
	Model            string          `json:"model"`
	KeyID            string          `json:"key_id"`
	KeyLast4         string          `json:"key_last4"`
	MaxOutputTokens  int             `json:"max_output_tokens"`
	RequestTimeoutMS int             `json:"request_timeout_ms"`
	Temperature      float64         `json:"temperature"`
	Capabilities     json.RawMessage `json:"capabilities"`
	Status           string          `json:"status"`
	LastError        *string         `json:"last_error"`
	LastCheckedAt    *time.Time      `json:"last_checked_at"`
	CreatedAt        time.Time       `json:"created_at"`
	UpdatedAt        time.Time       `json:"updated_at"`

	APIKeyEnc []byte `json:"-"`
}

// GetAISettings returns the account's provider configuration.
func (s *Store) GetAISettings(ctx context.Context, userID string) (AISettings, error) {
	var out AISettings
	err := s.pool.QueryRow(ctx, `
		select user_id, provider, base_url, model, key_id, coalesce(key_last4, ''),
		       max_output_tokens, request_timeout_ms, temperature::float8, capabilities,
		       status, last_error, last_checked_at, created_at, updated_at, api_key_enc
		from ai_settings where user_id = $1`, userID,
	).Scan(&out.UserID, &out.Provider, &out.BaseURL, &out.Model, &out.KeyID, &out.KeyLast4,
		&out.MaxOutputTokens, &out.RequestTimeoutMS, &out.Temperature, &out.Capabilities,
		&out.Status, &out.LastError, &out.LastCheckedAt, &out.CreatedAt, &out.UpdatedAt, &out.APIKeyEnc)
	if errors.Is(err, pgx.ErrNoRows) {
		return AISettings{}, ErrNotFound
	}
	if err != nil {
		return AISettings{}, fmt.Errorf("store: get ai settings: %w", err)
	}
	return out, nil
}

// SaveAISettings creates or replaces the account's provider configuration.
func (s *Store) SaveAISettings(ctx context.Context, in AISettings) (AISettings, error) {
	_, err := s.pool.Exec(ctx, `
		insert into ai_settings (user_id, provider, base_url, model, api_key_enc, key_id, key_last4,
		                         max_output_tokens, request_timeout_ms, temperature, capabilities,
		                         status, last_error, last_checked_at)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		on conflict (user_id) do update set
			provider = excluded.provider,
			base_url = excluded.base_url,
			model = excluded.model,
			api_key_enc = excluded.api_key_enc,
			key_id = excluded.key_id,
			key_last4 = excluded.key_last4,
			max_output_tokens = excluded.max_output_tokens,
			request_timeout_ms = excluded.request_timeout_ms,
			temperature = excluded.temperature,
			capabilities = excluded.capabilities,
			status = excluded.status,
			last_error = excluded.last_error,
			last_checked_at = excluded.last_checked_at,
			updated_at = now()`,
		in.UserID, in.Provider, in.BaseURL, in.Model, in.APIKeyEnc, in.KeyID, in.KeyLast4,
		in.MaxOutputTokens, in.RequestTimeoutMS, in.Temperature, in.Capabilities,
		in.Status, in.LastError, in.LastCheckedAt)
	if err != nil {
		return AISettings{}, fmt.Errorf("store: save ai settings: %w", err)
	}
	return s.GetAISettings(ctx, in.UserID)
}

// UpdateAIProbe stores the outcome of a capability probe.
func (s *Store) UpdateAIProbe(ctx context.Context, userID string, capabilities json.RawMessage, status string, lastErr *string) error {
	_, err := s.pool.Exec(ctx, `
		update ai_settings
		set capabilities = $2, status = $3, last_error = $4, last_checked_at = now(), updated_at = now()
		where user_id = $1`, userID, capabilities, status, lastErr)
	if err != nil {
		return fmt.Errorf("store: update ai probe: %w", err)
	}
	return nil
}

// DeleteAISettings removes the provider configuration and its key.
func (s *Store) DeleteAISettings(ctx context.Context, userID string) error {
	if _, err := s.pool.Exec(ctx, `delete from ai_settings where user_id = $1`, userID); err != nil {
		return fmt.Errorf("store: delete ai settings: %w", err)
	}
	return nil
}

// ---------------------------------------------------------------- conversations

// AIConversation is one chat thread.
type AIConversation struct {
	ID           string    `json:"id"`
	Title        string    `json:"title"`
	MessageCount int       `json:"message_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// ListAIConversations returns the account's threads, newest first.
func (s *Store) ListAIConversations(ctx context.Context, userID string, limit int) ([]AIConversation, error) {
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.pool.Query(ctx, `
		select c.id, c.title, c.created_at, c.updated_at,
		       (select count(*) from ai_messages m where m.conversation_id = c.id) as message_count
		from ai_conversations c
		where c.user_id = $1
		order by c.updated_at desc
		limit $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list ai conversations: %w", err)
	}
	defer rows.Close()

	out := make([]AIConversation, 0, limit)
	for rows.Next() {
		var c AIConversation
		if err := rows.Scan(&c.ID, &c.Title, &c.CreatedAt, &c.UpdatedAt, &c.MessageCount); err != nil {
			return nil, fmt.Errorf("store: scan ai conversation: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CreateAIConversation inserts a thread.
func (s *Store) CreateAIConversation(ctx context.Context, userID, id, title string) (AIConversation, error) {
	var out AIConversation
	err := s.pool.QueryRow(ctx, `
		insert into ai_conversations (id, user_id, title)
		values ($1, $2, $3)
		returning id, title, created_at, updated_at`, id, userID, title,
	).Scan(&out.ID, &out.Title, &out.CreatedAt, &out.UpdatedAt)
	if err != nil {
		return AIConversation{}, fmt.Errorf("store: create ai conversation: %w", err)
	}
	return out, nil
}

// GetAIConversation loads one thread, scoped to its owner.
func (s *Store) GetAIConversation(ctx context.Context, userID, id string) (AIConversation, error) {
	var out AIConversation
	err := s.pool.QueryRow(ctx, `
		select id, title, created_at, updated_at
		from ai_conversations where id = $1 and user_id = $2`, id, userID,
	).Scan(&out.ID, &out.Title, &out.CreatedAt, &out.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AIConversation{}, ErrNotFound
	}
	if err != nil {
		return AIConversation{}, fmt.Errorf("store: get ai conversation: %w", err)
	}
	return out, nil
}

// TouchAIConversation bumps the thread's timestamp and optionally renames it.
func (s *Store) TouchAIConversation(ctx context.Context, userID, id, title string) error {
	_, err := s.pool.Exec(ctx, `
		update ai_conversations
		set updated_at = now(), title = coalesce(nullif($3, ''), title)
		where id = $1 and user_id = $2`, id, userID, title)
	if err != nil {
		return fmt.Errorf("store: touch ai conversation: %w", err)
	}
	return nil
}

// DeleteAIConversation removes a thread and its messages.
func (s *Store) DeleteAIConversation(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx, `delete from ai_conversations where id = $1 and user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("store: delete ai conversation: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ---------------------------------------------------------------- messages

// AIMessage is one stored turn. Citations list the tools used to produce an
// assistant message; the tool payloads themselves are not stored.
type AIMessage struct {
	ID             string          `json:"id"`
	ConversationID string          `json:"conversation_id"`
	Role           string          `json:"role"`
	Content        string          `json:"content"`
	Citations      json.RawMessage `json:"citations"`
	Provider       *string         `json:"provider"`
	Model          *string         `json:"model"`
	InputTokens    *int            `json:"input_tokens"`
	OutputTokens   *int            `json:"output_tokens"`
	CreatedAt      time.Time       `json:"created_at"`

	UserID string `json:"-"`
}

// AppendAIMessage stores one turn.
func (s *Store) AppendAIMessage(ctx context.Context, m AIMessage) (AIMessage, error) {
	if len(m.Citations) == 0 {
		m.Citations = json.RawMessage(`[]`)
	}
	var out AIMessage
	err := s.pool.QueryRow(ctx, `
		insert into ai_messages (conversation_id, user_id, role, content, citations, provider, model,
		                         input_tokens, output_tokens)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		returning id, conversation_id, role, content, citations, provider, model,
		          input_tokens, output_tokens, created_at`,
		m.ConversationID, m.UserID, m.Role, m.Content, m.Citations, m.Provider, m.Model,
		m.InputTokens, m.OutputTokens,
	).Scan(&out.ID, &out.ConversationID, &out.Role, &out.Content, &out.Citations,
		&out.Provider, &out.Model, &out.InputTokens, &out.OutputTokens, &out.CreatedAt)
	if err != nil {
		return AIMessage{}, fmt.Errorf("store: append ai message: %w", err)
	}
	return out, nil
}

// ListAIMessages returns a thread oldest-first, scoped to its owner. The user_id
// predicate is not redundant with the conversation: it makes a leaked
// conversation id useless on its own.
func (s *Store) ListAIMessages(ctx context.Context, userID, conversationID string, limit int) ([]AIMessage, error) {
	if limit <= 0 || limit > 200 {
		limit = 60
	}
	rows, err := s.pool.Query(ctx, `
		select id, conversation_id, role, content, citations, provider, model,
		       input_tokens, output_tokens, created_at
		from (
			select * from ai_messages
			where conversation_id = $1 and user_id = $2
			order by created_at desc
			limit $3
		) recent
		order by created_at`, conversationID, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list ai messages: %w", err)
	}
	defer rows.Close()

	out := make([]AIMessage, 0, limit)
	for rows.Next() {
		var m AIMessage
		if err := rows.Scan(&m.ID, &m.ConversationID, &m.Role, &m.Content, &m.Citations,
			&m.Provider, &m.Model, &m.InputTokens, &m.OutputTokens, &m.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan ai message: %w", err)
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- runs

// AIRun records one provider interaction, for budget and provenance.
type AIRun struct {
	ID             string          `json:"id"`
	ConversationID *string         `json:"conversation_id"`
	Kind           string          `json:"kind"`
	Provider       string          `json:"provider"`
	Model          string          `json:"model"`
	PromptVersion  string          `json:"prompt_version"`
	Capabilities   json.RawMessage `json:"capabilities"`
	Status         string          `json:"status"`
	ErrorCode      *string         `json:"error_code"`
	ErrorDetail    *string         `json:"error_detail"`
	ToolCalls      int             `json:"tool_calls"`
	InputTokens    int             `json:"input_tokens"`
	OutputTokens   int             `json:"output_tokens"`
	StartedAt      time.Time       `json:"started_at"`
	FinishedAt     *time.Time      `json:"finished_at"`

	UserID string `json:"-"`
}

// RecordAIRun appends a provenance row.
func (s *Store) RecordAIRun(ctx context.Context, r AIRun) (AIRun, error) {
	if len(r.Capabilities) == 0 {
		r.Capabilities = json.RawMessage(`{}`)
	}
	finished := r.FinishedAt
	if finished == nil {
		now := time.Now().UTC()
		finished = &now
	}
	var out AIRun
	err := s.pool.QueryRow(ctx, `
		insert into ai_runs (user_id, conversation_id, kind, provider, model, prompt_version,
		                     capabilities, status, error_code, error_detail, tool_calls,
		                     input_tokens, output_tokens, finished_at)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14)
		returning id, started_at`,
		r.UserID, r.ConversationID, r.Kind, r.Provider, r.Model, r.PromptVersion,
		r.Capabilities, r.Status, r.ErrorCode, r.ErrorDetail, r.ToolCalls,
		r.InputTokens, r.OutputTokens, finished,
	).Scan(&out.ID, &out.StartedAt)
	if err != nil {
		return AIRun{}, fmt.Errorf("store: record ai run: %w", err)
	}
	r.ID = out.ID
	r.StartedAt = out.StartedAt
	r.FinishedAt = finished
	return r, nil
}

// AITokensUsedToday returns the input+output tokens spent since UTC midnight.
func (s *Store) AITokensUsedToday(ctx context.Context, userID string) (int, error) {
	var used int
	err := s.pool.QueryRow(ctx, `
		select coalesce(sum(input_tokens + output_tokens), 0)::int
		from ai_runs
		where user_id = $1 and started_at >= date_trunc('day', now() at time zone 'utc')`,
		userID).Scan(&used)
	if err != nil {
		return 0, fmt.Errorf("store: ai usage today: %w", err)
	}
	return used, nil
}

// ListAIRuns returns recent provenance rows.
func (s *Store) ListAIRuns(ctx context.Context, userID string, limit int) ([]AIRun, error) {
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		select id, conversation_id, kind, provider, model, prompt_version, capabilities,
		       status, error_code, error_detail, tool_calls, input_tokens, output_tokens,
		       started_at, finished_at
		from ai_runs where user_id = $1
		order by started_at desc limit $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list ai runs: %w", err)
	}
	defer rows.Close()

	out := make([]AIRun, 0, limit)
	for rows.Next() {
		var r AIRun
		if err := rows.Scan(&r.ID, &r.ConversationID, &r.Kind, &r.Provider, &r.Model, &r.PromptVersion,
			&r.Capabilities, &r.Status, &r.ErrorCode, &r.ErrorDetail, &r.ToolCalls,
			&r.InputTokens, &r.OutputTokens, &r.StartedAt, &r.FinishedAt); err != nil {
			return nil, fmt.Errorf("store: scan ai run: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ---------------------------------------------------------------- reports

// AIReport is a generated weekly or monthly report.
type AIReport struct {
	ID              string          `json:"id"`
	PeriodKind      string          `json:"period_kind"`
	PeriodStart     time.Time       `json:"period_start"`
	PeriodEnd       time.Time       `json:"period_end"`
	Status          string          `json:"status"`
	Metrics         json.RawMessage `json:"metrics"`
	Narrative       *string         `json:"narrative"`
	NarrativeSource *string         `json:"narrative_source"`
	Provider        *string         `json:"provider"`
	Model           *string         `json:"model"`
	ErrorCode       *string         `json:"error_code"`
	CreatedAt       time.Time       `json:"created_at"`
}

// SaveAIReport upserts on (user, kind, period start) so regenerating a report
// replaces it instead of piling up duplicates.
func (s *Store) SaveAIReport(ctx context.Context, userID string, r AIReport) (AIReport, error) {
	var out AIReport
	err := s.pool.QueryRow(ctx, `
		insert into ai_reports (user_id, period_kind, period_start, period_end, status, metrics,
		                        narrative, narrative_source, provider, model, error_code)
		values ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		on conflict (user_id, period_kind, period_start) do update set
			period_end = excluded.period_end,
			status = excluded.status,
			metrics = excluded.metrics,
			narrative = excluded.narrative,
			narrative_source = excluded.narrative_source,
			provider = excluded.provider,
			model = excluded.model,
			error_code = excluded.error_code,
			created_at = now()
		returning id, period_kind, period_start, period_end, status, metrics, narrative,
		          narrative_source, provider, model, error_code, created_at`,
		userID, r.PeriodKind, r.PeriodStart, r.PeriodEnd, r.Status, r.Metrics,
		r.Narrative, r.NarrativeSource, r.Provider, r.Model, r.ErrorCode,
	).Scan(&out.ID, &out.PeriodKind, &out.PeriodStart, &out.PeriodEnd, &out.Status, &out.Metrics,
		&out.Narrative, &out.NarrativeSource, &out.Provider, &out.Model, &out.ErrorCode, &out.CreatedAt)
	if err != nil {
		return AIReport{}, fmt.Errorf("store: save ai report: %w", err)
	}
	return out, nil
}

// ListAIReports returns recent reports, newest first, without their metrics.
func (s *Store) ListAIReports(ctx context.Context, userID string, limit int) ([]AIReport, error) {
	if limit <= 0 || limit > 60 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		select id, period_kind, period_start, period_end, status, '{}'::jsonb, narrative,
		       narrative_source, provider, model, error_code, created_at
		from ai_reports where user_id = $1
		order by created_at desc limit $2`, userID, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list ai reports: %w", err)
	}
	defer rows.Close()

	out := make([]AIReport, 0, limit)
	for rows.Next() {
		var r AIReport
		if err := rows.Scan(&r.ID, &r.PeriodKind, &r.PeriodStart, &r.PeriodEnd, &r.Status, &r.Metrics,
			&r.Narrative, &r.NarrativeSource, &r.Provider, &r.Model, &r.ErrorCode, &r.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan ai report: %w", err)
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetAIReport loads one report including its metrics.
func (s *Store) GetAIReport(ctx context.Context, userID, id string) (AIReport, error) {
	var r AIReport
	err := s.pool.QueryRow(ctx, `
		select id, period_kind, period_start, period_end, status, metrics, narrative,
		       narrative_source, provider, model, error_code, created_at
		from ai_reports where id = $1 and user_id = $2`, id, userID,
	).Scan(&r.ID, &r.PeriodKind, &r.PeriodStart, &r.PeriodEnd, &r.Status, &r.Metrics,
		&r.Narrative, &r.NarrativeSource, &r.Provider, &r.Model, &r.ErrorCode, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AIReport{}, ErrNotFound
	}
	if err != nil {
		return AIReport{}, fmt.Errorf("store: get ai report: %w", err)
	}
	return r, nil
}

// ---------------------------------------------------------------- proposals

// AIPlanProposal is a draft training plan. It is inert until approved.
type AIPlanProposal struct {
	ID             string     `json:"id"`
	ConversationID *string    `json:"conversation_id"`
	Status         string     `json:"status"`
	Rationale      string     `json:"rationale"`
	Plan           []byte     `json:"-"`
	RoutineID      *string    `json:"routine_id"`
	CreatedAt      time.Time  `json:"created_at"`
	DecidedAt      *time.Time `json:"decided_at"`
}

// MarshalJSON emits the stored plan as the JSON object it is, instead of letting
// encoding/json base64-encode a []byte. The client renders days from it.
func (p AIPlanProposal) MarshalJSON() ([]byte, error) {
	type alias AIPlanProposal
	plan := p.Plan
	if len(plan) == 0 {
		plan = []byte(`{}`)
	}
	return json.Marshal(struct {
		alias
		Plan json.RawMessage `json:"plan"`
	}{alias: alias(p), Plan: json.RawMessage(plan)})
}

// UnmarshalJSON is the inverse, so a decoded proposal has its plan back. Without
// it, `json:"-"` would silently drop the field on the way in.
func (p *AIPlanProposal) UnmarshalJSON(data []byte) error {
	type alias AIPlanProposal
	aux := struct {
		*alias
		Plan json.RawMessage `json:"plan"`
	}{alias: (*alias)(p)}
	if err := json.Unmarshal(data, &aux); err != nil {
		return err
	}
	p.Plan = []byte(aux.Plan)
	return nil
}

// SaveAIPlanProposal stores a draft. Nothing here can touch routines.
func (s *Store) SaveAIPlanProposal(ctx context.Context, userID, id string, conversationID *string, rationale string, plan []byte) (AIPlanProposal, error) {
	var out AIPlanProposal
	err := s.pool.QueryRow(ctx, `
		insert into ai_plan_proposals (id, user_id, conversation_id, rationale, plan)
		values ($1,$2,$3,$4,$5)
		returning id, conversation_id, status, rationale, plan, routine_id, created_at, decided_at`,
		id, userID, conversationID, rationale, plan,
	).Scan(&out.ID, &out.ConversationID, &out.Status, &out.Rationale, &out.Plan, &out.RoutineID,
		&out.CreatedAt, &out.DecidedAt)
	if err != nil {
		return AIPlanProposal{}, fmt.Errorf("store: save ai plan proposal: %w", err)
	}
	return out, nil
}

// ReplaceAIPlanProposal rewrites a draft in place. A model that calls
// propose_plan twice in one turn means "here is a better version", not "create a
// second plan", so the athlete still sees exactly one draft per turn.
func (s *Store) ReplaceAIPlanProposal(ctx context.Context, userID, id, rationale string, plan []byte) (AIPlanProposal, error) {
	tag, err := s.pool.Exec(ctx, `
		update ai_plan_proposals
		set plan = $3, rationale = $4
		where id = $1 and user_id = $2 and status = 'draft'`, id, userID, plan, rationale)
	if err != nil {
		return AIPlanProposal{}, fmt.Errorf("store: replace ai plan proposal: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return AIPlanProposal{}, ErrNotFound
	}
	return s.GetAIPlanProposal(ctx, userID, id)
}

// GetAIPlanProposal loads one proposal, scoped to its owner.
func (s *Store) GetAIPlanProposal(ctx context.Context, userID, id string) (AIPlanProposal, error) {
	var out AIPlanProposal
	err := s.pool.QueryRow(ctx, `
		select id, conversation_id, status, rationale, plan, routine_id, created_at, decided_at
		from ai_plan_proposals where id = $1 and user_id = $2`, id, userID,
	).Scan(&out.ID, &out.ConversationID, &out.Status, &out.Rationale, &out.Plan, &out.RoutineID,
		&out.CreatedAt, &out.DecidedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return AIPlanProposal{}, ErrNotFound
	}
	if err != nil {
		return AIPlanProposal{}, fmt.Errorf("store: get ai plan proposal: %w", err)
	}
	return out, nil
}

// ListAIPlanProposals returns drafts (or all) for an account.
func (s *Store) ListAIPlanProposals(ctx context.Context, userID, status string, limit int) ([]AIPlanProposal, error) {
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	rows, err := s.pool.Query(ctx, `
		select id, conversation_id, status, rationale, plan, routine_id, created_at, decided_at
		from ai_plan_proposals
		where user_id = $1 and ($2 = '' or status = $2)
		order by created_at desc limit $3`, userID, status, limit)
	if err != nil {
		return nil, fmt.Errorf("store: list ai plan proposals: %w", err)
	}
	defer rows.Close()

	out := make([]AIPlanProposal, 0, limit)
	for rows.Next() {
		var p AIPlanProposal
		if err := rows.Scan(&p.ID, &p.ConversationID, &p.Status, &p.Rationale, &p.Plan,
			&p.RoutineID, &p.CreatedAt, &p.DecidedAt); err != nil {
			return nil, fmt.Errorf("store: scan ai plan proposal: %w", err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DecideAIPlanProposal records the athlete's decision. It refuses to change a
// proposal that was already decided, so approval cannot be replayed.
func (s *Store) DecideAIPlanProposal(ctx context.Context, userID, id, status string, routineID *string) (AIPlanProposal, error) {
	tag, err := s.pool.Exec(ctx, `
		update ai_plan_proposals
		set status = $3, routine_id = coalesce($4, routine_id), decided_at = now()
		where id = $1 and user_id = $2 and status = 'draft'`, id, userID, status, routineID)
	if err != nil {
		return AIPlanProposal{}, fmt.Errorf("store: decide ai plan proposal: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return AIPlanProposal{}, ErrNotFound
	}
	return s.GetAIPlanProposal(ctx, userID, id)
}

// ---------------------------------------------------------------- goals

// Goal is an athlete's stated objective. The AI reads these; it never invents
// them and never edits them.
type Goal struct {
	ID          string     `json:"id"`
	Kind        string     `json:"kind"`
	Title       string     `json:"title"`
	TargetValue *float64   `json:"target_value"`
	TargetUnit  *string    `json:"target_unit"`
	TargetDate  *time.Time `json:"target_date"`
	Notes       *string    `json:"notes"`
	Status      string     `json:"status"`
	CreatedAt   time.Time  `json:"created_at"`
}

// ListGoals returns the account's goals.
func (s *Store) ListGoals(ctx context.Context, userID string) ([]Goal, error) {
	rows, err := s.pool.Query(ctx, `
		select id, kind, title, target_value::float8, target_unit, target_date, notes, status, created_at
		from user_goals where user_id = $1 and status = 'active'
		order by created_at`, userID)
	if err != nil {
		return nil, fmt.Errorf("store: list goals: %w", err)
	}
	defer rows.Close()

	out := make([]Goal, 0, 8)
	for rows.Next() {
		var g Goal
		if err := rows.Scan(&g.ID, &g.Kind, &g.Title, &g.TargetValue, &g.TargetUnit,
			&g.TargetDate, &g.Notes, &g.Status, &g.CreatedAt); err != nil {
			return nil, fmt.Errorf("store: scan goal: %w", err)
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// CreateGoal stores a goal.
func (s *Store) CreateGoal(ctx context.Context, userID, id string, g Goal) (Goal, error) {
	var out Goal
	err := s.pool.QueryRow(ctx, `
		insert into user_goals (id, user_id, kind, title, target_value, target_unit, target_date, notes)
		values ($1,$2,$3,$4,$5,$6,$7,$8)
		returning id, kind, title, target_value::float8, target_unit, target_date, notes, status, created_at`,
		id, userID, g.Kind, g.Title, g.TargetValue, g.TargetUnit, g.TargetDate, g.Notes,
	).Scan(&out.ID, &out.Kind, &out.Title, &out.TargetValue, &out.TargetUnit,
		&out.TargetDate, &out.Notes, &out.Status, &out.CreatedAt)
	if err != nil {
		return Goal{}, fmt.Errorf("store: create goal: %w", err)
	}
	return out, nil
}

// DeleteGoal removes a goal.
func (s *Store) DeleteGoal(ctx context.Context, userID, id string) error {
	tag, err := s.pool.Exec(ctx, `delete from user_goals where id = $1 and user_id = $2`, id, userID)
	if err != nil {
		return fmt.Errorf("store: delete goal: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}
