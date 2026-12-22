# Agent API — giving Hermes (or any external agent) access to your data

| | |
|---|---|
| **Status** | Implemented in Phase 7. Verified by `internal/httpapi/integration_agent_test.go`. |
| **Schema** | [`0007_api_tokens.sql`](../services/api/migrations/0007_api_tokens.sql) |
| **UI** | Settings → *Agent access* |

## 1. Do not hand over the database

A Postgres credential gives an agent everything: every account's rows, the Garmin
ciphertexts, the AI keys, the ability to `DROP TABLE`, and no record of what it
read. It also breaks the moment a migration renames a column, and it cannot be
scoped to one athlete.

FitOS already has an HTTP API that enforces ownership on every query. The only
thing an external agent lacked was a way to authenticate without a browser
session, so this phase adds **personal access tokens** for exactly that.

| Option | Verdict |
|---|---|
| Database credential | No. Unscoped, unauditable, breaks on migration, exposes other accounts. |
| Long-lived browser session cookie | No. Tied to a browser, cannot be scoped, no revocation list. |
| **Personal access token over the existing API** | **Yes.** Scoped, revocable, hashed at rest, same authorization path as the app. |
| MCP server | A later option, if an agent speaks MCP natively. It would wrap these same endpoints. |

## 2. Creating a token

Settings → **Agent access** → name it after the agent (`hermes`), pick a scope,
optionally an expiry, and create it.

The clear token is shown **once**:

```
fitos_9f2c…            (also: only the last four characters are stored)
```

Rules enforced in code:

- Only the SHA-256 digest is stored; the column is unique, so a duplicate cannot exist.
- `read` covers `GET`. `write` covers every other method, and implies `read`.
- Revocation is immediate (the row is marked, not deleted, so the audit trail survives).
- Expiry is honoured on lookup; an expired token is a plain `401`.
- At most **20 active tokens** per account.
- **A token can never mint, list or revoke tokens** (`403 session_required`). Otherwise
  one leaked token becomes permanent access. Token management is browser-only.

## 3. Calling the API

```bash
export FITOS_TOKEN="fitos_…"
export FITOS_BASE="https://fitos.example.com"

# Last four weeks of training, running, recovery and body weight
curl -s -H "Authorization: Bearer $FITOS_TOKEN" \
  "$FITOS_BASE/api/v1/stats/analytics?weeks=4&months=2" | jq

# Recent workouts
curl -s -H "Authorization: Bearer $FITOS_TOKEN" \
  "$FITOS_BASE/api/v1/workouts?limit=10" | jq

# Goals (read)
curl -s -H "Authorization: Bearer $FITOS_TOKEN" "$FITOS_BASE/api/v1/goals" | jq
```

Notes:

- No `Origin` header and no CSRF token are needed: those protect browser
  sessions, and a bearer token cannot be sent by a browser on its own.
- If both a cookie and a bearer token are present, **the token wins** — a request
  is either a session or a token, never a blend.
- Errors are RFC 9457 problem documents (`application/problem+json`) with a stable
  `code` field, e.g. `authentication_required`, `insufficient_scope`.
- `429` means a rate limit; the auth endpoints are throttled per IP.

## 4. Endpoints worth wiring into an agent

All are `GET` unless marked. Every response is scoped to the token's owner.

| Purpose | Endpoint |
|---|---|
| Everything the dashboard shows (running, strength, sleep, HRV, weight, active days) | `/api/v1/stats/analytics?weeks=&months=` |
| This week, totals, latest weight, best lifts | `/api/v1/stats/overview` |
| Personal records (best estimated 1RM per exercise) | `/api/v1/stats/records` |
| Progression for one exercise | `/api/v1/stats/progression?exercise_id=&from=&to=` |
| Weekly consistency | `/api/v1/stats/consistency?weeks=` |
| Workout list / one workout | `/api/v1/workouts`, `/api/v1/workouts/{id}` |
| Start a workout (**write**) | `POST /api/v1/workouts` |
| Calendar and schedule | `/api/v1/calendar?from=&to=`, `/api/v1/schedule` |
| Routines | `/api/v1/routines`, `/api/v1/routines/{id}` |
| Exercise catalogue | `/api/v1/exercises?search=` |
| Body weight (read / add / delete) | `/api/v1/bodyweight`, `POST`, `DELETE /{id}` |
| Goals (read / add / delete) | `/api/v1/goals`, `POST`, `DELETE /{id}` |
| AI reports and conversations | `/api/v1/ai/reports`, `/api/v1/ai/conversations` |

`GET /api/v1/config` is public and returns feature flags (`garmin_enabled`,
`ai_enabled`), useful for an agent that wants to know what exists.

## 5. What an agent should know about the numbers

- Running distance, duration, elevation and heart rate are **Garmin's**; pace and
  strength volume are **FitOS calculations**. The `sources` map in
  `/stats/analytics` says which is which — see [analytics.md](./analytics.md).
- A `null` means *not measured*, never zero. An empty week is a real empty week.
- Buckets are keyed on the athlete's own time zone and week start.
- Nothing in this API is medical advice, and no endpoint produces a diagnosis.

## 6. If you would rather run the coach from Hermes

The AI endpoints are on the same API, so a `write` token can hold a conversation
with FitOS's own coach and read its cited answers:

```bash
curl -s -X POST -H "Authorization: Bearer $FITOS_TOKEN" -H "Content-Type: application/json" \
  -d '{"message":"How did the last 30 days go?"}' \
  "$FITOS_BASE/api/v1/ai/conversations" | jq '.message.content'
```

Two caveats worth knowing before you build on it:

1. The answer is produced by the provider **you** configured in FitOS, and it
   spends your token budget.
2. It is a one-shot request: there is no streaming, so a slow provider makes the
   call slow.

For an agent that already has its own model (Hermes), the read endpoints above are
usually the better fit: give Hermes the token, let it fetch
`/stats/analytics` and `/stats/records`, and let *its* model do the reasoning. That
keeps one model in the loop instead of two.

## 7. Known limitations

- **No per-endpoint scopes.** Two scopes (`read`, `write`) are deliberately coarse;
  there is no "goals only" token.
- **No token rotation flow.** Revoke and create a new one; the list makes it easy
  to see which is which.
- **`last_used_at` is written at most once a minute**, so a very short-lived token
  may show `never used` even though it worked.
- **No CORS.** The API is not meant to be called from a browser on another origin,
  so an agent must run server-side. This is intentional: token-in-browser would
  make the token reachable by any script on the page.
- **No MCP server.** If Hermes speaks MCP and you want it to discover FitOS tools
  automatically, that is a separate, additive piece of work.
