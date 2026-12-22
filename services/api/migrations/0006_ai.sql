-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Phase 6: AI coaching layer.
--
-- The model never reads these tables directly: it can only call the tools
-- declared in services/api/internal/service/ai_tools.go, which run parameterised
-- queries scoped to the session's user id. See docs/ai.md.

create table ai_settings (
  user_id             uuid primary key references users(id) on delete cascade,
  provider            text not null
                      check (provider in ('openai', 'anthropic', 'google', 'openrouter', 'opencode', 'custom')),
  base_url            text not null,
  model               text not null,
  -- Envelope-encrypted with the instance key; AAD binds user id and purpose.
  api_key_enc         bytea not null,
  key_id              text not null,
  key_last4           text,
  max_output_tokens   int not null default 1024
                      check (max_output_tokens between 64 and 8192),
  request_timeout_ms  int not null default 20000
                      check (request_timeout_ms between 1000 and 120000),
  temperature         numeric(3, 2) not null default 0.30
                      check (temperature >= 0 and temperature <= 2),
  -- Capabilities observed by the last probe, never assumed from the vendor.
  capabilities        jsonb not null default '{}'::jsonb,
  status              text not null default 'unverified'
                      check (status in ('unverified', 'ok', 'needs_key', 'error')),
  last_error          text,
  last_checked_at     timestamptz,
  created_at          timestamptz not null default now(),
  updated_at          timestamptz not null default now()
);

create table ai_conversations (
  id         uuid primary key default gen_random_uuid(),
  user_id    uuid not null references users(id) on delete cascade,
  title      text not null default 'New conversation',
  created_at timestamptz not null default now(),
  updated_at timestamptz not null default now()
);
create index ai_conversations_recent on ai_conversations (user_id, updated_at desc);

create table ai_messages (
  id              uuid primary key default gen_random_uuid(),
  conversation_id uuid not null references ai_conversations(id) on delete cascade,
  user_id         uuid not null references users(id) on delete cascade,
  role            text not null check (role in ('user', 'assistant')),
  content         text not null default '',
  -- Tool calls made while producing this assistant message: name, arguments and
  -- row count. Never the rows themselves, so the transcript stays small.
  citations       jsonb not null default '[]'::jsonb,
  provider        text,
  model           text,
  input_tokens    int,
  output_tokens   int,
  created_at      timestamptz not null default now()
);
create index ai_messages_thread on ai_messages (conversation_id, created_at);

create table ai_runs (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid not null references users(id) on delete cascade,
  conversation_id uuid references ai_conversations(id) on delete set null,
  kind            text not null check (kind in ('chat', 'report', 'probe')),
  provider        text not null,
  model           text not null,
  prompt_version  text not null,
  capabilities    jsonb not null default '{}'::jsonb,
  status          text not null check (status in ('running', 'succeeded', 'failed', 'refused')),
  error_code      text,
  error_detail    text,
  tool_calls      int not null default 0,
  input_tokens    int not null default 0,
  output_tokens   int not null default 0,
  started_at      timestamptz not null default now(),
  finished_at     timestamptz
);
create index ai_runs_budget on ai_runs (user_id, started_at desc);

create table ai_reports (
  id               uuid primary key default gen_random_uuid(),
  user_id          uuid not null references users(id) on delete cascade,
  period_kind      text not null check (period_kind in ('week', 'month')),
  period_start     date not null,
  period_end       date not null,
  status           text not null check (status in ('succeeded', 'failed')),
  -- The deterministic input the narrative is allowed to talk about.
  metrics          jsonb not null default '{}'::jsonb,
  narrative        text,
  narrative_source text check (narrative_source in ('model', 'template')),
  provider         text,
  model            text,
  error_code       text,
  created_at       timestamptz not null default now(),
  unique (user_id, period_kind, period_start)
);
create index ai_reports_recent on ai_reports (user_id, created_at desc);

create table ai_plan_proposals (
  id              uuid primary key default gen_random_uuid(),
  user_id         uuid not null references users(id) on delete cascade,
  conversation_id uuid references ai_conversations(id) on delete set null,
  status          text not null default 'draft'
                  check (status in ('draft', 'approved', 'discarded')),
  rationale       text not null default '',
  plan            jsonb not null,
  routine_id      uuid references routines(id) on delete set null,
  created_at      timestamptz not null default now(),
  decided_at      timestamptz
);
create index ai_plan_proposals_recent on ai_plan_proposals (user_id, created_at desc);

create table user_goals (
  id           uuid primary key default gen_random_uuid(),
  user_id      uuid not null references users(id) on delete cascade,
  kind         text not null
               check (kind in ('strength', 'endurance', 'bodyweight', 'consistency', 'recovery')),
  title        text not null,
  target_value numeric,
  target_unit  text,
  target_date  date,
  notes        text,
  status       text not null default 'active'
               check (status in ('active', 'achieved', 'dropped')),
  created_at   timestamptz not null default now(),
  updated_at   timestamptz not null default now()
);
create index user_goals_active on user_goals (user_id) where status = 'active';
