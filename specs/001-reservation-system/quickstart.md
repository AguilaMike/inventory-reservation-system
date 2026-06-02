# Quickstart: Reservation System

**Phase**: 1 (Design & Contracts).
**Audience**: a reviewer or a new contributor who has just cloned the repo and
wants to run the system, the tests, or the four concurrency proofs without
reading every doc first.

This file is the "from zero to a working dashboard" path. It deliberately does
not duplicate `docs/` (background and decisions) or `spec.md` (requirements);
it points at them where useful.

---

## 1. Prerequisites

| Tool        | Version                  | How to verify              |
|-------------|--------------------------|----------------------------|
| Go          | 1.26 (latest stable)     | `go version`               |
| Node        | 20 LTS                   | `node --version`           |
| npm         | 10+                      | `npm --version`            |
| Docker      | Engine 24+               | `docker info`              |
| `make`      | any reasonably modern    | `make --version`           |

PostgreSQL is *not* required as a host-installed dependency: local development
runs Postgres in Docker, and integration tests run it via
`testcontainers-go`.

---

## 2. First-time setup (one shell, one command)

```bash
make bootstrap
```

The `bootstrap` target (defined in `backend/Makefile` and forwarded from the
repo root) will:

1. `go mod download` for the backend.
2. Pull the `postgres:16` image so the first `make up` is instant.
3. `npm ci` inside `frontend/`.
4. Print the next commands to run.

> Don't have `make`? The same three commands manually:
>
> ```bash
> (cd backend && go mod download)
> docker pull postgres:16
> (cd frontend && npm ci)
> ```

---

## 3. Running the stack locally

### Option A — one command (reviewer-friendly)

```bash
docker compose up --build
```

Builds and starts all three services — Postgres, the Go API, the React SPA.
The backend `depends_on` Postgres `condition: service_healthy`, so it only
starts once the database is ready, then applies `db/migrations/` and
`db/seed.sql` on boot. Open `http://localhost:5173` (API on
`http://localhost:8080`). Stop with `docker compose down` (add `-v` to also
drop the data volume).

### Option B — native dev (recommended while coding)

Two terminals:

**Terminal 1 — backend + database:**

```bash
make up                  # start Postgres in Docker (port 5432, ephemeral volume)
make migrate             # applies db/migrations/ via goose (idempotent)
make run                 # starts backend on :8080; logs JSON to stdout
```

**Terminal 2 — frontend dev server:**

```bash
cd frontend
npm run dev              # Vite dev server on :5173
```

`make up` starts only the Postgres service (it targets that one service), so
the native-dev path doesn't build the API/SPA images.

Open `http://localhost:5173` in two browser tabs to exercise the real-time
sync path (User Story 3).

The backend reads its configuration from environment variables; see
`docs/data-access-strategy.md` §9. Sane defaults are baked into `make run`:

| Variable                     | Default for `make run`                                  |
|------------------------------|---------------------------------------------------------|
| `DATABASE_URL`               | `postgres://reservation:reservation@localhost:5432/reservation?sslmode=disable` |
| `DB_MAX_CONNS`               | 25                                                       |
| `DB_MIN_CONNS`               | 2                                                        |
| `DB_MAX_CONN_LIFETIME`       | 30m                                                      |
| `EXPIRATION_TICK_INTERVAL`   | 5s                                                       |
| `HTTP_ADDR`                  | `:8080`                                                  |
| `LOG_LEVEL`                  | `INFO`                                                   |

Override on the command line: `LOG_LEVEL=DEBUG make run`.

---

## 4. Sanity check the API

After `make run`:

```bash
# Liveness
curl -s http://localhost:8080/healthz
# {"status":"ok"}

# Readiness (touches the DB)
curl -s http://localhost:8080/readyz
# {"status":"ok"}

# Inventory
curl -s http://localhost:8080/items | jq
# {"items":[ ... six seeded items ... ]}

# Reserve 3 units of Vintage Camera
VINTAGE_CAMERA="11111111-1111-4111-8111-111111111111"
KEY="$(uuidgen)"
curl -s -X POST http://localhost:8080/reservations \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $KEY" \
  -d "{\"item_id\":\"$VINTAGE_CAMERA\",\"quantity\":3}" | jq

# Replay the same call with the same key+payload → same response, no extra decrement
curl -s -X POST http://localhost:8080/reservations \
  -H "Content-Type: application/json" \
  -H "Idempotency-Key: $KEY" \
  -d "{\"item_id\":\"$VINTAGE_CAMERA\",\"quantity\":3}" | jq

# Release a reservation (replace RES_ID with the id from above)
curl -s -X DELETE "http://localhost:8080/reservations/$RES_ID" | jq
```

The OpenAPI contract at `specs/001-reservation-system/contracts/openapi.yaml`
is authoritative for every endpoint shown above (FR-014).

---

## 5. Running the test suites

### 5.1 Backend — domain unit tests (fast, no Docker)

```bash
(cd backend && go test ./internal/domain/... -count=1)
```

### 5.2 Backend — full suite, including the four concurrency proofs

This is the gate Constitution Principle II requires to be green:

```bash
(cd backend && go test ./... -race -count=10)
```

`testcontainers-go` will start a fresh `postgres:16` container per integration
suite; allow ~30 s overhead on the first invocation while images warm up.

The four mandatory tests (see `research.md` R-08) live in
`backend/internal/infrastructure/postgres/` and
`backend/internal/interfaces/http/`:

| Test name                                  | Validates                                   |
|--------------------------------------------|---------------------------------------------|
| `TestReserve_LastUnit_Concurrent`          | Race for the single remaining unit.         |
| `TestReserve_TenSlots_HundredRequests`     | 100 concurrent reserves → exactly 10 win.   |
| `TestReserve_SameIdempotencyKey_Parallel`  | Duplicate `Idempotency-Key` returns 1 row.  |
| `TestRelease_TwiceIdempotent`              | Double DELETE returns stock exactly once.   |

### 5.3 Frontend tests

```bash
cd frontend
npm test                 # Vitest + React Testing Library, one shot
npm run test:watch       # watch mode
```

### 5.4 OpenAPI lint

```bash
make openapi-lint        # runs redocly/openapi-cli (or equivalent) against contracts/openapi.yaml
```

---

## 6. End-to-end walkthrough (the demo)

1. `make up && make migrate && make run` in terminal 1.
2. `cd frontend && npm run dev` in terminal 2.
3. Open **two** browser windows at `http://localhost:5173`.
4. **Window A**: reserve 3 units of Vintage Camera. Watch the sidebar entry
   appear with the `#RES-001` short code (FR-020) and a 00:60 countdown.
5. **Window B**: confirm the dashboard updated to "9 available" within 1
   second without a refresh (SC-004).
6. **Window B**: try to reserve 10 units of Acoustic Guitar (total 5) — see
   the `insufficient_stock` error surface as a toast.
7. **Window A**: click Release on the Vintage Camera reservation. Window B
   should show "12 available" again within 1 second.
8. **Window A**: reserve 1 unit and wait 60 s without acting. Watch the row
   transition to an expired visual state, then disappear, when the server
   tick fires.
9. **Window A**: disconnect the network (DevTools → Offline) for 10 s, then
   reconnect. The dashboard must reconcile within 1 s without a manual
   refresh (SC-007).

If every step above behaves as described, the system meets every success
criterion in `spec.md`.

---

## 7. Where things live

| You want to…                               | Look at                                                |
|--------------------------------------------|--------------------------------------------------------|
| Understand WHY a decision was made         | `docs/initial-decisions.md`, `docs/data-access-strategy.md` |
| Understand WHAT the system does            | `specs/001-reservation-system/spec.md`                 |
| Understand HOW it is built                 | `specs/001-reservation-system/plan.md`, this file      |
| See the REST contract                      | `specs/001-reservation-system/contracts/openapi.yaml`  |
| See the domain model                       | `specs/001-reservation-system/data-model.md`           |
| See the resolved technical questions       | `specs/001-reservation-system/research.md`             |
| See the project's non-negotiable rules     | `.specify/memory/constitution.md`                      |
| See the SDD process log                    | `spec-kit-notes.md`                                    |

---

## 8. Cleanup

```bash
make down                # stops the Postgres container; the named volume persists
make clean               # also removes the volume and the test cache
```
