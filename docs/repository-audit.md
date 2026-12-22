# Repository Audit — openGym (reference only)

| | |
|---|---|
| **Subject** | [`DuarteSantos8/openGym`](https://github.com/DuarteSantos8/openGym) |
| **Purpose of this audit** | Understand the product and its workflows so FitOS can implement an **independent** equivalent. Nothing here is a licence to copy code, text, media, or branding. |
| **Audited revision** | `922b586a6ee89c2e166baef1ef3a50e062b77374` (`main`, committed 2026-10-26T15:37Z); release tag `v1.4.3` published 2026-10-26 |
| **Audit date** | 2026-10-27 |
| **Method** | Read-only. GitHub REST `git/trees/main?recursive=1` (21,429 entries), raw-file fetch of root and `docs/` markdown, `api/openapi.yaml`, `SECURITY.md`, `NOTICE.md`, `LICENSE`, `docker-compose.yml`, `package.json` files. No repository source was cloned into the FitOS workspace and no code was copied. |
| **Second subject** | The official [Garmin Connect Personal API](https://developer.garmin.com/gc-developer-program/personal/personal-api) OpenAPI 3.0.1 specification — audited in [§10](#10-garmin-connect-personal-api-audit). |

> **Reading rule.** Every number, path, and quote in this document was observed directly. Anything not observed is in [§8.2 Assumptions](#82-unverified-assumptions-must-not-be-repeated-as-fact) and is labelled as such. If a claim cannot be traced to `main@922b586`, treat it as an assumption.

---

## 1. What openGym is

A **self-hosted strength-training tracker**, one instance per person or household. The repository describes itself as a gym app that "runs on your own box, keeps your data in a folder you control", installable as a PWA, with passkey sign-in, offline use, and device-to-device sync.

Observed scope boundaries (important for FitOS positioning):

| Dimension | openGym |
|---|---|
| Strength training | Core product. Routines, guided sessions, set types, progression rules, 1RM, PRs. |
| Endurance / running analytics | **Not present** as a product surface. No running-specific screens in `frontend/src/views/`. |
| Wearable integration | No Garmin/Strava API integration. `ROADMAP.md` lists "Strava and Garmin: workouts out to Strava, Garmin through FIT files rather than a watch app" as *later, undated* work. |
| Data store | One JSON document per profile on disk (`state-<user>.json`). A relational database is a *future* item (`ROADMAP.md` §"Later: database storage"). |
| AI | Optional "AI coach" (drafts a week of routines, suggests changes) plus an optional MCP server. Off by default. |
| Deployment | Docker Compose (2 services), plus Helm, raw Kubernetes manifests, and a Nix flake/module. |

**Conclusion:** openGym is a *workflow* reference for strength training, and a *counter-example* for the endurance/recovery/AI half of FitOS. It overlaps FitOS only on the gym side.

---

## 2. Verified repository facts

### 2.1 Build and stack

| Fact | Evidence |
|---|---|
| Frontend is **React 19** + **Vite 8** + React Router 7 + Zustand 5, in JavaScript/JSX (not TypeScript). | `frontend/package.json` dependencies |
| **No Tailwind.** Styling is one hand-written stylesheet, `frontend/src/index.css`, 148,714 bytes, plus four smaller CSS files. | tree listing; no `tailwind.*` file exists anywhere in the repo |
| API is plain **`node:http`**, no framework, in a single **184,192-byte** `api/server.js`. | `api/server.js` size; `api/package.json` |
| API runtime dependencies: exactly three — `@simplewebauthn/server`, `web-push`, `undici`. (`@anthropic-ai/claude-agent-sdk` is an optional dependency only.) | `api/package.json` |
| Persistence is JSON files under `/data` (`db.json`, `state-<user>.json`, `uploads/`, `audit.log`, `secret`). | `docker-compose.yml`, `README.md` §"Your data" |
| Mobile apps are **Capacitor** shells (Android + iOS) around the same React app, with native plugins. | `frontend/android/`, `frontend/ios/`, `docs/MOBILE.md` (42 KB) |
| Repo contains **21,429** tree entries totalling **~252 MB**, of which **~190 MB** is exercise media. | tree listing size sum |

### 2.2 Domain content

| Fact | Evidence |
|---|---|
| **6,554** exercise records, one JSON file each, in `catalogue/exercises/`. | tree count of `^catalogue/exercises/.*\.json$` |
| **6,554** still images and **6,554** animation clips under `catalogue/media/{still,clip}` — one of each per exercise. | tree counts |
| The catalogue is generated into the frontend by `scripts/catalogue/build.mjs`; `frontend/src/{instr,exercise-names,exercise-desc}/` are generated and must not be hand-edited. | `docs/ARCHITECTURE.md` |
| 20 UI languages; translations live in `frontend/src/locales/`, keyed by the English string. | `README.md`, `docs/ARCHITECTURE.md` |

### 2.3 Documented HTTP API

`api/API.md` is a 412-byte pointer: the source of truth is a hand-written **OpenAPI 3.1** spec at `api/openapi.yaml` (192,576 bytes), browsable at `https://opengym.ch/api.html`, linted with Redocly.

Observed surface: **68 unique paths / 74 operations.** Grouped:

| Group | Paths (observed) |
|---|---|
| Data sync | `GET/PUT /api/data`, `GET /api/data/rev` |
| Auth | `/api/login/{options,verify,password,password-reset}`, `/api/register/{options,verify,password}`, `/api/logout[/all]`, `/api/me` |
| Account | `/api/account/{passkeys,passkeys/options,passkeys/verify,passkeys/rename,password,email,device-link,delete}` |
| Pairing | `/api/pair/{create,redeem}`, `/api/device-link/{options,verify}` |
| Media | `/api/media/{hash}`, `/api/media/{missing,sweep}`, `/api/activity` |
| Push | `/api/push/{subscribe,unsubscribe,status,test,public-key,rest-timer,rest-timer/cancel}`, `/api/nudge-check` |
| Coach | `/api/coach/{status,ask,plan,review,debrief,account,cohort,cohort/share,disclosure,forget,pending/resolve}` |
| Admin | `/api/admin/{users,user,user/delete,user/disable,user/password-reset,user/recovery,user/role,owner,invites,invites/new,invites/revoke,audit,audit/clear,coach,coach/*}` |
| Ops | `/api/config`, `/api/health` |

**Architectural observation that matters for FitOS:** openGym has *no resource API* for workouts, routines, or weigh-ins. The entire domain is one JSON document pushed and pulled wholesale (`PUT /api/data`, 5 MiB body limit) with optimistic concurrency via `baseRev` and a 409 + client-side merge. This is a deliberate single-user design, and it is the single biggest thing FitOS must **not** imitate: FitOS needs server-side queries over time series (Garmin daily metrics, per-set history, cross-domain analytics) that a JSON blob cannot serve efficiently.

### 2.4 Data model as documented

`State` in `api/openapi.yaml` (~line 3607) is explicitly described as "**representative, not enforced**" — the server stores it opaquely and reads only a few fields. Top-level keys observed:

`_ts`, `_rev`, `_wid`, `_wids`, `deleted`, `edited`, `unit`, `lang`, `theme`, `accent`, `workouts`, `routines`, `queue`, `week`, `dayPlan`, `bodyweight`, `customEx`, `exWeights`, `reminder`, `restSec`, `effort`, `equipProfiles`, `settings`, plus arbitrary additional properties.

Notable sub-shapes:

- `Workout` — `{id, d (ISO day), start, end, routineId, name, bw, vol, prs[], entries[{id, topW, sets[{w, r, done, rir, rpe}]}], media[], _ts}`.
- `Routine` — `{id, name, emoji, ex[]}` (exercise items are untyped / `additionalProperties`).
- `BodyweightEntry` — `{d, w, t}`.
- `week` = weekday (0 = Sunday) → routine id; `dayPlan` = ISO date → routine id or `"rest"`; `queue` = rotation `{ids, since, startsOn, label}`. `dayPlan` wins over `week`.
- `deleted` / `edited` are **append-only tombstones and field-level timestamps**; the server joins the stored ones into every write so a stale device cannot resurrect a deletion. This is the mechanism that replaces a database transaction log.
- New fields appear as the app grows (`additionalProperties: true` everywhere).

### 2.5 Test surface

**652 test files** by path convention (`*.test.js(x)`, `*.spec.*`, `Tests/`):

| Area | Files |
|---|---|
| `frontend/` | 558 |
| `api/` | 88 |
| `mcp/` | 5 |
| `helm/` | 1 |

Runners: `node --test test/*.test.js` for the API; `vitest run` for the frontend; plus `fast-check` property tests and a "fatigue monotonic probe" script. Training logic (progression, 1RM, recovery, sync merge, imports) is deliberately isolated as pure functions in `frontend/src/lib/` with a test beside each — an approach FitOS should mirror in Go and TypeScript.

### 2.6 Deployment

`docker-compose.yml` declares **two** services on one origin:

- `api` — prebuilt `ghcr.io/duartesantos8/opengym-api`, `env_file: .env`, volume `./data:/data`, plus a separate `./coach-auth` volume deliberately kept *outside* `./data` so a provider refresh token never lands in the documented backup tarball.
- `web` — prebuilt `ghcr.io/duartesantos8/opengym-web`; multi-stage build of the React app + nginx; proxies `/api` to `api`; serves the 180 px exercise media; renders its nginx config from environment at start-up (`NGINX_PORT`, `BACKEND`, `PORT`, `RESOLVER`, `CF_CONNECTING_IP`, `BASE_PATH`, `MEDIA_UPLOAD_MAX`).

Single origin is a hard requirement because passkeys bind to `RP_ID`/`ORIGIN`. Other deployment targets: `helm/` (with templates and tests), `kubernetes/`, `contrib/nix/` — **30** files across those three directories.

No database container, no cache container, no queue container. The whole operational surface is two processes and one directory.

### 2.7 Documented security posture

`SECURITY.md` (28,348 bytes) is unusually specific and is the most useful file in the repo for FitOS. Verified claims:

- Passkeys by default via `@simplewebauthn/server`, verified against `expectedOrigin: ORIGIN` and `expectedRPID: RP_ID`, signature counter stored and updated per login. Up to 20 passkeys per profile.
- Optional passwords (`PASSWORD_LOGIN=1`): **scrypt N=2^15, r=8, p=1**, 16-byte salt, parameters stored with the hash, constant-time compare, dummy-hash for unknown names, at most two concurrent hashes.
- Sessions: signed cookie `<uid>:<expiry>:<version>` + HMAC-SHA256; key is 32 random bytes at `./data/secret` mode `0600`; `HttpOnly`, `SameSite=Lax`, `Secure` only when `ORIGIN` is https; `__Host-` prefix on https.
- Password routes throttled per address (60/min) and per account (backoff from the 6th failure to 1 h); passkey routes deliberately unthrottled so they cannot be denied service.
- Device pairing codes: 12 chars / 60 bits, shown once, SHA-256 at rest, 10-minute single use; redeeming registers a *passkey*, never a session.
- Audit log with `AUDIT_LOG`, `AUDIT_MAX`, `AUDIT_DAYS`, `AUDIT_IP` (`off` / `net` / `full`); IP recording off by default.
- Admin can issue one-time reset codes (60-bit, SHA-256 at rest, 24 h, single use); admin accounts cannot be reset that way.

### 2.8 Licensing and asset audit

This is the section with the highest commercial consequence, so it is recorded in substance.

| Asset | Licence | Reusable by FitOS? |
|---|---|---|
| openGym source code | **AGPL-3.0-or-later** (`LICENSE` is the full AGPL text; both `package.json` files declare `AGPL-3.0-or-later`) | **No** — copying code would make FitOS a derivative work and force AGPL on FitOS. |
| App-store exception | Additional permission under AGPL §7 for App Store / Google Play distribution | Irrelevant to FitOS unless FitOS ships to stores. |
| Exercise **stills and animations** (`catalogue/media/`, ~190 MB, 6,554 + 6,554 files) | **Not open source.** "© Aliaksandr Makatserchyk, Gym visual, gymvisual.com"; licensed *to openGym only*. `NOTICE.md` states third parties "have no rights to reuse, extract, or integrate these media assets into independent apps, websites, or commercial products", forbids hotlinking, and forbids use "to train, prompt or feed any AI system". | **Absolutely not.** This is the largest legal hazard in the reference repo. |
| Body-diagram geometry (`frontend/src/lib/body-paths.js`) | MIT, derived from **Melih Colpan's MuscleMap**, converted Swift → JSON | Yes with MIT notice — but FitOS does not need a body map (see [§9.2](#92-refused)). |
| Exercise **text** for 1,324 legacy entries (`"textSource": "exercisedb"`) | MIT, from **ExerciseDB v1** via **hasaneyldrm/exercises-dataset** | Technically yes with notice; **not taken**, to keep the catalogue clean-room. |
| Remaining exercise text, descriptions, muscle-map corrections, translations | openGym's own, AGPL; translations produced with OpenAI Codex / Anthropic Claude assistance | No — AGPL. |
| QR/barcode: `lean-qr`, ML Kit plugin | MIT / permissive | Not applicable. |
| Project name, logo, wordmark, visual identity | Not granted by the code licence in any case; trademark separate | **No.** |

**Consequence:** FitOS must source or author its own exercise catalogue and imagery. See [licensing.md](./licensing.md) for the chosen path and [§9.2](#92-refused) for the rules of engagement.

### 2.9 AI coach, as documented

`docs/AI_COACH.md` (32,459 bytes) describes a design worth studying but not copying:

- Two provider kinds: API key (Anthropic / OpenAI / Gemini / any OpenAI-compatible endpoint, Ollama included) and an in-container runtime (Claude Agent SDK / Codex CLI) shipped in a separate image target (`API_TARGET=coach`).
- The default image contains no AI dependency at all — "the app itself doesn't need an LLM".
- Everything the model may change is a **proposal the user approves**; the doc has sections "What comes back, and what it is allowed to do", "What the model is allowed to do", "Whose account pays", "What actually leaves your server", "Asking before it goes", "Off is really off".
- `COACH_DISABLED=1` forces it off instance-wide; `data/` backups never contain provider credentials.

**FitOS takes:** the *proposal-with-approval* pattern, the explicit data-egress disclosure, and the "default install has no LLM" stance. **FitOS rejects** the "let an agent runtime loose in the container" model (see [security.md](./security.md) §4).

---

## 3. Architecture as observed

```mermaid
flowchart LR
  subgraph Clients
    B[Browser / PWA]
    A[Android<br/>Capacitor]
    I[iPhone + Watch]
  end
  subgraph Host["docker compose"]
    N["web: nginx<br/>SPA + 180px media + /api proxy"]
    API["api: node:http<br/>server.js 184 KB"]
    D[("./data<br/>db.json<br/>state-&lt;user&gt;.json<br/>uploads/ audit.log secret")]
  end
  B -->|HTTPS cookie| N
  A -->|HTTPS bearer| N
  I -->|HTTPS bearer| N
  N --> API
  API --> D
  API -.->|optional, per job| AI[AI provider]
  MCP["mcp/ stdio<br/>(optional)"] -.reads.-> D
```

Frontend state flow: `views/` → `store/useStore.js` (Zustand + localStorage + file mirror on phones) → debounced push/pull/merge through `lib/api.js` (the only `fetch` wrapper) → server revision + field-level merge.

### 3.1 Strengths worth emulating (concept, not code)

1. **Logic isolated as pure functions with tests beside them.** Progression, 1RM, recovery, merge.
2. **Single origin** for the web app and API — simplifies cookies, CSP, CORS.
3. **Explicit egress disclosure** for AI features, and off-by-default AI.
4. **Backup story is one directory**, stated in the README.
5. **Offline tolerance as a product behaviour**, including a visible "working offline" banner and no data loss on sign-out.
6. **Approval gate** between AI output and the stored training plan.

### 3.2 Structural weaknesses FitOS must not inherit

| Weakness | Consequence | FitOS decision |
|---|---|---|
| Whole-domain JSON blob per user | No server-side analytics, no joins with wearable data, 5 MiB cap, merge complexity pushed to every client | Normalised Postgres schema and resource APIs ([architecture.md](./architecture.md), [data-model.md](./data-model.md)) |
| No endurance or wearable ingestion | Cannot answer "how did my squats affect my 10 km pace?" | Garmin Personal API ingestion is a first-class subsystem |
| Field-level merge with tombstones implemented on the client | Large, subtle, test-heavy surface | Server-authoritative writes with `version` optimistic locking; no CRDT |
| 184 KB single-file HTTP server | Hard to navigate; no router middleware, no typed handlers | Gin router with typed request/response structs, `sqlc` for queries |
| Exercise media is licensed third-party content inside the repo | Repo is 252 MB, and 190 MB of it cannot legally be reused | Media is not bundled; exercise art is authored or absent |
| No scheduled report artefact | No weekly review | Weekly report is a core FitOS feature with computed metrics |
| No accessibility statement | Unknown WCAG posture | FitOS targets WCAG 2.2 AA from the design system up |

---

## 4. Essential gym workflows identified

These are the workflows worth re-implementing independently. Each is expressed as a user outcome, not as an implementation.

| # | Workflow | Essential because | FitOS phase |
|---|---|---|---|
| W1 | **Browse / search exercises** by name, muscle group, and equipment on hand | Nothing can be planned without a catalogue | 2 |
| W2 | **Build a routine** (ordered exercises, target sets × reps, rest, optional per-set targets) | The unit of planning | 2 |
| W3 | **Schedule the routine** — fixed weekday plan *or* rolling rotation (A→B→C→A), with per-date overrides | Real weeks are not tidy; both models are needed | 2 |
| W4 | **Start today's session** with weights pre-filled from the last time that exercise was performed | The single biggest time-saver in the gym | 3 |
| W5 | **Log set by set** (weight, reps, completion, optional RIR/RPE) with a rest timer between sets | The core loop | 3 |
| W6 | **Handle set variants**: warm-up, drop set, AMRAP, timed holds/carries, per-side reps, supersets | Without these the log does not match real training | 3 |
| W7 | **Detect PRs** and estimate 1RM as you go | Primary motivation signal | 3 |
| W8 | **Review history**, open any past session, and **correct it** afterwards (recompute PRs/volume) | Logs are entered tired and are often wrong | 4 |
| W9 | **Track bodyweight / measurements** and plot against a goal | Ties strength to body composition | 4 |
| W10 | **See progression** — what to lift next, based on a declared rule (linear, double progression, …) | Otherwise the app is a notebook | 4 |
| W11 | **Export everything** (JSON + CSV) | Data ownership is the product promise | 2 (export), 6 (import) |
| W12 | **Resume an interrupted session** without losing sets | Phones die; gyms have no signal | 3 |

Deliberately **not** taken: the guided-workout visual design, emoji-driven routine identity, the body-map volume/recovery visualization, the pinch-to-zoom exercise demo viewer, the gym check-in QR feature, and the seasonal themes. Those are *identity*, and identity is the part we must not borrow.

---

## 5. Feature inventory (observed, by screen)

Derived from `frontend/src/views/` filenames and the README feature list.

| Screen / area | Observed capability |
|---|---|
| `Home` | Today's session card, next session on rest days, quick start, bodyweight card and chart, muscle mini-map |
| `Plan` | Weekly plan or rotation, per-day routine assignment, move a session to another day, week start Mon/Sun |
| `Library` | Exercise catalogue, search, filter by equipment, browse by muscle |
| `FocusView` | Guided session: per-exercise menu, set rows, rest timer, RIR/RPE column, plate math, per-side reps |
| `History` | Past sessions, edit a saved workout, log a paper workout, move it to another date |
| `Measurements` | Bodyweight chart against a goal line, progress photos with before/after slider |
| `Muscles` + `Stats` | Volume by muscle, recovery state, untrained muscles, activity heatmap, 1RM curves, structural-balance ratios |
| `CheckIn` | Gym QR membership card |
| `GymReminder` | Geofenced "you're at the gym" nudge (on-device only) |
| `CoachChat`, `CoachSetup`, `CoachIntake`, `CoachPlan` | AI conversation, provider setup, intake interview, plan proposals |
| `Admin`, `AdminCoach` | Invites, users, audit log, coach configuration |
| `Login` | Passkey, password, device link |

Total: **848 files** under `frontend/src/`, of which 558 are tests.

**FitOS mapping:** W1–W12 plus new endurance/recovery/AI-report surfaces. The gym screens above define *scope*, not layout.

---

## 6. openGym's gaps relative to FitOS

Observed absences (checked against `views/`, the OpenAPI paths, and `ROADMAP.md`):

- No running/cycling/swimming analytics, no pace or zone distribution, no TRIMP/CTL/ATL/ACWR, no race predictions.
- No wearable ingestion of any kind.
- No sleep, HRV, Body Battery, SpO₂, or stress surfaces — despite the phone apps collecting Health Connect / Apple Health data for other purposes.
- No scheduled report artefact (the coach is conversational, plus a per-workout debrief).
- No server-side query API, therefore no way for an external AI to ask "volume by muscle, last 8 weeks" without shipping the whole document.
- No multi-user sharing of a plan beyond a static file/PDF export.

FitOS's differentiation is therefore *not* "openGym in Go". It is **one training record that spans the barbell and the watch, with numbers computed deterministically and prose generated around them.**

---

## 7. Reference material index (what to re-read before each phase)

| File | Size | Why it matters |
|---|---|---|
| `README.md` | 23,158 B | Product framing, feature inventory, config table |
| `docs/ARCHITECTURE.md` | 9,013 B | Cleanest statement of the layering and the sync contract |
| `docs/AI_COACH.md` | 32,459 B | Egress disclosure and approval-gate language |
| `SECURITY.md` | 28,348 B | Concrete auth, throttle, and audit decisions |
| `NOTICE.md` | 8,931 B | The asset-licensing boundary |
| `docs/DATA_IMPORTS.md` | 5,950 B | FitNotes / Strong / Hevy / Apple Health import shapes |
| `docs/dev/FATIGUE_SETS_MODEL.md` | — | How hard sets feed a fatigue map |
| `docs/dev/SET_TYPES.md` | — | Drop-set and rest-pause data model |
| `ROADMAP.md` | 16,819 B | Where the project is *not* going soon — i.e. FitOS's opening |

---

## 8. Verified vs assumed

### 8.1 Verified (with evidence)

| # | Claim | Evidence |
|---|---|---|
| V1 | openGym code is AGPL-3.0-or-later | `LICENSE`; `license` field in both `package.json` files |
| V2 | Exercise media is *not* AGPL and may not be reused | `NOTICE.md` §"Exercise media" |
| V3 | 6,554 exercises, 6,554 stills, 6,554 clips | tree counts |
| V4 | 652 test files (558 frontend / 88 api / 5 mcp / 1 helm) | tree path matching |
| V5 | API is a single-document sync API with `baseRev`/409 merge | `api/openapi.yaml` `/api/data` |
| V6 | State is opaque to the server, "representative, not enforced" | `api/openapi.yaml` `State` description |
| V7 | No Postgres, no Redis, no message broker | `docker-compose.yml` |
| V8 | 2 containers, single origin, nginx proxies `/api` | `docker-compose.yml` |
| V9 | React 19 / Vite 8 / Zustand 5 / no TypeScript / no Tailwind | `frontend/package.json`, tree |
| V10 | AI is optional, off by default; provider key or in-container runtime | `README.md`, `docs/AI_COACH.md`, `docker-compose.yml` `API_TARGET` |
| V11 | No endurance or wearable features exist today | `views/`, OpenAPI paths, `ROADMAP.md` |

### 8.2 Unverified assumptions (must not be repeated as fact)

| # | Assumption | Why it is unverified | How to resolve |
|---|---|---|---|
| A1 | openGym has many active users | No telemetry; only GitHub stars/releases are visible | Irrelevant to FitOS decisions |
| A2 | openGym's sync merge is correct under all interleavings | Only the contract and tests were read, never executed | Do not depend on it; FitOS uses server-authoritative writes |
| A3 | The 6,554 catalogue entries are anatomically accurate | Requires domain review | FitOS curates its own |
| A4 | The AI coach works with every advertised provider today | Documentation only; no calls made | Verify in FitOS Phase 5 with the chosen provider |
| A5 | openGym performs well at ~10k workouts | No benchmarks published | Irrelevant; different storage model |
| A6 | openGym will ship Garmin support | `ROADMAP.md` says "later", dates are "guesses" | Re-check before FitOS Phase 3 |
| A7 | The "openGym" name/logo are registered trademarks | No registry search performed | Name clearance is a FitOS launch gate ([licensing.md](./licensing.md) §7) |

---

## 9. What FitOS takes, and what it refuses

### 9.1 Taken (ideas only)

- The **workflow list** W1–W12 in §4.
- The **separation of training logic into pure, tested functions**.
- The **proposal → approval** gate for anything the AI wants to change.
- **Off-by-default AI**, an explicit list of what leaves the server, and a single switch that turns it off.
- **One-directory backup** as a promise users can understand.
- **Offline tolerance** in the logging screen specifically (the gym is a bad network).
- The **feature inventory** in §5 as a scope checklist.

### 9.2 Refused

| Refused | Reason |
|---|---|
| Any source code, test, migration, or configuration file | AGPL-3.0 — a derivative work would force AGPL on FitOS |
| Any exercise text, name, description, or instruction | AGPL (and the legacy subset carries a separate MIT notice) |
| Any still or animation | Gym visual licence prohibits third-party reuse and AI training |
| The body-diagram path data | MIT-licensed but visually identifying; FitOS uses no anatomy map |
| The name "openGym", its logo, palette, screenshots, or emoji iconography | Brand/trademark; also the fastest route to a lookalike product |
| The whole-document sync model | Structurally wrong for multi-source time series |
| The in-container agent-runtime AI model | Unacceptable blast radius on a self-hosted box ([security.md](./security.md) §4) |
| Their CSS, component markup, or copy strings | Copyright + AGPL |

**Clean-room statement.** FitOS is implemented from (a) this audit's *behavioural* description and (b) the public Garmin specification. No openGym file is read while implementing a FitOS feature. If a FitOS contributor has read openGym source, they must not transcribe it; the review checklist in [implementation-plan.md](./implementation-plan.md) §7 enforces this.

---

## 10. Garmin Connect Personal API audit

### 10.1 Sources (all fetched 2026-10-27)

| Item | URL | What it gave |
|---|---|---|
| Program overview | `https://developer.garmin.com/gc-developer-program/overview/` | Personal vs Business tiers; Personal = pull-only, own data, JSON + FIT |
| Personal API page | `https://developer.garmin.com/gc-developer-program/personal/personal-api/` | Key creation flow; token endpoint |
| Personal API FAQ | `https://developer.garmin.com/gc-developer-program/personal/personal-faq/` | Key expiry options, token lifetime, no refresh tokens, personal-use restriction |
| **Swagger docs** | `https://developer.garmin.com/gc-developer-program/personal/swagger-docs/` | The specification itself |
| Official client | `https://github.com/garmin/connect-personal-api-python` | Confirms bearer-token usage and the wrapper → path mapping |

The Swagger page is a client-rendered SPA; the specification is embedded in its JS bundle. Extracted verbatim: **`Garmin Connect Personal API`, version `1.0.0`, OpenAPI `3.0.1`, 26 paths, 109 schemas, 2 servers.**

Servers: `https://personal.connectapi.garmin.com` (global) and `https://personal.connectapi.garmin.cn` (China).

### 10.2 Authentication (verified)

```
POST https://personal.connectapi.garmin.com/personalapitoken-service/personal-api/personal-api-key/token
Authorization: ApiKey <personal-api-key>

→ access token, used as a bearer token on the 26 data endpoints
```

| Fact | Value |
|---|---|
| Key creation | Garmin Connect Web → Settings → Personal API → *Create Key* → accept T&C → choose expiry |
| Key shown | **Once only**; must be copied at creation |
| Key expiry options | **30 / 90 / 180 / 365 days**; e-mail reminder about a week before expiry |
| Key revocation | Anytime from the same page; revoking invalidates the key *and* its tokens |
| Access-token lifetime | **24 hours**, or until the key expires — whichever is first |
| Refresh tokens | **Not supported.** Re-exchange the API key. |
| Intended use | "individual Garmin users … their own data. **Not** intended for commercial applications serving multiple end users." |
| Rate limits | **Not documented** in the spec or the FAQ → treated as unknown (§10.6) |

**FitOS implication:** the API key is a long-lived, high-value secret the *worker* must hold to keep syncing. It can never be stored in plaintext, never sent to the browser, and its expiry must be tracked so the UI can warn about two weeks out.

### 10.3 Endpoint inventory (complete — 26 operations, all `GET`)

Ranges are quoted from the spec's own descriptions. "Response" is the top-level schema name.

| # | Path | Response | Notes / limits |
|---|---|---|---|
| **Activity** | | | |
| 1 | `/activity-service/activity/{activityId}` | `ActivitySummaryDTO` | Summary + metadata + measurements + `splitSummaries[]` |
| 2 | `/activity-service/activity/{activityId}/workouts` | `ActivityWorkoutDTO` | Structured strength workout recorded on a watch |
| 3 | `/activitylist-service/activities/search/activities` | `array` | Paged search; `start` (default 0), `limit` (default 99), `startDate`/`endDate` (`YYYY-MM-DD`), `activityType` (parent key only), `activitySubType`, `eventType`, distance/duration/elevation bounds, bbox, `sortBy`/`sortOrder`, `requiredField[]` |
| 4 | `/download-service/files/activity/{activityId}` | `application/x-zip-compressed` | **Original activity file, ZIP-wrapped** (FIT). Not JSON. |
| 5 | `/wellnessactivity-service/activity/summary/range/{fromDate}/{untilDate}` | `array` of `WellnessActivitySummaryDTO` | Inclusive range; wellness activities, not GPS activities |
| **Health** | | | |
| 6 | `/biometric-service/heartRateZones/v2` | `array` of `HeartRateZonesDTO` | Per sport: method, max HR, resting HR, LT HR, zone floors 1–5 |
| 7 | `/fitnessage-service/fitnessage/v2/{calendarDate}` | `FitnessAgeDTO` | `fitnessAge`, `achievableFitnessAge`, `chronologicalAge`, `components`, `invalidReason` |
| 8 | `/goal-service/goal/user/effective/weightgoal/{startDate}/{endDate}` | `UserGoalsRangeDTO` | Weight goal over a range |
| 9 | `/hrv-service/hrv/{calendarDate}` | `HrvChartDTO` | `hrvSummary{weeklyAvg, lastNightAvg, lastNight5MinHigh, baseline, status, feedbackPhrase}` + `hrvReadings[]` |
| 10 | `/hrv-service/hrv/daily/{fromDate}/{toDate}` | `array` of `HrvDailySummaryDTO` | Daily HRV summaries over a range |
| 11 | `/nutrition-service/food/logs/{date}` | `DailyNutritionSummaryDTO` | `includeGoals`, `includeNutrition`, `includeMedia`, `mealId` |
| 12 | `/sleep-service/sleep/dailySleep?date=` | `DailySleepDTO` | **Totals only** — no per-stage timeline (§10.5) |
| 13 | `/sleep-service/sleep/dailySleepSummariesByDate?startDate=&endDate=` | `array` of `DailySleepDTO` | **Max 31 days** |
| 14 | `/usersummary-service/stats/hydration/daily/{startDate}/{endDate}` | `array` of `UserDailyHydrationDTO` | ml, goal, sweat loss, activity intake |
| 15 | `/usersummary-service/stats/steps/daily/{startDate}/{endDate}` | `array` of `StepsDailyStatDTO` | steps, distance, step goal |
| 16 | `/usersummary-service/stats/stress/daily/{startDate}/{endDate}` | `array` | `{calendarDate, values: object}` — **max 28 days** |
| 17 | `/usersummary-service/usersummary/daily?calendarDate=` | `UserDailySummaryDto` | Flat all-day summary: steps, kcal, floors, intensity minutes, HR, stress buckets, Body Battery, SpO₂, respiration, hydration |
| 18 | `/usersummary-service/v2/dailysummaries?startDate=&endDate=` | `ApiDocumentListUserDailySummaryV2DTO` (`data[]` of `UserDailySummaryV2DTO`) | **Max 1 year**; nested `movement` / `calories` / `heartRate` / `intensityMinutes` / `stress` / `bodyBattery` / `hydration` / `respiration` / `pulseOx` / `jetLag` |
| 19 | `/weight-service/weight/all/{startDate}/{endDate}` | (weight list) | All entries in range |
| 20 | `/weight-service/weight/range/{startDate}/{endDate}?includeAll=` | `WeightRangeDTO` | `dailyWeightSummaries[]` (min/max/latest + `allWeightMetrics[]`), `totalAverage`, adjacent-day weights |
| 21 | `/wellness-service/wellness/bodyBattery/reports/daily?startDate=&endDate=&chunks=` | `array` of `BodyBatteryDailyReportDTO` | **Max 31 days**; `charged`, `drained`, `bodyBatteryValuesArray` |
| 22 | `/wellness-service/wellness/daily/spo2acclimation/{calendarDate}` | `DailySpO2AndAcclimationDTO` | average/low/latest SpO₂, 7-day average, hourly averages, acclimation values |
| 23 | `/wellness-service/wellness/dailyHeartRate?date=` | `DailyHeartRateDTO` | max/min/resting HR, 7-day average resting HR, `heartRateValues[]` |
| **Women's Health** | | | |
| 24 | `/periodichealth-service/menstrualcycle/summary/{calendarDate}` | `MenstrualCycleSummaryDTO` | |
| 25 | `/periodichealth-service/menstrualcycle/dayview/{calendarDate}` | `DetailedMenstrualCycleDayDTO` | `todayDate`, `reducedResponse`, `skipbm`, `includeAnalysis` |
| **User Profile** | | | |
| 26 | `/userprofile-service/userprofile/settings` | `UserSettingsDTO` | display name, locale, **measurement system**, first day of week, date/time formats, time zone, hydration unit, available training days |

### 10.4 Field-level detail FitOS will rely on

| Source | Fields confirmed present |
|---|---|
| `UserDailySummaryDto` (17) | `totalSteps`, `dailyStepGoal`, `totalDistanceMeters`, `floorsAscended`, `totalKilocalories`, `activeKilocalories`, `bmrKilocalories`, `restingHeartRate`, `minHeartRate`, `maxHeartRate`, `lastSevenDaysAvgRestingHeartRate`, `moderateIntensityMinutes`, `vigorousIntensityMinutes`, `intensityMinutesGoal`, `averageStressLevel`, `maxStressLevel`, `restStressDuration`, `activityStressDuration`, `lowStressDuration`, `mediumStressDuration`, `highStressDuration`, `stressQualifier`, `bodyBatteryChargedValue`, `bodyBatteryDrainedValue`, `bodyBatteryHighestValue`, `bodyBatteryLowestValue`, `bodyBatteryMostRecentValue`, `bodyBatteryAtWakeTime`, `averageSpo2`, `lowestSpo2`, `avgWakingRespirationValue`, `hydrationValueInML`, `hydrationGoalInML`, `sleepingSeconds`, `activeSeconds`, `highlyActiveSeconds`, `sedentarySeconds`, `lastSyncTimestampGMT` |
| `DailySleepDTO` (12–13) | `calendarDate`, `sleepTimeSeconds`, `napTimeSeconds`, `deepSleepSeconds`, `lightSleepSeconds`, `remSleepSeconds`, `awakeSleepSeconds`, `unmeasurableSleepSeconds`, `sleepStartTimestampGMT/Local`, `sleepEndTimestampGMT/Local`, `awakeCount`, `avgSleepStress`, `avgHeartRate`, `averageRespirationValue`, `lowest/highestRespirationValue`, `averageSpO2Value`, `lowest/highestSpO2Value`, `averageSpO2HRSleep`, `numberOfEventsBelowThreshold`, `sleepScores` (object of `SleepScoreItem`), `sleepScoreFeedback`, `sleepScoreInsight`, `sleepScorePersonalizedInsight`, `sleepNeed`, `nextSleepNeed`, `dailyNapDTOS[]`, `breathingDisruptionSeverity`, `sleepAlignment`, `sleepFromDevice` |
| `HrvSummaryDTO` (9–10) | `calendarDate`, `weeklyAvg`, `lastNightAvg`, `lastNight5MinHigh`, `baseline`, `status`, `feedbackPhrase` |
| `DailyHeartRateDTO` (23) | `maxHeartRate`, `minHeartRate`, `restingHeartRate`, `lastSevenDaysAvgRestingHeartRate`, `abnormalHrThresholdValue`, `heartRateValues[]` + descriptors |
| `SummaryDTO` inside `ActivitySummaryDTO` (1) | `distance`, `duration`, `movingDuration`, `elapsedDuration`, `elevationGain/Loss`, `averageSpeed`, `maxSpeed`, `calories`, `averageHR`, `maxHR`, `averageRunCadence`, `averagePower`, `normalizedPower`, `functionalThresholdPower`, `trainingEffect`, `anaerobicTrainingEffect`, `trainingEffectLabel`, `activityTrainingLoad`, `trainingStressScore`, `intensityFactor`, `lactateThresholdHeartRate`, `lactateThresholdSpeed`, `avgVerticalOscillation`, `avgGroundContactTime`, `avgStrideLength`, `avgVerticalRatio`, `avgGroundContactBalance`, `left/rightBalance`, `recoveryHeartRate` |
| `HeartRateZonesDTO` (6) | `trainingMethod`, `maxHeartRateUsed`, `restingHeartRateUsed`, `lactateThresholdHeartRateUsed`, `zone1Floor`…`zone5Floor`, `sport` |
| `WeightRangeDTO` (20) | `dailyWeightSummaries[]{summaryDate, numOfWeightEntries, minWeight, maxWeight, latestWeight, allWeightMetrics[]}`, `totalAverage`, `previousDateWeight`, `nextDateWeight` |

### 10.5 What the Personal API does **not** provide

Verified by exhaustive key search across all 109 schemas and 26 paths. **None of these strings occur in the spec:**

`trainingReadiness`, `trainingStatus`, `readiness`, `acuteLoad`, `loadFocus`, `racePredict`, `bodyComposition`, `enduranceScore`, `hillScore`, `gear`, `schedule` (as a resource), `badge`, `challenge`.

Additionally, by inspection:

- **No per-stage sleep timeline.** `DailySleepDTO` has *totals* (`deepSleepSeconds` etc.) but no stage array. A hypnogram cannot be built from this API.
- **No VO₂max resource.** `vO2MaxValue` appears once, as a field on an activity summary — not a longitudinal metric endpoint.
- **No training plans, scheduled workouts, or calendar.** Only `activity-service/activity/{id}/workouts` (the steps recorded *within* one activity).
- **No body composition** (fat %, muscle mass). Weight only.
- **No pushes or webhooks.** The Personal tier is explicitly *pull only*.
- **No bulk export endpoint** beyond paging the activity list.
- **No sport-profile or device list.**

`chunks` (21) controls time-slicing of Body Battery samples; it is not a paging parameter.

### 10.6 Open questions about the Garmin API

| # | Question | Impact | Mitigation |
|---|---|---|---|
| G1 | **Rate limits / quota** are not documented | Sync design could hammer the API and get blocked | Conservative schedule below; single-flight per connection; exponential backoff on 429; honour `Retry-After` if present; circuit breaker after repeated failures |
| G2 | T&C text accepted at key creation was **not readable without an account** | May restrict storage, redistribution, or AI use of the data | Read and summarise before Phase 3; treat AI egress over Garmin data as opt-in |
| G3 | Exact JSON error body shape for 400/401/403/500 | Error-handling fidelity | Parse defensively; never assume a schema beyond the status code |
| G4 | Whether `application/x-zip-compressed` always contains one `.fit` file | FIT ingest design | Probe in Phase 3 with a real key; handle multi-entry zips safely |
| G5 | Whether date parameters use the user's time zone or UTC | "Today" correctness near midnight | Read `UserSettingsDTO.timeZone`; store `local_date` plus original timestamps; document the assumption |
| G6 | China server (`personal.connectapi.garmin.cn`) behaviour | Not applicable to an EU/ID deployment | Configurable base URL, default global |
| G7 | Whether the token response includes an expiry field or must be decoded from a JWT | Refresh margin | Assume a JWT with `exp` (the official client does exactly this); decode defensively, else fall back to `now + 24h − 1h` |

**Chosen sync posture given G1 (unknown limits):**

| Cadence | Window | Endpoints |
|---|---|---|
| Every 30 min at `:05` and `:35` | today + yesterday | `usersummary/daily`, `dailySleep`, `dailyHeartRate`, `stats/stress/daily`, `bodyBattery/reports/daily` |
| Every 6 h | last 7 days | activity search (incremental by `startDate`), `weight-service/weight/range` |
| Nightly 03:15 local | last 31 days, chunked | all range endpoints within their own caps, `hrv/daily`, gap backfill |
| On demand | any range | manual refresh from the UI, limited to once per hour |

---

## 11. Implications for FitOS (summary)

1. **Do not fork, do not translate.** AGPL code plus licensed media makes reuse a dead end. FitOS is a clean-room implementation of the *workflow list*.
2. **The gym half is a solved design problem** — take the workflow inventory, not the screens.
3. **The endurance/recovery half is greenfield**, and the Garmin Personal API is narrow but sufficient: activities (+ FIT), sleep totals, HRV, Body Battery, stress, SpO₂, steps, hydration, weight, HR zones, fitness age.
4. **Garmin's gaps are a product constraint, not a bug.** FitOS must not promise "training readiness" *from Garmin*, because Garmin does not expose it. If FitOS shows readiness, it is FitOS's own documented computation over raw inputs.
5. **The AI value is deterministic computation plus generated prose**, not an agent wandering the database. That is also the cheapest and safest design.
6. **Postgres is justified** precisely because Garmin data is a set of daily time series that must be joined with per-set training data.

---

## 12. Acceptance criteria for this audit

| # | Criterion | Status |
|---|---|---|
| A-1 | Repository README, docs index, architecture, API pointer, data model, tests, deployment, LICENSE, NOTICE, and asset licences inspected | Met (§2, §2.8) |
| A-2 | Every stated repository fact traceable to a file, path, or count | Met (§2, §8.1) |
| A-3 | Unverified claims isolated and listed | Met (§8.2) |
| A-4 | Essential gym workflows enumerated as outcomes | Met (§4) |
| A-5 | The official Garmin Personal API specification inspected before any endpoint is referenced elsewhere | Met (§10) |
| A-6 | Absent Garmin capabilities explicitly listed, not assumed | Met (§10.5) |
| A-7 | No openGym source, text, or media copied into FitOS | Met — this document contains only factual observations and own-authored prose |
| A-8 | Licensing consequences turned into rules FitOS can enforce | Met (§9.2, [licensing.md](./licensing.md)) |
