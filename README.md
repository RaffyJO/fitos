# FitOS

A self-hosted training record that spans the barbell and the watch.

FitOS combines strength training, endurance and recovery data from Garmin Connect,
and an AI layer that narrates numbers it computed itself. It runs on one small VPS
with Docker Compose.

> **Status: Phase 4 — Garmin ingestion.** Accounts, routines, scheduling, logging,
> history, progression, body weight and Garmin synchronisation work end to end.
> Garmin is **off by default** and gated on its terms review. AI is **not
> implemented**. This is not a production-ready release.

## What works today

| Area | State |
|---|---|
| Multi-user accounts, roles, invites | Implemented |
| Sessions, CSRF, logout-everywhere, login throttling | Implemented |
| Exercise library (26 seeded, searchable) | Implemented |
| Routine builder: days, ordered exercises, set/rep/load targets, versioned edits | Implemented |
| Weekly plan, rotation, per-date overrides | Implemented |
| Session logging: warm-ups, working/drop/AMRAP/timed sets, RIR or RPE, bodyweight loads | Implemented |
| Past-session editing with recomputed volume, 1RM and records | Implemented |
| Session timer: server-owned clock, pause/resume, one live session | Implemented — [docs/workout-timer.md](./docs/workout-timer.md) |
| Post-workout summary: duration, volume, muscle split, records | Implemented |
| Share cards: canvas PNG, 3 templates × 2 themes × 3 sizes | Implemented (2 templates from the spec not built) |
| Dashboard, calendar, history, progression, body weight | Implemented |
| Garmin: token lifecycle, activities + laps, daily health, sleep, HRV, weight | Implemented, `GARMIN_ENABLED=false` by default |
| Garmin: background worker, checkpoints, backfill, audit trail | Implemented |
| AI chat, reports, plan proposals | Implemented, needs a provider key in Settings — [docs/ai.md](./docs/ai.md) |
| Agent access: scoped personal access tokens over the same API | Implemented — [docs/agent-api.md](./docs/agent-api.md) |

## Quick start

```sh
git clone <this repo> fitos && cd fitos

# Generates .env with random secrets (never commit it)
powershell -ExecutionPolicy Bypass -File ./scripts/init-env.ps1   # Windows
sh ./scripts/init-env.sh                                          # Linux / macOS

docker compose -f compose.dev.yml up --build
```

Then open <http://localhost:5173>. The **first account created becomes the instance
owner**; later accounts are members (open registration by default in development).

To stop: `docker compose -f compose.dev.yml down`. To wipe the database too, add `-v`.

### Running without Docker

```sh
# Postgres on localhost:5432, then:
cd services/api
DATABASE_URL='postgres://fitos:<password>@localhost:5432/fitos?sslmode=disable' \
SESSION_SECRET='<32+ random bytes>' PUBLIC_URL='http://localhost:5173' \
go run ./cmd/api migrate
DATABASE_URL=... SESSION_SECRET=... go run ./cmd/api

cd apps/web && npm install && npm run dev
```

## Repository layout

```
apps/web/           React 19 + Vite + TypeScript + Tailwind v4
services/api/       Go + Gin API, embedded SQL migrations, OpenAPI contract
  cmd/api/          the only binary: serve, migrate, version, healthcheck
  internal/         config, crypto, migrate, store, service, httpapi
  migrations/       forward-only, checksummed, embedded
docs/               product, architecture, data model, security, licensing, plan
compose.dev.yml     Postgres + API + SPA on one origin
```

## Garmin Connect

Garmin ingestion is implemented against the **Personal API** and is **off by
default**. The verified contract — every endpoint, parameter, schema and
limitation — is recorded in [docs/garmin-integration.md](docs/garmin-integration.md)
before any code was written.

To enable it on your own instance:

```sh
# .env
GARMIN_ENABLED=true
ENCRYPTION_KEY=<openssl rand -base64 32>   # seals the key at rest
# GARMIN_ALLOW_MULTI_USER=true             # only if members may connect their own account
```

Create a key at Garmin Connect → Settings → Personal API Key, then paste it in
**Settings → Garmin Connect**. FitOS verifies it with a real token exchange
before storing it encrypted; the key never returns to the browser.

What the worker does: incremental sync every 30 minutes, a bounded backfill on
request, idempotent upserts keyed on `(user_id, activity_id)` and the metric
date, and an audited run record with per-resource counters. A partial failure
keeps what succeeded and resumes from the last good checkpoint.

A local stub is included for development:

```sh
node scripts/mock-garmin.mjs        # synthetic payloads, no Garmin account
GARMIN_ENABLED=true GARMIN_BASE_URL=http://host.docker.internal:9099
```

## Metric definitions

Two rules decide every number in the product. They are implemented once, in
`services/api/internal/domain/training`, and mirrored on the client only for the
live preview while typing.

- **Volume** = effective load × reps, over **working, drop and AMRAP** sets only.
  Warm-ups and timed holds contribute zero. For bodyweight movements the effective
  load is bodyweight + added load.
- **Estimated 1RM** (Epley) = `weight × (1 + reps ÷ 30)`, clamped to `weight × 1.4`
  and flagged unreliable above 12 reps. A single rep returns the load itself.

Records and progression are computed from the sets on read, so correcting an old
session corrects every dependent number — there is no ledger to fall out of sync.

## Make targets (commands)

| Command | Purpose |
|---|---|
| `docker compose -f compose.dev.yml up --build` | Full stack (db, api, worker, web) |
| `cd services/api && go test ./...` | API tests (integration tests need `TEST_DATABASE_URL`) |
| `cd apps/web && npm test` | Frontend tests |
| `cd apps/web && npm run build` | Typecheck + production bundle |
| `docker compose -f compose.dev.yml exec api /fitos-api migrate` | Apply migrations |
| `docker compose -f compose.dev.yml logs -f worker` | Follow background jobs |
| `curl localhost:8080/healthz` | Liveness |
| `curl localhost:8080/readyz` | Readiness (checks the database) |

Integration tests are skipped unless a database is available:

```sh
docker compose -f compose.dev.yml up -d db
cd services/api
TEST_DATABASE_URL='postgres://fitos:<password>@localhost:5432/fitos?sslmode=disable' go test ./...
```

## Configuration

Every setting is an environment variable, validated at startup. See [`.env.example`](.env.example).
The process refuses to start with an invalid configuration rather than failing later.

Key flags: `REGISTRATION_MODE` (`open` / `invite` / `closed`), `GARMIN_ENABLED`,
`AI_ENABLED` (both false and unimplemented), `TRUSTED_PROXIES`.

## Security posture

- Argon2id passwords (64 MiB, 3 passes), server-side sessions, HttpOnly + SameSite cookies.
- CSRF double-submit plus strict Origin checking on every state-changing request.
- Every user-owned query is scoped by the session's user id; cross-user access returns 404.
- Secrets are redacted from logs; audit rows store hashed IPs.
- The API container is distroless and runs as a non-root user.

Details and the residual-risk register: [docs/security.md](docs/security.md).

## Documentation

| Document | Contents |
|---|---|
| [docs/repository-audit.md](docs/repository-audit.md) | Reference-product audit and the Garmin API audit |
| [docs/product-requirements.md](docs/product-requirements.md) | Scope, acceptance criteria, design system |
| [docs/architecture.md](docs/architecture.md) | Containers, ingestion, AI design, ADRs |
| [docs/data-model.md](docs/data-model.md) | Schema and growth estimates |
| [docs/security.md](docs/security.md) | Threat model and controls |
| [docs/licensing.md](docs/licensing.md) | Licences, asset rules, clean-room policy |
| [docs/implementation-plan.md](docs/implementation-plan.md) | Phases and exit gates |
| [docs/decisions.md](docs/decisions.md) | Phase 0 decisions |
| [docs/analytics.md](docs/analytics.md) | Dashboard metric definitions, time zone policy, provenance |
| [docs/garmin-integration.md](docs/garmin-integration.md) | Verified Garmin API contract and measured limits |
| [docs/ai.md](docs/ai.md) | AI providers, tools, safety properties, report verification |
| [docs/agent-api.md](docs/agent-api.md) | Personal access tokens, the agent-facing endpoints, and why not to share the database |
| [docs/workout-timer.md](docs/workout-timer.md) | Timer lifecycle, summary rules, share card limits |

## Licence

**AGPL-3.0-or-later.** See [LICENSE](LICENSE).

If you run a **modified** FitOS as a network service, AGPL-3.0 §13 requires you to
offer its users the Corresponding Source of your modified version. Running an
unmodified FitOS imposes no such obligation.

The exercise catalogue is original text written for this project. No third-party
exercise media is bundled. "Garmin" and "Garmin Connect" are trademarks of Garmin
Ltd.; FitOS is not affiliated with or endorsed by Garmin.
