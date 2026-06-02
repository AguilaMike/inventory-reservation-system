# Inventory Reservation System

A high-concurrency stock reservation system for Flash Sale environments. Users
hold inventory items for a 60-second window; the system guarantees zero
over-selling under concurrent load and exposes real-time inventory updates over
WebSockets.

> Built strictly with **Spec-Driven Development** (GitHub SpecKit): no
> application code is written until `tasks.md` is approved. See
> [`spec-kit-notes.md`](./spec-kit-notes.md) for the full SpecKit history.

## Tech Stack

| Layer        | Technology                                            |
| ------------ | ----------------------------------------------------- |
| Backend      | Go 1.26, Chi (`go-chi/chi/v5`)                        |
| Database     | PostgreSQL (latest stable), `pgx/v5` + `pgxpool`      |
| Migrations   | `pressly/goose` (SQL files in `db/migrations/`)       |
| Real-time    | WebSockets (`gorilla/websocket`, hub pattern)         |
| Frontend     | React + Vite + TypeScript (latest stable)             |
| Backend tests| `testing`, `testify`, `testcontainers-go`             |
| Frontend tests| Vitest + React Testing Library                       |

## Architecture

Onion Architecture with strict dependency inversion. Domain at the center; HTTP
and PostgreSQL adapters at the edges.

```
backend/
├── cmd/api/                  # Composition root
├── internal/
│   ├── domain/               # Entities, value objects, domain errors (zero deps)
│   ├── application/          # Use cases + ports (interfaces)
│   ├── infrastructure/       # pgx adapters, WebSocket hub
│   └── interfaces/http/      # Chi handlers, middleware, DTOs
└── pkg/                      # Framework-agnostic helpers
```

Persistence uses the **Repository + Unit of Work** pattern so the reserve flow
(idempotency check → row lock → stock update → reservation insert → idempotency
record) executes in a single transaction.

Full design: [`docs/initial-decisions.md`](./docs/initial-decisions.md) and
[`docs/data-access-strategy.md`](./docs/data-access-strategy.md).

## Concurrency Strategy

Three independent layers guarantee no over-selling:

1. **Application-level pessimistic locking** — every reserve and release
   operation begins with `SELECT ... FROM items WHERE id = $1 FOR UPDATE`
   inside a transaction. This serializes contending writers on the same item
   without blocking readers on other items.
2. **Database-level safety net** — the `items` table carries
   `CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)`. Even if a
   logic bug ever bypassed the application check, PostgreSQL would reject the
   UPDATE.
3. **Idempotency table** — a dedicated `idempotency_keys` row stores
   `(key, request_hash, response_body, reservation_id)` inside the same
   transaction as the reservation. Repeated requests with the same key never
   decrement stock twice.

TTL expiration uses **lazy evaluation + a 5-second server tick**: reads filter
`expires_at > NOW()` so expired reservations are invisible immediately, and the
tick reclaims stock and broadcasts `inventory.updated` / `reservation.expired`
events over the WebSocket hub.

Rejected alternatives (Redis distributed locks, optimistic versioning) and the
reasoning behind each rejection live in
[`docs/initial-decisions.md`](./docs/initial-decisions.md).

## Repository Layout

```
.
├── backend/                  # Go service (see Architecture)
├── frontend/                 # React + Vite + TS app
├── db/
│   ├── migrations/           # goose SQL migrations
│   └── seed.sql              # Seed data for review
├── contracts/
│   └── openapi.yaml          # REST API contract
├── specs/001-reservation/    # SpecKit artifacts (spec, plan, tasks)
├── .specify/                 # SpecKit internals (memory/constitution.md, etc.)
├── docs/                     # Pre-SDD context (challenge brief, decisions, visual ref)
├── CLAUDE.md                 # Working agreement with the LLM
├── spec-kit-notes.md         # Commands, assumptions, pivots, time log
└── README.md                 # This file
```

## How to Run

Full step-by-step (prerequisites, env vars, the demo walkthrough) lives in
[`specs/001-reservation-system/quickstart.md`](./specs/001-reservation-system/quickstart.md).

There are three ways to run the system: Docker automatic (one command),
Docker manual (build/run each image yourself), and native dev.

### Option 1 — Docker, automatic (one command, reviewer-friendly)

```bash
docker compose up --build      # add -d to run detached
```

Builds and starts all three services — Postgres + the Go API + the React
SPA. The backend `depends_on` Postgres with `condition: service_healthy`,
so it only starts once the DB is ready, then applies migrations and the
seed on boot. Open **http://localhost:5173** (API on
**http://localhost:8080**). Stop with `docker compose down` (add `-v` to
also drop the Postgres data volume).

### Option 2 — Docker, manual (build and run each image)

For when you want to build/inspect the images individually rather than let
compose orchestrate everything.

```bash
# 1. Database (compose manages just the postgres service)
docker compose up -d postgres

# 2. Backend image — build context is the REPO ROOT (the image needs both
#    backend/ and db/), so -f points at the Dockerfile and "." is the context.
docker build -f backend/Dockerfile -t reservation-backend .
docker run --rm -p 8080:8080 \
  -e DATABASE_URL="postgres://reservation:reservation@host.docker.internal:5432/reservation?sslmode=disable" \
  -e HTTP_ADDR=":8080" -e LOG_LEVEL=INFO \
  reservation-backend

# 3. Frontend image — context is frontend/. The API base URL is baked in at
#    build time (defaults to http://localhost:8080); override with --build-arg.
docker build -t reservation-frontend ./frontend
docker run --rm -p 5173:80 reservation-frontend
```

> On Linux without `host.docker.internal`, either add
> `--add-host=host.docker.internal:host-gateway` to the backend `docker run`,
> or point `DATABASE_URL` at the host IP / run the backend on the compose
> network. Option 1 avoids this entirely by wiring the services together.

### Option 3 — Native dev (recommended while coding)

```bash
make up        # start PostgreSQL only (docker compose)
make migrate   # apply goose migrations (optional; the server also migrates on boot)
make run       # start the Go API on :8080 (applies migrations + seed, then listens)

cd frontend && npm install && npm run dev   # Vite dev server on :5173
```

The API and the Vite dev server run on different origins; CORS is open for the
dev origin. Key env vars (all have sensible defaults): `DATABASE_URL`,
`HTTP_ADDR` (`:8080`), `LOG_LEVEL`, `EXPIRATION_TICK_INTERVAL` (`5s`).

Quick sanity check:

```bash
curl localhost:8080/healthz     # {"status":"ok"}
curl localhost:8080/items       # the six seeded items
```

## How to Run Tests

Detailed in [`quickstart.md` §5](./specs/001-reservation-system/quickstart.md).
Summary:

```bash
# Backend — domain unit tests, fast, no Docker:
cd backend && go test ./internal/domain/...

# Backend — full suite incl. the four concurrency proofs (needs Docker for
# testcontainers). -p 1 serializes container startup so Docker isn't saturated:
cd backend && go test ./... -race -count=10 -p 1

# Frontend — Vitest (WS backoff, reconnect re-sync, dispatch):
cd frontend && npm test

# OpenAPI contract lint + drift check:
make openapi-lint
```

The **four constitutional concurrency tests** (the challenge rubric) live in
`backend/internal/infrastructure/postgres/`:

| Test | Guarantee |
| ---- | --------- |
| `TestReserve_LastUnit_Concurrent` | 50 goroutines, 1 unit → exactly 1 succeeds |
| `TestReserve_TenSlots_HundredRequests` | 100 goroutines, 10 units → exactly 10 succeed |
| `TestReserve_SameIdempotencyKey_Parallel` | same key in parallel → one reservation, stock decremented once |
| `TestRelease_TwiceIdempotent` | double release (seq + parallel) → stock returned once |

All four must pass under `-race -count=10` (Constitution Principle II).

## LLM Used and Why

**Claude (via Claude Code), Opus 4.8 1M context.**

- Long-context architectural reasoning: the full SpecKit chain (constitution →
  spec → clarify → plan → tasks → analyze → implement) requires keeping
  hundreds of pages of artifacts in working memory; the 1M context window
  prevents losing earlier decisions during later phases.
- Native SpecKit integration: each SpecKit phase is exposed as a Claude Code
  skill (`/speckit.constitution`, `/speckit.specify`, etc.), so the workflow is
  enforced by tooling, not memory.
- Strong Go and TypeScript code generation, with explicit awareness of
  concurrency primitives, PostgreSQL row-locking semantics, and idiomatic
  patterns in both stacks.

The full LLM chat history is submitted alongside this repository as required
by the challenge.

## Time Spent

The per-phase breakdown (constitution → spec → clarify → plan → tasks →
analyze → implement, plus the foundational pre-SDD context) is tracked in
[`spec-kit-notes.md` → "Time Log"](./spec-kit-notes.md). Totals are finalized
at submission time.
