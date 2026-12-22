-- SPDX-License-Identifier: AGPL-3.0-or-later

-- Phase 7: personal access tokens, so an external agent (Hermes, a script, a
-- phone shortcut) can read an account's data over the same HTTP API as the app,
-- without a database credential and without a browser session.
--
-- A token is scoped, hashed with SHA-256 and never stored in clear text. Scopes
-- are deliberately coarse: `read` covers GET, `write` covers everything else.
-- See docs/agent-api.md.

create table api_tokens (
  id          uuid primary key default gen_random_uuid(),
  user_id     uuid not null references users(id) on delete cascade,
  name        text not null,
  token_hash  bytea not null unique,
  token_last4 text not null,
  scopes      text[] not null default '{read}',
  created_at  timestamptz not null default now(),
  last_used_at timestamptz,
  expires_at  timestamptz,
  revoked_at  timestamptz,
  constraint api_tokens_scopes_known check (scopes <@ array['read', 'write']::text[])
);

create index api_tokens_owner on api_tokens (user_id, created_at desc);

-- A token is looked up by hash on every request, so the unique index above is the
-- access path. Revoked and expired tokens stay for the audit trail.
