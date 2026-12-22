# Phase 0 Decisions

| | |
|---|---|
| **Status** | **Accepted.** These decisions are binding for Phase 2 onward and are incorporated into [product-requirements.md](./product-requirements.md), [architecture.md](./architecture.md), [data-model.md](./data-model.md), [security.md](./security.md), and [licensing.md](./licensing.md). |
| **Date** | 2026-10-27 |
| **Supersedes** | The open questions Q1, Q2, Q3, Q4 and Q7 in [product-requirements.md](./product-requirements.md#10-unresolved-questions) |
| **Phase 0 gate** | Met — see §6 |

---

## D1 — Multi-user application, one Garmin account per user

**Decision.** FitOS is a **multi-user** application. Users register, authenticate, and own their data. Each user may connect **one** Garmin account by supplying their own Garmin Personal API key. The integration layer is designed so that multiple connections per user can be added later without redesign.

### Consequences

| Area | Consequence |
|---|---|
| Identity | Self-service registration (mode-controlled), per-user roles (`owner` = instance administrator, `member`), per-user sessions |
| Ownership | Every user-owned row carries `user_id`. Authorization is enforced in the repository/service layer from the session, never from a request parameter |
| Isolation | Cross-user reads must return `404`, not `403` (no existence oracle). Tested route-by-route |
| Garmin credentials | One active connection per user in v1; the schema carries `provider` and a partial unique index on the active connection so a second provider/account is additive |
| Keys at rest | Envelope encryption with the user id and column name in the AAD, so a ciphertext copied to another user's row cannot be decrypted |
| Registration abuse | Registration mode is a flag (`open` / `invite` / `closed`); the production default is `invite`. Open registration must be an explicit choice |
| Deletion | Deleting a user cascades to all owned data (FK `on delete cascade`), and the audit log retains only an actor-less record |

### Important Garmin restriction (carried verbatim in intent)

Multi-user capability **is not** permission to operate a commercial or public Garmin integration. Garmin's Personal API is documented as intended for an individual's own data and "not intended for commercial applications serving multiple end users." Therefore:

- The Garmin integration ships **behind a feature flag** (`GARMIN_ENABLED`, default `false`).
- A second flag (`GARMIN_ALLOW_MULTI_USER`, default `false`) must be explicitly enabled before any non-owner account can create a connection.
- Production use is restricted to the scope Garmin's terms permit, pending D4.

---

## D2 — Licence: AGPL-3.0-or-later

**Decision.** FitOS is licensed **AGPL-3.0-or-later**.

| Requirement | Implementation |
|---|---|
| Licence file at repo root | `LICENSE` (verbatim AGPL-3.0) |
| Source-file notices | SPDX identifier `AGPL-3.0-or-later` in new source files where the language supports comments |
| Third-party inventory | [licensing.md](./licensing.md) §4, kept current per dependency |
| Copied/adapted code reviewed independently | [licensing.md](./licensing.md) §3 clean-room policy |
| Assets are not assumed to inherit the code licence | [licensing.md](./licensing.md) §5 — no third-party exercise media, ever |
| Dependency compatibility | Every dependency in §4 is AGPL-compatible; no GPL-only or AGPL-only runtime dependency is planned |
| Network-source obligation | Documented below and in `README.md`: if you run a **modified** FitOS as a network service, you must offer the corresponding source to its users |

### AGPL network obligation, stated plainly

> If you modify FitOS and make it available to users over a network, AGPL-3.0 §13 requires you to offer those users the Corresponding Source of your modified version. Running an unmodified FitOS imposes no such obligation on you as an operator.

### Reuse rule

openGym remains a **product and workflow reference only**. No code, exercise text, or media may be copied unless a specific, documented legal review concludes that reuse is permissible — which, for the Gym visual media, it is not ([licensing.md](./licensing.md) §5.3).

---

## D3 — Pluggable, OpenAI-compatible AI architecture

**Decision.** AI is accessed through an internal provider interface. The first adapter speaks the **OpenAI-compatible Chat Completions** contract; specialised adapters are added only when a required provider is not compatible.

### Configuration (server-side only)

| Setting | Notes |
|---|---|
| `AI_PROVIDER_KIND` | `openai_compatible` (v1); `anthropic` etc. later |
| `AI_BASE_URL` | e.g. `https://api.openai.com/v1`, `https://openrouter.ai/api/v1`, `http://ollama:11434/v1` |
| `AI_API_KEY` | Envelope-encrypted at rest; **never** returned to a browser |
| `AI_MODEL` | Model identifier |
| `AI_ORG_ID` / `AI_PROJECT_ID` | Optional, passed through where supported |
| `AI_TIMEOUT` | Per-request timeout, default 20 s |
| `AI_MAX_OUTPUT_TOKENS` | Default 2,048 |
| `AI_EXTRA_HEADERS` | Optional provider-specific headers (e.g. OpenRouter attribution) |

### Capability model

OpenAI compatibility is a **preferred contract, not a guarantee**. The provider interface therefore exposes capabilities rather than assuming them:

```go
type Capabilities struct {
    Streaming       bool
    ToolCalling     bool
    StructuredOutput bool
    JSONMode        bool
    MaxContextTokens int
    MaxOutputTokens  int
}

type Provider interface {
    Name() string
    Capabilities() Capabilities
    Chat(ctx context.Context, req ChatRequest) (ChatResponse, error)
    Stream(ctx context.Context, req ChatRequest) (<-chan Chunk, error)
}
```

Rules:

- Capabilities are **configured or probed**, never inferred from the base URL.
- A feature that needs tool calling (the AI coach, plan proposals) is **disabled with a clear message** when `Capabilities.ToolCalling` is false — never silently degrading into a fake agent.
- Timeouts, rate limits (`429` + `Retry-After`), and provider errors are normalised into three internal error kinds: `timeout`, `rate_limited`, `provider_error`.
- Every AI tool enforces user ownership; there is no arbitrary SQL execution path ([architecture.md](./architecture.md) §7.3).

---

## D4 — Garmin terms review: blocker, and conservative defaults until resolved

**Decision.** Do **not** assume permission to persist raw Garmin payloads, FIT files, or historical data until the applicable terms have been reviewed.

### Until the review is complete

| Rule | Default |
|---|---|
| Raw Garmin response persistence | **Disabled** (`GARMIN_RAW_RETENTION_DAYS=0`) |
| FIT file persistence | Disabled |
| Payload handling | Streamed/decoded in memory; only the normalised fields FitOS needs are persisted |
| Logging | Never log payloads, keys, tokens, or health values; only status, duration, byte count, endpoint name |
| Garmin feature availability | `GARMIN_ENABLED=false` by default; non-owner users blocked unless `GARMIN_ALLOW_MULTI_USER=true` |
| Normalised data | Treated as **still subject to Garmin's terms** — normalisation is not a loophole |

### The review itself

A `docs/garmin-terms-review.md` must exist before Garmin sync is enabled for any real user, recording:

1. The terms and API agreement in force, with the date retrieved.
2. Whether storage of responses, FIT files, derived metrics and historical ranges is permitted.
3. Whether multi-user, household, or only strictly personal use is permitted.
4. The retention values the terms imply.
5. Who reviewed it and what changed as a result.

**Tracked as:** [licensing.md](./licensing.md) L-04 (blocking), [implementation-plan.md](./implementation-plan.md) Phase 3 deliverable 3.12, [security.md](./security.md) R-03.

If the terms require zero retention, the defaults above already satisfy that; if they forbid the proposed multi-user use entirely, that use is not enabled without the required authorisation.

---

## D5 — Feature flags are the control surface for both risk areas

| Flag | Default | Effect |
|---|---|---|
| `GARMIN_ENABLED` | `false` | Master switch for the whole Garmin subsystem |
| `GARMIN_ALLOW_MULTI_USER` | `false` | Permit non-owner accounts to create connections |
| `GARMIN_RAW_RETENTION_DAYS` | `0` | Archive raw payloads; `0` = discard after mapping |
| `AI_ENABLED` | `false` | Master switch for chat, reports, proposals |
| `AI_ALLOW_PER_USER_KEYS` | `false` | Whether users (not just the owner) may supply their own provider key |
| `REGISTRATION_MODE` | `invite` | `open` / `invite` / `closed` |

Every flag is validated at startup; a production instance with `AI_ENABLED=true` and no `AI_API_KEY` fails to boot rather than failing at first use.

---

## D6 — Phase 0 acceptance criteria

| # | Criterion | Evidence |
|---|---|---|
| 0-1 | Multi-user data ownership model documented | [data-model.md](./data-model.md) §3, [security.md](./security.md) §3.4 |
| 0-2 | One-Garmin-connection-per-user design documented, with a path to many | [data-model.md](./data-model.md) §8 (`provider`, partial unique index), D1 above |
| 0-3 | AGPL-3.0-or-later established as the project licence | `LICENSE` at repo root; [licensing.md](./licensing.md) §2 |
| 0-4 | AI provider abstraction and capability model documented | D3 above; [architecture.md](./architecture.md) §7.7 |
| 0-5 | Garmin terms-review blocker explicitly tracked | D4 above; licensing L-04; implementation plan 3.12 |
| 0-6 | Raw-payload retention defaults to disabled | D4; [architecture.md](./architecture.md) §6.2 |
| 0-7 | Security boundaries and feature flags documented | D5; [security.md](./security.md) §3.4, §7.5 |
| 0-8 | No implementation assumes Garmin access permits a public multi-user service | D1 restriction; startup validation |

**Phase 0 is complete.** Phase 2 may proceed.

---

## D7 — What changed in the earlier documents

| Document | Change |
|---|---|
| [product-requirements.md](./product-requirements.md) | E1 rewritten as multi-user; personas extended; feature matrix row for multi-user/roles; Q1–Q4 and Q7 answered; flags added to scope |
| [architecture.md](./architecture.md) | Context diagram is multi-user; ADR-005/009 refined; ADR-011 (user isolation), ADR-012 (AI capability negotiation), ADR-013 (Garmin flag + zero retention) added |
| [data-model.md](./data-model.md) | `users.role`, `invites`, `garmin_connections.provider` + partial unique index, retention default 0, cascade rules |
| [security.md](./security.md) | New §3.4 multi-user isolation; registration controls; per-user AAD; revised threat entries |
| [licensing.md](./licensing.md) | LC-6 resolved to AGPL-3.0-or-later |
| [implementation-plan.md](./implementation-plan.md) | Phase 0 marked complete; Phase 2 scope aligned to the built foundation |
