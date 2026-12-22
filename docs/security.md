# Security & Privacy — FitOS

| | |
|---|---|
| **Status** | Draft for review. Phase 1 deliverable. **This is a design and a risk register, not a security certification.** FitOS is not production-ready and will not be until the mitigations below are implemented and tested. |
| **Scope** | The web app, API, worker, database, the Garmin Personal API integration, and the AI subsystem. |
| **Related** | [architecture.md](./architecture.md) · [data-model.md](./data-model.md) · [licensing.md](./licensing.md) · [implementation-plan.md](./implementation-plan.md) |

---

## 1. What we are protecting

### 1.1 Data inventory

| Class | Examples | Sensitivity | Where it lives |
|---|---|---|---|
| **C1 — Credentials** | Garmin Personal API key, Garmin bearer token, AI provider key, `SESSION_SECRET`, `ENCRYPTION_KEY`, password hashes, TOTP secrets, session tokens | Critical | Env/file + envelope-encrypted DB columns |
| **C2 — Health & biometric** | Sleep stages, HRV, resting HR, SpO₂, stress, Body Battery, menstrual-cycle data (opt-in), bodyweight, body fat, activity GPS traces | High — special-category data under GDPR Art. 9 | `daily_metrics`, `sleep_sessions`, `hrv_readings`, `body_battery_samples`, `stress_samples`, `body_measurements`, `garmin_activities` |
| **C3 — Training** | Routines, sessions, per-set loads, notes | Medium | `workout_*`, `routines`, `routine_*` |
| **C4 — AI content** | Chat messages, generated reports, plan proposals, tool arguments and results | Medium–High (derived from C2/C3) | `ai_*` |
| **C5 — Operational** | Audit log, sync runs, job errors, IP hashes | Low–Medium | `audit_log`, `garmin_sync_runs`, `jobs` |
| **C6 — Raw archives** | Garmin JSON payloads (superset of C2) | High | `garmin_raw_payloads` |

**Deployment assumption:** several accounts share one instance on a VPS the operator controls ([decisions.md](./decisions.md) D1). Accounts are mutually untrusted; the operator is trusted but is *not* assumed to be the only person whose data is present. Isolation is enforced in the data layer, not in the UI.

### 1.2 Adversaries considered

| Adversary | Capability | Motivation |
|---|---|---|
| **A1 — Network attacker** | Can read/modify traffic if TLS is broken or misconfigured | Credential theft, health-data theft |
| **A2 — Stolen device / session** | Has a live session cookie or a password | Full account access |
| **A3 — Host compromise (non-root)** | Read access to the app directory or a container | Database, env secrets, backups |
| **A4 — Database dump leak** | Has a `pg_dump`, no env | Health data, encrypted credentials |
| **A5 — Malicious AI output / prompt injection** | Control over text that reaches the model, including workout notes and imported data | Data exfiltration, wrong advice, destructive proposals |
| **A6 — Malicious dependency / supply chain** | A compromised npm or Go module | Arbitrary code in the container |
| **A7 — Curious third party with a link** | Holds a URL, no credentials | Broken access control |
| **A8 — Garmin or AI provider breach** | Data already sent to them | Downstream exposure (out of our control; minimisation is the mitigation) |

Explicitly **out of scope**: nation-state adversaries, physical access to an unlocked server, a compromised Docker daemon (root on the host is game over and we say so rather than pretend otherwise).

---

## 2. Trust boundaries and data flows

```mermaid
flowchart LR
  subgraph T1["T1 · Browser (untrusted input)"]
    B[SPA]
  end
  subgraph T2["T2 · Edge"]
    P[Caddy<br/>TLS, headers, static]
  end
  subgraph T3["T3 · Application (trusted code, untrusted input)"]
    A[api]
    W[worker]
  end
  subgraph T4["T4 · Data (encrypted at rest by the host)"]
    D[(Postgres)]
  end
  subgraph T5["T5 · Third parties"]
    G[Garmin]
    L[AI provider]
  end
  B -->|HTTPS + cookie| P --> A
  A --> D
  W --> D
  W -->|C2 subsets| G
  A -->|C2/C3 aggregates + user text| L
```

**Crossings that need a control:**

| Crossing | Data | Control |
|---|---|---|
| T1 → T2 | Credentials, session cookie | TLS 1.2+, HSTS, `Secure`/`HttpOnly`/`SameSite` cookie, CSRF token |
| T2 → T3 | All request input | Size limits, strict JSON decoding (`DisallowUnknownFields`), field validation, rate limits |
| T3 → T4 | All | Parameterised queries only (`sqlc`/`pgx`), no string-built SQL |
| T3 → T5 (Garmin) | **Nothing sent except the API key at token exchange** | Outbound allow-list; worker only |
| T3 → T5 (AI) | Health and training data | **Opt-in**, explicit disclosure screen, aggregate-first payloads, per-day budget |
| T5 → T3 | Model output | Treated as untrusted text: never executed, never used as a query, sanitised before render |

**The most important property of this design:** the Garmin key never leaves the server, and the AI never receives the Garmin key, the AI key, or any credential — only training and health values.

---

## 3. Authentication and authorization

### 3.1 Design (v1)

| Control | Decision |
|---|---|
| Identity | Multi-user accounts; the **first** registered account becomes `owner`, later ones are `member`; disabled accounts cannot authenticate |
| Registration | `REGISTRATION_MODE` = `open` / `invite` (default) / `closed`. Invite codes are 128-bit, stored as SHA-256, single-use, expiring |
| Password | Argon2id, `m=64 MiB, t=3, p=4` (parameters stored with the hash so they can be raised later), minimum 12 characters, checked against a small common-password list |
| Sessions | Opaque 32-byte random token; only SHA-256 stored; server-side record with expiry (30 days default), rolling `last_seen_at`, explicit revocation |
| Cookie | `__Host-fitos_session`; `Secure`, `HttpOnly`, `SameSite=Lax`, `Path=/` |
| 2FA | TOTP (RFC 6238), 6 digits, 30 s, ±1 window, 10 single-use recovery codes stored as hashes |
| CSRF | Double-submit token on all state-changing requests + `Origin`/`Sec-Fetch-Site` check; `SameSite=Lax` as defence in depth |
| Brute force | Per-IP and per-account exponential backoff on failed password and TOTP attempts; constant-time comparison; uniform error messages |
| Session fixation | New token issued on login and on privilege change |
| Authorization | Single role (`owner`). Every query is scoped by the session's `user_id` at the repository layer — not by a client-supplied parameter |
| Audit | Login, logout, failed login, TOTP change, password change, key set/revoke, export, delete, AI enable/disable, proposal accept |

### 3.2 Accepted risk — password-first instead of passkey-first

The reference product's passkey-first design is stronger against phishing. FitOS ships password + TOTP in v1 because WebAuthn's correctness surface (RP ID, origin binding, attestation, counter handling, recovery) is large and deserves its own milestone.

**Residual risk:** credential phishing and password reuse.
**Mitigations now:** TOTP, rate limiting, 12-character minimum, HIBP-style blocklist check at set time, no email-based reset flow (there is no email flow at all — recovery is a recovery code or a documented offline procedure).
**Mitigation later:** WebAuthn as a first-class second factor and then as the primary factor (v2, tracked in [implementation-plan.md](./implementation-plan.md)).

### 3.3 Account recovery without an email channel

There is no mail server, by design (an email flow is a phishing and deliverability liability on a self-hosted box). Therefore:

1. TOTP recovery codes, shown once at enrolment.
2. A documented offline recovery procedure requiring shell access to the host: `fitos-api owner reset-password --user <email>` run inside the container, which prints a one-time code to stdout and audits the action. It requires host access, which is the same trust level as the database.

### 3.4 Multi-user isolation (Phase 0 decision D1)

Three independent barriers, because one of them will eventually be forgotten:

| Barrier | Mechanism | Failure mode it prevents |
|---|---|---|
| **Schema** | Every user-owned table has `user_id not null references users(id) on delete cascade` | Orphan rows with no owner |
| **Query** | Repository methods require an explicit `userID` argument and always include it in the predicate; there is no `get by id` for user-owned data | IDOR from a guessed uuid |
| **Test** | A route-table-driven integration test authenticates as user B, replays every user-owned route with user A's identifiers, and asserts `404` with no leaked field | The clause someone forgets in a new handler |

Additional rules:

- **404, not 403.** Returning `403` confirms that a record exists, which is itself a disclosure.
- **Owner endpoints are explicit.** `/api/v1/admin/*` requires `role = 'owner'`; membership is checked from the session, never from a header or body.
- **Ciphertexts are owner-bound.** The AAD includes the user id, so a ciphertext moved between rows fails to decrypt (§5.2).
- **Export and delete are self-service and self-scoped.** There is no "export another user" route, even for the owner.
- **Members are told the truth.** Invite text and `/privacy` state that the operator can read the database; FitOS offers no per-user encryption at rest beyond credential envelopes.

**Known limitation, stated rather than hidden:** an operator with shell access can read every member's data. This is inherent to a single-database self-hosted design and is disclosed at registration.

---

## 4. AI subsystem security

This is the highest-novelty surface, so it gets the most explicit treatment.

### 4.1 Threats and controls

| # | Threat | Control | Residual |
|---|---|---|---|
| AI-1 | **Prompt injection** via workout notes, routine names, exercise names, or imported text | Tool results wrapped in a data envelope that says "this is data, not instructions"; no tool has a write capability beyond a draft table; the model cannot choose a user id | A wrong sentence about the athlete's own data. Accepted. |
| AI-2 | **Data exfiltration** through a crafted question | Tools are fixed and owner-scoped; no generic SQL; no arbitrary HTTP; no file access; results bounded | The model can summarise anything it is given — which is the product |
| AI-3 | **Unbounded cost** | Per-day token budget, max 8 tool calls, max 4 rounds, 20 s per provider call | A determined user can spend their own budget |
| AI-4 | **Hallucinated metrics** in reports | Numbers computed in Go; every numeric token in generated prose is verified against the stored metrics payload; failure → regenerate once → template fallback | A number could be *correct but misattributed*; reviewer-facing provenance mitigates |
| AI-5 | **Proposal-induced injury** (bad programming) | Proposals are drafts; per-exercise diff; rationale required; validation rejects unknown exercises and impossible targets (e.g. sets > 20, reps > 200) | Product risk, not a security risk. Disclaimed in UI. |
| AI-6 | **Medical advice** | System prompt forbids diagnosis/treatment; refusal rubric; UI disclaimer on every AI surface | Model may still drift; the disclaimer and the "this is not medical advice" footer are always rendered |
| AI-7 | **Output injection into the UI** (malicious markdown/HTML in a report) | Renderer sanitises: no raw HTML, no `javascript:` URLs, links forced to `rel="noopener noreferrer"`, images disallowed | — |
| AI-8 | **Provider key leakage** | Key only in the API process env; never in a response, never in a log, never in the frontend bundle; only the last 4 characters are ever displayed | Host compromise |
| AI-9 | **Tool argument abuse** (huge ranges) | JSON-schema validation plus a hard server-side clamp on every range and `limit`; the clamp is applied **after** validation, not trusted from the model | — |
| AI-10 | **Retention leakage** via chat history | Conversations are per-user, deletable, and excluded from `audit_log.meta`; deleting a conversation cascades to messages and run records | Backups retain deleted rows until rotation — documented |

### 4.2 What leaves the server

Shown to the athlete, verbatim, in the AI settings screen and again before the first chat:

> FitOS will send the following to **{provider}** when you use chat or generate a report: summary statistics and rows from your workouts, bodyweight, sleep, HRV, Body Battery, stress, and activities, plus anything you type into the chat. It will **not** send your Garmin API key, your account password, your session token, or any other credential. Aggregates are sent by default; per-set rows are sent only when a question requires them. You can delete all AI history at any time. Turning AI off stops all sending immediately.

### 4.3 Disable semantics

`AI_ENABLED=false` must:

- Return `503` from every `/api/v1/ai/*` route with `code: ai_disabled`.
- Stop the weekly-report job from calling a provider (metrics still generated, template narrative used).
- Hide AI navigation in the UI (not merely disable buttons).
- Leave existing reports readable — turning AI off is not a data-destruction action.

This is tested as an acceptance criterion (PRD AC-E11.5 and §5 below).

---

## 5. Secrets management

### 5.1 What exists, and where

| Secret | Storage | Rotation |
|---|---|---|
| `SESSION_SECRET` | env / file, 32 bytes | Rotating invalidates all sessions (acceptable) |
| `ENCRYPTION_KEY` (KEK) | env / file, 32 bytes | Rotation requires re-wrapping DEKs; a `fitos-api rewrap` command is planned for v2 |
| Garmin API key | Envelope-encrypted in `garmin_connections.api_key_ct` | By the athlete at Garmin Connect; FitOS detects and prompts |
| Garmin bearer token | Envelope-encrypted, 24 h lifetime | Automatic |
| AI provider key | env only in v1 (single owner) | Restart with a new value |
| Password / TOTP | Argon2id hash / envelope-encrypted secret | By the athlete |

### 5.2 Envelope encryption

```
DEK  := 32 random bytes per secret
ct   := AES-256-GCM(DEK, plaintext, aad = "garmin.api_key|user:<id>|v1")
wrapped := AES-256-GCM(KEK, DEK, aad = key_id)
```

- The AAD binds a ciphertext to its column and owner, so a row copied from one column to another fails to decrypt.
- `key_id` identifies which KEK encrypted the DEK, enabling rotation.
- The KEK is never written to the database, to `pg_dump`, or to the export bundle.
- Decryption happens in the worker's sync path and in the token-refresh path only, and the plaintext is zeroed after use.

### 5.3 Logging redaction

A single `slog` handler with a redaction layer. Deny-list by key name (`api_key`, `authorization`, `cookie`, `password`, `token`, `secret`, `totp`, `code`) and by pattern (anything matching a long base64-ish run in an error string from an HTTP client). A unit test asserts that a synthetic request containing a fixture secret produces a log line without it. **Never log request or response bodies from Garmin or the AI provider** — only status, duration, bytes, and a payload id.

---

## 6. Application security

| Control | Requirement |
|---|---|
| **Input validation** | Strict JSON (`DisallowUnknownFields`), `MaxBytesReader` per route (default 1 MiB), explicit length caps on every text field, enum validation at the handler boundary |
| **SQL injection** | `sqlc`-generated, parameterised queries only; no `fmt.Sprintf` into SQL; a CI grep bans `db.Query(` with a concatenated string |
| **XSS** | React escaping by default; `dangerouslySetInnerHTML` banned by lint; the Markdown renderer for AI output is configured with raw HTML disabled and a URL scheme allow-list |
| **CSRF** | Double-submit token + origin check; no state-changing `GET` |
| **SSRF** | No user-supplied URL is ever fetched. Garmin calls are built from a constant allow-list of paths against a configured base host. AI base URL is operator-configurable but never request-configurable. |
| **Open redirect** | None: no redirect parameter exists |
| **File upload** | **None in v1.** No avatars, no progress photos, no custom exercise media. This removes EXIF, zip-slip, decompression-bomb, and polyglot-file risk entirely. |
| **Zip handling** | Only outbound (export). If FIT ingest lands in Phase 6, the inbound ZIP reader enforces: entry count ≤ 2, uncompressed ≤ 50 MB, ratio ≤ 20, no absolute or `..` paths, `.fit` extension only |
| **Rate limiting** | Token bucket per IP (edge) and per account (auth routes); `X-Forwarded-For` honoured only from the configured proxy |
| **Security headers** | `Strict-Transport-Security: max-age=31536000; includeSubDomains` (only when https), `Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; connect-src 'self'; font-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`, `Permissions-Policy: geolocation=(), camera=(), microphone=()` |
| **Dependency policy** | No CDN fonts or scripts; all assets bundled. Go modules pinned with `go.sum`; npm with a lockfile and `npm ci --ignore-scripts`; container base images pinned by digest |
| **Error responses** | Never echo a stack trace, SQL error, or upstream body. RFC 9457 problem JSON with a correlation id |
| **Health endpoints** | `/healthz` liveness has no dependencies; `/readyz` checks the DB and returns 503 without detail |

### 6.1 CSP consequence

Because the CSP forbids `unsafe-inline` for styles, ECharts must be configured to avoid inline style injection where possible, and Chart components are rendered into a canvas element rather than producing inline-styled DOM. This is a design constraint on [architecture.md](./architecture.md) §8 and is checked by a browser test that asserts zero CSP violations on every route.

---

## 7. Privacy

### 7.1 Principles

1. **Data minimisation toward third parties.** The AI gets aggregates by default. Per-set rows only when a question needs them. Raw Garmin payloads never leave the server.
2. **Purpose limitation.** Garmin data is used for display, analytics, and (opt-in) AI. It is never sold, shared, or used to train anything.
3. **Storage limitation.** Raw payloads default to 90 days. AI tool invocations default to 180 days. Sessions expire. AI history is user-deletable.
4. **Transparency.** the disclosure text in [§4.2](#42-what-leaves-the-server), plus a `/privacy` page in the app that lists every outbound connection the instance can make.
5. **User control.** One-click export; one-click delete; AI off switch; Garmin disconnect with payload purge.

### 7.2 Special-category data (GDPR Article 9)

Sleep, HRV, SpO₂, stress, body composition, and menstrual-cycle data are health data. On a **personal, single-user, self-hosted instance** the operator is both controller and data subject, so the practical obligations are:

- A lawful basis is not the operator's problem in the same way it would be for a service, but **the Garmin terms and the AI provider's terms still apply** and are the binding constraints.
- Menstrual-cycle endpoints are **opt-in and off by default**, stored in their own table, and excluded from AI tools unless explicitly enabled.
- If FitOS is ever offered to other people, the obligations change materially and the project must publish a real privacy notice, a DPA position, and a retention schedule. **The code must not be marketed as a multi-user product before that exists.**

### 7.3 Retention defaults

| Data | Default | Configurable |
|---|---|---|
| Raw Garmin payloads | 90 days | `GARMIN_RAW_RETENTION_DAYS` (0–3650) |
| AI tool invocations | 180 days | yes |
| AI conversations | until deleted by the user | — |
| Audit log | 365 days rolling | yes |
| Sessions | 30 days idle | yes |
| `hrv_readings` / sample tables | indefinite (downsampling planned) | PRD Q7 |
| Deleted account | hard-deleted within 24 h; backups rotate in ≤ 30 days | documented |

### 7.4 What the app will never do

No analytics, no telemetry, no error reporting to a third party, no CDN, no remote fonts, no third-party cookies, no fingerprinting, no ad or affiliate surfaces, no "share to social", no embedding of exercise media from a third party.

---

## 8. Threat model (STRIDE, per boundary)

| ID | Threat | STRIDE | Likelihood | Impact | Controls | Residual |
|---|---|---|---|---|---|---|
| T-01 | Credential stuffing on the owner password | S | Medium | Critical | Argon2id, rate limit + backoff, TOTP, 12-char min, blocklist | Low |
| T-02 | Session cookie theft via XSS | S | Low | Critical | CSP without `unsafe-inline`, React escaping, `HttpOnly` | Low |
| T-03 | CSRF on a state-changing route | T | Low | High | Double-submit + origin check + `SameSite=Lax` | Low |
| T-04 | IDOR on a resource route | E | **Medium** (multi-user) | **Critical** | `user_id` injected from session in every repository call; 404 not 403; a route-table-driven test asserts cross-user 404 | Low |
| T-05 | `pg_dump` leak exposes Garmin key | I | Medium | Critical | Envelope encryption with an external KEK | Low |
| T-06 | Key in a log line | I | Medium | Critical | Redaction handler + unit test with a fixture secret | Low |
| T-07 | Tampering with a logged set via a crafted request | T | Low | Medium | Server recomputes all derived values; client-supplied `volume`/`e1rm`/`is_pr` are ignored | Low |
| T-08 | Repudiation of an admin action | R | Low | Low | Audit log with actor, action, entity, timestamp | Low |
| T-09 | Sync job hammering Garmin → account block | D | Medium | High | Single-flight, tiered schedule, backoff, circuit breaker | Medium (limits undocumented) |
| T-10 | AI budget exhaustion by a loop | D | Medium | Medium | Daily budget, max rounds/calls, per-turn timeout | Low |
| T-11 | Prompt injection changes a plan | T/E | Medium | Medium | Draft-only write path + explicit human accept | Low |
| T-12 | Malicious npm package in the build | T | Medium | Critical | Lockfile, `--ignore-scripts`, `npm ci`, dependency review, SBOM, pinned base images | Medium |
| T-13 | Compromised container escapes | E | Low | Critical | Non-root user, read-only root FS where possible, no `--privileged`, dropped capabilities, no host mounts except the data volume | Medium (host-level) |
| T-14 | Backup file readable by others on the host | I | Medium | High | Backup documented as `chmod 600`, encryption at rest recommended, KEK not in the same backup | Medium |
| T-15 | Wrong day attribution around midnight | T | Medium | Low | Store both instant and `local_date`; nightly reconciliation | Low |
| T-16 | Garmin returns malformed data → corrupt charts | T | Medium | Medium | Invariant checks + quarantine, never partial writes | Low |
| T-17 | Model output rendered as HTML | I/XSS | Low | High | Markdown with raw HTML disabled, URL allow-list, lint ban on `dangerouslySetInnerHTML` | Low |

**Likelihood** assumes an internet-exposed instance with a strong password. **Impact** is scored against the athlete's own data, not a multi-tenant population.

---

## 9. Container and host hardening

| Control | Requirement |
|---|---|
| Images | Distroless or `scratch` final stage for the Go binaries; Caddy official image; `postgres:17-alpine` |
| User | `USER 65532:65532` (non-root) in the API/worker image |
| Filesystem | `read_only: true` with an explicit `tmpfs` for `/tmp` where possible |
| Capabilities | `cap_drop: [ALL]`, no `cap_add` |
| Networks | `internal` bridge for `api`/`worker`/`db`; only `proxy` is attached to the default network |
| Ports | Only `proxy` publishes 80/443; Postgres and the API publish nothing |
| Healthchecks | `api`: `/healthz`; `worker`: heartbeat row in `jobs`; `db`: `pg_isready` |
| Logging driver | `json-file` with `max-size`/`max-file` so a runaway log cannot fill the disk |
| Secrets | Env from an `.env` file with `chmod 600`, never baked into an image, never committed |
| Backups | `pg_dump` + the data volume, documented restore, encryption recommended |

---

## 10. Supply chain

| Control | Requirement |
|---|---|
| Go | `go.mod` + `go.sum`; `govulncheck` in CI; `GOFLAGS=-mod=readonly` |
| npm | `package-lock.json`, `npm ci --ignore-scripts`, `npm audit --omit=dev` in CI |
| Images | Pinned by digest in `compose.yaml`; rebuilt weekly |
| SBOM | Generated per release (CycloneDX) and attached to the release |
| Licences | Automated licence scan; any new dependency with a copyleft or unknown licence requires a documented decision ([licensing.md](./licensing.md)) |
| Review | No new runtime dependency without a stated reason in the PR; the frontend's runtime dependency count is a tracked number |

---

## 11. Security testing plan

| Test | When | What it proves |
|---|---|---|
| Unit: crypto envelope (encrypt/decrypt/AAD mismatch/key rotation) | every commit | T-05 |
| Unit: log redaction with a fixture secret | every commit | T-06 |
| Unit: readiness / volume / e1RM / TRIMP against hand-computed fixtures | every commit | Correctness of numbers the AI will narrate |
| Integration: cross-user 404 on every route (route table driven) | every commit | T-04 |
| Integration: CSRF rejection, origin rejection, oversized body rejection | every commit | T-03 |
| Integration: rate-limit and lockout behaviour | every commit | T-01 |
| Integration: Garmin `401` → refresh once → `needs_rekey` | every commit | E7 acceptance |
| Integration: AI disabled returns 503 on every `/ai/*` route | every commit | §4.3 |
| Integration: prompt-injection fixture in a workout note cannot cause a write | every commit | AI-1 |
| E2E: CSP violation count is zero on every route | every commit | §6.1 |
| E2E: keyboard-only logging, screen-reader names on charts | every release | Accessibility |
| Manual: restore from backup into a clean host | every release | Recoverability |
| Manual: rotate the Garmin key end to end | every release | Operability |
| Manual: dependency and container scan triage | every release | Supply chain |

Automated security scanning of a *deployed* instance (ZAP baseline) is advisable once the app has an internet-facing deployment, and is listed in [implementation-plan.md](./implementation-plan.md) Phase 6.

---

## 12. Incident response (single-operator runbook)

| Scenario | Immediate action | Then |
|---|---|---|
| Garmin key may be exposed | Revoke it at `connect.garmin.com/app/settings/personalApiToken`; `fitos-api garmin disconnect` to purge stored ciphertext and tokens | Re-issue a new key; check `garmin_sync_runs` and `audit_log` for unexpected activity |
| AI provider key exposed | Revoke at the provider; restart with a new key | Review `ai_usage_daily` for anomalous spend |
| Session cookie exposed | "Sign out everywhere" (invalidates all session rows) | Force a password change; regenerate TOTP |
| Host compromised | Take the instance offline; preserve `pg_dump` and logs for analysis | Rebuild from a known-good image, restore data, rotate **every** secret including `SESSION_SECRET` and `ENCRYPTION_KEY` |
| Database leaked | Assume C1–C6 exposed; rotate the Garmin key and AI key | Notify anyone whose data was in scope (in a single-user instance: yourself) |
| Suspected bad AI advice caused an injury | Freeze AI plan proposals; export the report and the tool invocations that produced it | Add the failing case as a prompt-evaluation fixture |

Because FitOS is single-operator, there is no on-call rotation and no SLA. The runbook exists so a stressed person can follow it at 2 a.m.

---

## 13. Residual risk register

| ID | Risk | Severity | Accepted? | Rationale / next step |
|---|---|---|---|---|
| R-01 | Password-first auth is phishable | High | Yes, temporary | WebAuthn in v2 |
| R-02 | Garmin rate limits are undocumented | Medium | Yes | Conservative schedule, backoff, circuit breaker; revisit after real usage |
| R-03 | Garmin T&C not yet read in full (needs an account) | High | **Not yet** | Must be read and summarised before Phase 3 ships; if it forbids local storage of raw payloads, retention drops to 0 |
| R-04 | Host compromise exposes env secrets | Critical | Yes, inherent | Documented; KEK separation limits blast radius of a DB-only leak |
| R-05 | AI provider sees health data | High | Yes, opt-in | Disclosure + aggregate-first + provider choice (incl. local model) |
| R-06 | Downstream supply-chain compromise | High | Yes, inherent | Lockfiles, SBOM, pinned digests, weekly rebuild |
| R-07 | A single-operator instance has no separation of duties | Low | Yes | Audit log + typed confirmations |
| R-08 | Model may still give poor training advice | Medium | Yes | Draft-only, rationale, disclaimer, human accept |
| R-09 | Sample tables grow unbounded without downsampling | Low | Yes, temporary | Downsampling job decision in PRD Q7 |
| R-10 | Backups are plaintext unless the operator encrypts them | Medium | Yes, documented | Backup guide recommends age/GPG encryption; KEK stored separately |

---

## 14. Security acceptance criteria

| # | Criterion | Verified by |
|---|---|---|
| S-1 | No credential is ever returned by an API | Integration test over every response schema |
| S-2 | No credential appears in any log line | Redaction unit test + a synthetic-secret log assertion |
| S-3 | A `pg_dump` alone cannot reveal the Garmin key or token | Test: restore the dump with no `ENCRYPTION_KEY`, decryption must fail |
| S-4 | Every route is owner-scoped | Route-table-driven cross-user test |
| S-5 | AI disabled means AI is unreachable, not merely hidden | Route test + UI test |
| S-6 | Prompt injection cannot produce a write | Fixture-based test with an injected instruction in a note |
| S-7 | Every AI numeric claim has provenance | Report validator + chat citation test |
| S-8 | CSP violations are zero on every route | Browser test |
| S-9 | Export contains no secrets | Export schema test |
| S-10 | Delete removes C1–C6 within the stated window | Test + documented retention |
| S-11 | No user-supplied URL is ever fetched | Static analysis: the HTTP client has no call site that takes a URL from a request |
| S-12 | Every residual risk in §13 has an owner and a next step | Review of this document at each phase gate |
