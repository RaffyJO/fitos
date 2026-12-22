# Licensing, Attribution & IP — FitOS

| | |
|---|---|
| **Status** | Draft for review. Phase 1 deliverable. Contains **two decisions that must be made before the first public commit** (§2 and §7). |
| **Related** | [repository-audit.md](./repository-audit.md) §2.8 · [security.md](./security.md) · [implementation-plan.md](./implementation-plan.md) |

> This document records engineering policy and observed facts. It is **not legal advice.** Where a decision has legal consequence, the text says so explicitly.

---

## 1. The two hard constraints

Everything else follows from these:

1. **openGym is AGPL-3.0-or-later and its exercise media is separately licensed and non-reusable.** No code, text, or media from that repository may enter FitOS. ([repository-audit.md](./repository-audit.md) §2.8.)
2. **Garmin data arrives under Garmin's terms, not ours.** FitOS is a consumer of a *personal* API that is explicitly not intended for commercial multi-user applications. ([repository-audit.md](./repository-audit.md) §10.2.)

---

## 2. Decision required — FitOS's own licence

### 2.1 Recommendation

**AGPL-3.0-or-later**, matching the product's nature (a network service whose value is the whole stack) and its self-hosted, non-commercial ethos.

### 2.2 The choice, with consequences

| Option | What a user may do | What a competitor may do | FitOS's obligations | Verdict |
|---|---|---|---|---|
| **AGPL-3.0-or-later** | Run, modify, self-host freely | Must publish modifications if they offer it as a network service | Publish source; keep notices; state changes | **Recommended**, if FitOS stays a personal/open project |
| Apache-2.0 | Anything, including closed commercial use | Fork into a closed hosted product with no contribution back | Include licence + NOTICE; patent grant | Choose this **only** if a closed or commercial product is plausible |
| MIT | Anything | Same, with even fewer obligations | Include licence | Simplest, weakest reciprocity |
| Source-available / non-commercial (e.g. PolyForm NC) | Personal use | Blocked commercially | Custom | **Not recommended** — not OSI-approved, complicates every dependency audit, and discourages contribution |

### 2.3 Why this cannot be deferred casually

- If FitOS has **one author**, the licence is trivially changeable later, because that author holds all copyright.
- If FitOS accepts **outside contributions without a CLA or DCO-with-relicensing grant**, changing the licence later requires permission from every contributor. That is the trap the reference project avoided by requiring a CLA.
- Therefore: **decide before the first public commit, and if outside contributions are expected, adopt a contribution policy on day one** (§8).

### 2.4 Interaction with dependencies

Every dependency listed in §4 is compatible with AGPL-3.0-or-later, Apache-2.0, and MIT. Nothing in the planned stack forces the choice (notably: **no GPL-only or AGPL-only runtime dependency is planned**). This is deliberate — it keeps the option open until the owner decides.

---

## 3. Clean-room policy

### 3.1 Statement

FitOS is an independent implementation. It is built from:

- the **behavioural** description of workflows in [repository-audit.md](./repository-audit.md) §4,
- the **public** Garmin Connect Personal API specification,
- general, publicly known training and exercise-science concepts,
- original design, code, and copy.

It is **not** a translation, port, or derivative of openGym.

### 3.2 Rules for contributors

| Rule | Enforcement |
|---|---|
| Do not copy code, comments, identifiers, SQL, CSS, or test fixtures from openGym | Review checklist + a repository-wide provenance note in `NOTICE.md` |
| Do not copy exercise names, descriptions, instructions, or catalogue data | Catalogue review; every seed record has a `source` and `license` field ([data-model.md](./data-model.md) §4) |
| Do not add exercise images, GIFs, or videos from any third party | CI check: no binary media in the repo except fonts and the app icon |
| Do not reproduce openGym's UI: layout, iconography, colour, copy, or emoji vocabulary | Design review against [product-requirements.md](./product-requirements.md) §6.7 (the "deliberately avoids" list) |
| If you have read openGym source, say so in the PR and do not implement that area | PR template question |
| Screenshots from the reference project may be used for *comparison* in internal review, never shipped | — |

### 3.3 Why "AGPL, so it's fine to copy" is wrong here

AGPL would permit copying *if FitOS were also AGPL and shipped the corresponding source with attribution*. Two independent reasons make that a bad deal:

1. The **exercise media is not AGPL** and cannot be copied under any circumstance.
2. Inheriting a 6,554-entry catalogue and a 184 KB server file would make FitOS a fork, not a product — and the audit's whole point is that the reference's data model is the wrong shape for FitOS's goals.

---

## 4. Dependency licence inventory

Verified 2026-10-27 against the npm registry (`npm view <pkg> license`) and GitHub's licence API / the repository `LICENSE` file.

### 4.1 Frontend runtime

| Package | Licence | Obligation |
|---|---|---|
| `react`, `react-dom` | MIT | Notice |
| `react-router-dom` | MIT | Notice |
| `@tanstack/react-query` | MIT | Notice |
| `zustand` | MIT | Notice |
| `react-hook-form` | MIT | Notice |
| `zod` | MIT | Notice |
| `@radix-ui/*` (dialogs, popovers, tabs, tooltip) | MIT | Notice |
| `tailwindcss` | MIT | Notice |
| `echarts` | **Apache-2.0** | Notice **and** licence copy; Apache-2.0 §4 requires preserving NOTICE content if the distribution has one |
| `vite` | MIT | Build-time only |
| `typescript` | Apache-2.0 | Build-time only |

### 4.2 Backend

| Package | Licence | Obligation |
|---|---|---|
| `gin-gonic/gin` | MIT | Notice |
| `jackc/pgx` | MIT | Notice |
| `sqlc-dev/sqlc` | MIT | Build-time code generator |
| `pressly/goose` | MIT (verified by reading `LICENSE`; GitHub's detector reports `NOASSERTION` because of the multi-copyright header) | Notice |
| `github.com/google/uuid` | BSD-3-Clause | Notice |
| `golang.org/x/crypto` | BSD-3-Clause | Notice |
| `gopkg.in/yaml.v3` (test only) | MIT / Apache-2.0 | Notice |
| Standard library | BSD-3-Clause (Go) | Notice |

### 4.3 Infrastructure images

| Image | Licence | Obligation |
|---|---|---|
| `postgres:17-alpine` | PostgreSQL Licence (BSD-like) | Notice |
| `caddy:2-alpine` | Apache-2.0 | Notice + licence copy |

### 4.4 Fonts

| Font | Licence | Obligation |
|---|---|---|
| Inter Variable | SIL Open Font License 1.1 | Ship `OFL.txt`; do not sell the font on its own |
| JetBrains Mono | SIL Open Font License 1.1 | Ship `OFL.txt` |

Both must be **self-hosted**, never loaded from a CDN ([security.md](./security.md) §7.4). The OFL permits this; the licence text must ship with the app.

### 4.5 Everything else

Rule: **no new runtime dependency without a stated reason in the PR and a licence row added here.** A copyleft or unrecognised licence blocks the PR until this document is updated. Automated licence scanning runs in CI ([implementation-plan.md](./implementation-plan.md) §6).

---

## 5. Exercise catalogue: the biggest content decision

### 5.1 Options considered

| Option | Licence position | Quality | Effort | Verdict |
|---|---|---|---|---|
| **A. Author ~250 exercises ourselves** (name, muscles, equipment, instructions, cues) | We own it; can be licensed with FitOS | Controlled; consistent voice | High (writing), moderate (anatomy review) | **Chosen** |
| **B. Seed from `free-exercise-db`** (800+ exercises) | Repository declares the **Unlicense** (public domain) — verified by reading `LICENSE.md` | Variable; upstream text is terse; images of uncertain provenance | Low | **Allowed as a supplement**, with the image caveat below |
| C. Seed from wger | Application is **AGPL-3.0**; exercise **data** is CC-BY-SA | Good, translated | Low | Avoid — share-alike would attach to our catalogue file, and mixing CC-BY-SA data into an AGPL app is an avoidable complication |
| D. Use openGym's catalogue | AGPL (plus an MIT subset for 1,324 legacy rows) | Excellent, 6,554 entries | Zero | **Forbidden** (§3) |
| E. Any commercial exercise API (ExerciseDB, etc.) | Commercial subscription; redistribution usually restricted | Excellent, with media | Cost + contractual terms | Out of scope for a personal project |

### 5.2 Chosen approach

1. **Primary:** an originally authored seed of ~250 exercises covering every major movement pattern and equipment type, written in FitOS's own voice, with `source = 'seed'` and `license = 'proprietary-own'` (meaning: owned by the project, licensed with FitOS itself).
2. **Optional supplement:** import from `free-exercise-db` behind the importer, recording `source = 'imported'`, `license = 'Unlicense'`, `source_ref = <upstream id>`.
3. **Media:** none. FitOS ships **no** exercise images, animations, or videos in v1. Where a visual would help, the UI shows a text cue and a movement-pattern glyph drawn from our own icon set.

### 5.3 The `free-exercise-db` image caveat (important)

The repository declares the Unlicense for the project, and its images are part of that declaration. However:

- the dataset is derived from [`wrkout/exercises.json`](https://github.com/wrkout/exercises.json), and
- image provenance in such datasets is frequently less clean than the code.

**Policy:** if FitOS ever imports from `free-exercise-db`, it imports **data only**, never images. The importer must strip the `images` array, and CI must fail if any binary asset appears under a catalogue directory.

### 5.4 Discipline

Every catalogue row carries `source` and `license`. A row with `license = 'unknown'` cannot be published in a release build — the build fails. This is the mechanical guarantee against accidental contamination.

---

## 6. Third-party data, marks, and integration terms

### 6.1 Garmin

| Topic | Position |
|---|---|
| **API access** | The athlete creates their own Personal API key at `connect.garmin.com/app/settings/personalApiToken` and accepts Garmin's terms there. FitOS never provisions access on the athlete's behalf. |
| **Intended use** | Garmin's FAQ states the Personal API is for an individual's own data and is "not intended for commercial applications serving multiple end users." A single-athlete self-hosted instance is within that intent. **A multi-tenant FitOS would not be.** |
| **Terms text** | **Not yet reviewed** — it is only shown inside a logged-in Garmin account. This is a **blocking item for Phase 3** (PRD Q1, [security.md](./security.md) R-03). If the terms restrict storing raw payloads, `GARMIN_RAW_RETENTION_DAYS` drops to `0`. |
| **Redistribution of data** | FitOS must never publish, share, or expose Garmin-sourced data to anyone but the key's owner. Export is for the owner only. |
| **Trademarks** | "Garmin", "Garmin Connect", "Body Battery", "HRV Status", "Training Effect" and related names are Garmin trademarks. FitOS may **name the source factually** ("Sleep data from Garmin Connect") but must not use Garmin logos, must not imply endorsement, and must not put a Garmin mark in the product name, icon, or domain. |
| **Attribution in the UI** | Every Garmin-sourced panel carries a discreet "Source: Garmin Connect" line plus a link to the relevant Garmin page. This is both courteous and the safest reading of "nominal, descriptive use". |
| **Derived metrics** | FitOS-computed values (readiness, sRPE, ACWR) must be labelled as FitOS's own, never presented as Garmin's. ([PRD §7](./product-requirements.md#7-metric-definitions-product-contract).) |
| **Caching** | Caching within one's own instance for one's own use is normal product behaviour; FitOS nonetheless keeps retention configurable and defaults conservative (90 days). |

### 6.2 AI providers

| Topic | Position |
|---|---|
| Provider selection | Operator brings their own key; provider terms are between the operator and the provider |
| Prefer | Providers whose terms exclude training on API data, and self-hosted models (Ollama/vLLM) for full locality |
| Disclose | The exact payload categories sent, in the UI, before first use ([security.md](./security.md) §4.2) |
| Do not | Send credentials, raw Garmin payloads, or identifiers the model does not need |
| Attribution | Not required by typical API terms, but the model/version is recorded with every generated artefact for auditability |

### 6.3 Maps

FitOS v1 renders **no maps**. If route maps are added later, tile providers' terms (attribution, rate limits, no bulk caching) become a new licensing obligation and must be assessed before implementation. Recorded here so the decision is not made accidentally by adding a library.

### 6.4 Icons and illustrations

| Asset | Source | Licence |
|---|---|---|
| UI icons | Drawn for FitOS, or Lucide (ISC) if adopted | Verify per icon set before addition |
| Movement-pattern glyphs | Drawn for FitOS | Own |
| App icon | Drawn for FitOS | Own |
| Screenshots in docs | Produced from FitOS itself, synthetic data only | Own |

---

## 7. Naming and trademark clearance

"FitOS" is a working name and has **not** been cleared.

| Risk | Detail | Action before public release |
|---|---|---|
| Existing mark | "FitOS" may be used by an existing product in the fitness or OS space | Trademark search in the operator's jurisdiction and in the EU/US; domain and package-name availability |
| Confusion with the reference project | None intended; FitOS must not be described as a fork | README wording review |
| Garmin implication | The name must not suggest Garmin affiliation | No Garmin marks in name/domain/icon |
| Open-source namespace | GitHub org/repo, npm scope (not published), Docker image name | Reserve before announcing |

If clearance fails, the codename is changed; because the name appears only in docs, the UI title, and image names, this is a cheap change if done before Phase 6.

---

## 8. Contribution policy (must exist before outside contributions)

Recommended, and required if the licence could ever change:

1. **DCO sign-off** on every commit (`Signed-off-by:`), plus
2. a short **CLA-lite** granting the project the right to relicense the contribution under the current licence *or any future version of it*, while the contributor keeps copyright.

Without one of these, the project's licence becomes permanently unchangeable once a second person contributes.

The reference project used a full CLA plus an app-store exception under AGPL §7 ([repository-audit.md](./repository-audit.md) §2.8). FitOS does not need the app-store exception unless it ships to stores — but it does need the relicensing grant if the licence decision in §2 might ever be revisited.

---

## 9. Attribution plan

A single `NOTICE.md` at the repository root, plus an in-app **About → Licences** screen that renders the same content.

```markdown
# Third-party notices

## FitOS licence
FitOS — Copyright (C) 2026 <author>.
Licensed under <CHOSEN LICENCE> (see LICENSE).

## Runtime dependencies
- React, React DOM, React Router, TanStack Query, Zustand, React Hook Form, Zod,
  Radix UI, Tailwind CSS — MIT. Copyright their respective authors.
- Apache ECharts — Apache License 2.0. Copyright The Apache Software Foundation.
  A copy of the licence is included at licenses/Apache-2.0.txt.
- Gin, pgx, sqlc, goose — MIT. Copyright their respective authors.
- PostgreSQL — PostgreSQL Licence. Copyright The PostgreSQL Global Development Group.
- Caddy — Apache License 2.0. Copyright The Caddy Authors.

## Fonts
- Inter — SIL Open Font License 1.1. Full text at licenses/OFL-Inter.txt.
- JetBrains Mono — SIL Open Font License 1.1. Full text at licenses/OFL-JetBrainsMono.txt.

## Exercise catalogue
- Seed exercises: original work, © the FitOS authors, licensed under <CHOSEN LICENCE>.
- Imported exercises: `source` and `license` are recorded per row; the canonical list is
  generated into this file at release time.

## Data sources
- Garmin Connect data is retrieved using the Garmin Connect Personal API with an API key
  created by the instance owner. Garmin, Garmin Connect, Body Battery, and HRV Status are
  trademarks of Garmin Ltd. or its subsidiaries. FitOS is not affiliated with or endorsed
  by Garmin.

## What is deliberately absent
- No third-party exercise images, animations, or videos are bundled.
- No content from the openGym project is included. FitOS is an independent implementation.
```

The in-app screen must be reachable without authentication in the app shell (it is not personal data), so a licence auditor can find it.

---

## 10. Licence risk register

| ID | Risk | Severity | Likelihood | Mitigation | Status |
|---|---|---|---|---|---|
| L-01 | A contributor pastes openGym code | High | Medium | Clean-room policy, PR template question, review checklist, provenance note | Open |
| L-02 | A contributor adds a third-party exercise image | High | Medium | CI: no binary media; catalogue rows require `license`; review | Open |
| L-03 | A new dependency is copyleft and incompatible | Medium | Medium | Licence scan in CI; §4 rule | Open |
| L-04 | Garmin terms restrict raw-payload storage | High | Medium | Read terms at Phase 3; retention configurable to 0 | **Blocking Phase 3** |
| L-05 | Garmin trademark misused in name/icon/domain | Medium | Low | §6.1 rules; release checklist | Open |
| L-06 | "FitOS" name conflicts with an existing mark | Medium | Medium | Clearance before public release (§7) | Open |
| L-07 | AI provider trains on submitted data | High | Low–Medium | Prefer no-training terms; local-model option; disclosure | Open |
| L-08 | `free-exercise-db` image provenance thinner than its Unlicense suggests | Medium | Medium | Data-only import; strip `images` | Mitigated by policy |
| L-09 | Missing OFL/Apache notices in the shipped artifact | Low | Medium | `NOTICE.md` + in-app screen generated at build time | Open |
| L-10 | Licence decided late, after outside contributions | High | Low | Decide before first public commit; contribution policy in §8 | **Blocking release** |
| L-11 | A user asks FitOS to import openGym's export | Medium | High | Importer is a documented *data* format (workouts are user's own data); the import must never ingest openGym catalogue media or text — only the user's logged records | Design constraint for Phase 6 |
| L-12 | Multi-tenant deployment violates Garmin's personal-use intent | High | Low (v1 is single-owner) | PRD assumption P1; documented in §6.1; revisit if multi-user ships | Open |

> **L-11 deserves emphasis.** Importing a user's *own* training log from another app is legitimate — it is their data. Importing that app's *catalogue* (exercise text and media) is not. Any future importer must map exercise names to FitOS's catalogue or create `custom` exercises, and must never copy foreign text or media.

---

## 11. Licensing acceptance criteria

| # | Criterion | Status |
|---|---|---|
| LC-1 | No file in the repository originates from openGym | Enforced by §3; verified at each release |
| LC-2 | No binary media in the repo other than fonts and the app icon | CI check |
| LC-3 | Every catalogue row has `source` and `license`; an `unknown` licence fails the build | [data-model.md](./data-model.md) §4 + build check |
| LC-4 | Every runtime dependency's licence is recorded here | Met (§4) |
| LC-5 | `NOTICE.md` and an in-app licence screen exist and are generated, not hand-maintained | Phase 2 |
| LC-6 | The project licence is chosen and `LICENSE` committed before the first public commit | **Met** — AGPL-3.0-or-later ([decisions.md](./decisions.md) D2) |
| LC-7 | Garmin's terms have been read and summarised, and retention defaults reflect them | **Open — blocking Phase 3** |
| LC-8 | The name has been cleared or changed | **Open — blocking release (§7)** |
| LC-9 | Contribution policy (DCO/CLA-lite) exists before outside contributions are accepted | Open |
| LC-10 | No Garmin mark appears in the product name, icon, or domain | Open — release checklist |
