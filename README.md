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

<!-- TBD after /speckit.implement: docker-compose up, env vars, migrations, seed, ports -->

## How to Run Tests

<!-- TBD after tests are written. Will document:
     - Backend: go test ./... -race -count=10 (concurrency + idempotency tests via testcontainers)
     - Frontend: npm test (Vitest)
     - Required tests per the challenge:
       Go: 50+ concurrent reservations; 100 concurrent → 10 success / 90 reject;
           idempotent reserve; idempotent release.
       React: timer logic unit tests; reserve happy-path; insufficient stock error.
-->

## LLM Used and Why

**Claude (via Claude Code), Opus 4.7 1M context.**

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

<!-- TBD; updated at submission time. The running log is maintained in
     spec-kit-notes.md → "Time Log" section. -->
