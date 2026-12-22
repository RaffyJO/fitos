# Third-party notices

FitOS — Copyright (C) 2026 the FitOS authors.
FitOS is licensed under the **GNU Affero General Public License v3.0 or later**
(see [LICENSE](LICENSE)).

AGPL-3.0 §13: if you run a **modified** FitOS as a network service, you must offer
the users of that service the Corresponding Source of your modified version.

---

## Runtime dependencies

### Frontend

| Package | Licence |
|---|---|
| `react`, `react-dom` | MIT |
| `react-router-dom` | MIT |
| `@tanstack/react-query` | MIT |

### Backend

| Package | Licence |
|---|---|
| `github.com/gin-gonic/gin` | MIT |
| `github.com/jackc/pgx/v5` | MIT |
| `github.com/google/uuid` | BSD-3-Clause |
| `golang.org/x/crypto` | BSD-3-Clause |
| `gopkg.in/yaml.v3` (tests) | MIT / Apache-2.0 |

### Build and test tooling

| Package | Licence |
|---|---|
| `vite` | MIT |
| `tailwindcss`, `@tailwindcss/vite` | MIT |
| `@vitejs/plugin-react` | MIT |
| `typescript` | Apache-2.0 |
| `vitest`, `jsdom`, `@testing-library/*` | MIT |

### Infrastructure images

| Image | Licence |
|---|---|
| `postgres` | PostgreSQL Licence |
| `nginx` | BSD-2-Clause |
| `gcr.io/distroless/static-debian12` | Apache-2.0 |

Copyright in each dependency remains with its respective authors.

## Fonts

No web fonts are bundled in this release. The design system specifies Inter and
JetBrains Mono (both SIL Open Font License 1.1); when they are vendored, their
licence files must ship alongside them.

## Exercise catalogue

Every seeded exercise name, classification and instruction in
`services/api/migrations/0002_seed_catalogue.sql` is original text written for
FitOS and is covered by the project licence. Each row records its `source` and
`license`; a row with an unknown licence fails the release build.

**No third-party exercise images, animations, videos or datasets are bundled.**
This is deliberate: the exercise media distributed by similar projects is
separately licensed and may not be reused (see [docs/licensing.md](docs/licensing.md) §5).

## Data sources

Garmin Connect data is retrieved using the Garmin Connect Personal API, with an API
key the instance owner creates for their own account. Garmin, Garmin Connect, Body
Battery and HRV Status are trademarks of Garmin Ltd. or its subsidiaries. FitOS is
not affiliated with or endorsed by Garmin.

Garmin ingestion is **disabled by default and not implemented in this release**.
