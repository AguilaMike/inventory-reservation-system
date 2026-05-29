# Implementation Plan: Reservation System

**Branch**: `001-reservation-system` | **Date**: 2026-05-28 | **Spec**: [./spec.md](./spec.md)

**Input**: Feature specification from `/specs/001-reservation-system/spec.md`

## Summary

The Reservation System is a high-concurrency Flash-Sale stock hold service. Anonymous
shoppers browse a seeded inventory, reserve N units of an item for a 60-second window,
and either release the hold manually or let it expire. The system must guarantee zero
over-selling under at least 100 concurrent reserve requests against a single item,
make reserve/release idempotent under retries, and reflect every state change in
real time across all connected browsers within 1 second.

The technical approach is encoded directly by the Constitution and by
`docs/initial-decisions.md` + `docs/data-access-strategy.md`: a Go 1.26 backend
exposing a Chi REST API, persisting through `pgx/v5` + `pgxpool` with PostgreSQL
row-level pessimistic locking (`SELECT ... FOR UPDATE`) inside a `Unit of Work`
transaction; a dedicated `idempotency_keys` table; a 5-second server tick for TTL
reclamation; and a `gorilla/websocket` hub broadcasting `inventory.updated`,
`reservation.expired`, and `reservation.released` events. The frontend is a
React + Vite + TypeScript SPA that subscribes to the WebSocket, persists its
created reservation IDs in `localStorage`, and re-syncs on reconnect.

## Technical Context

**Language/Version**: Go 1.26 (backend); TypeScript 5.x on React 18.x via Vite (frontend).

**Primary Dependencies**:
- Backend: `github.com/go-chi/chi/v5`, `github.com/jackc/pgx/v5` + `pgxpool`,
  `github.com/pressly/goose/v3`, `github.com/gorilla/websocket`,
  `github.com/google/uuid`, `log/slog` (stdlib structured logging).
- Backend tests: `github.com/stretchr/testify`,
  `github.com/testcontainers/testcontainers-go` (Postgres module).
- Frontend: React 18, Vite, TypeScript, Vitest + React Testing Library.

**Storage**: PostgreSQL (latest stable; image `postgres:16` for local/CI parity).
Three tables: `items`, `reservations`, `idempotency_keys`. Schema and indexes are
locked by `docs/data-access-strategy.md` §7; this plan extends it with the
`reservation_code BIGINT GENERATED ALWAYS AS IDENTITY` column required by FR-020
(rationale in `research.md` R-09).

**Testing**:
- Domain unit tests: pure Go, no DB.
- Backend integration tests: real PostgreSQL via `testcontainers-go`; goose
  migrations applied per suite; tests reset state via `TRUNCATE`.
- Required concurrency tests (Constitution Principle II) run under
  `go test ./... -race -count=10`.
- Frontend unit / component tests: Vitest + React Testing Library.

**Target Platform**: Linux server (backend, deployable as a single binary +
`db/migrations/`); modern evergreen browsers (frontend).

**Project Type**: Web application (separate `backend/` and `frontend/` trees,
plus repo-root `db/migrations/` and `contracts/`).

**Performance Goals**: Correctness under at least 100 concurrent
`POST /reservations` against a single item (Constitution II, SC-001). No absolute
RPS target is specified by the challenge; the row lock is the bottleneck by design.
Real-time fanout latency: WebSocket clients see state changes within 1 second of
the underlying transaction commit (SC-004).

**Constraints**:
- Zero over-selling, enforced by both `SELECT ... FOR UPDATE` and a
  `CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)` constraint.
- TTL reclamation within 5 seconds of the 60-second deadline (FR-012, SC-005);
  read queries additionally apply lazy expiration so the window between ticks
  cannot return stale stock.
- No ORM, no `sqlc`, no Redis, no app-level mutexes (Constitution IV, II).
- Rate limiting and abuse protection are explicitly out of scope (FR rationale
  in spec.md Clarifications).
- Privacy of originator company: no name reference may appear in any artifact
  (Constitution Technical Standards).

**Scale/Scope**:
- Six seeded items (spec.md Assumptions), chosen so the dashboard shows
  available / partial / out-of-stock states simultaneously.
- Single shared inventory pool; no multi-tenancy, no per-channel allocation.
- One PostgreSQL instance; no read replicas; pool sized via `DB_MAX_CONNS`
  (default 25) / `DB_MIN_CONNS` (default 2).
- WebSocket hub holds connections in-process; horizontal scaling is out of
  scope for this challenge.

## Constitution Check

*GATE: Must pass before Phase 0 research. Re-checked after Phase 1 design.*

The gates below restate the seven Constitution principles as binary checks. Each
maps to the artifact (spec.md / plan.md / contracts/ / data-model.md / code) where
the principle is enforced.

| # | Principle | Gate | Status |
|---|-----------|------|--------|
| I | Spec-Driven Development | `spec.md` exists, was clarified, and is committed before this plan. No application code has been written. | ✅ PASS (commit `0736bcd`; working tree clean entering /speckit.plan). |
| II | Concurrency Correctness | Plan binds the reserve path to `pgx.Tx` + `SELECT ... FOR UPDATE` + `CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)`. Required tests enumerated in `research.md` (R-08) and reflected in `quickstart.md`. | ✅ PASS. |
| III | Idempotency First-Class | Plan binds `POST /reservations` to the `idempotency_keys` table and `(key, request_hash, response_body, reservation_id)` semantics; `DELETE /reservations/:id` short-circuits on `released`/`expired`. Both flows documented in `contracts/openapi.yaml` and `data-model.md`. | ✅ PASS. |
| IV | No ORMs; Explicit SQL | Plan stack is `pgx/v5` + plain SQL strings; `sqlc` / GORM / Ent are explicitly rejected. `db/migrations/` holds raw `.sql` files run by `pressly/goose`. | ✅ PASS. |
| V | Onion Architecture + UoW | Plan's `backend/` layout matches `domain → application → infrastructure → interfaces/http`; reserve/release flows are wrapped in a single `UnitOfWork.Do(ctx, fn)` per use case. | ✅ PASS. |
| VI | Edge Cases Enumerated | `spec.md` Edge Cases (1)-(10) cover the Constitution's required list. This plan does not add new ones; it only mechanizes them. | ✅ PASS. |
| VII | Language Discipline | This plan, `research.md`, `data-model.md`, `contracts/openapi.yaml`, and `quickstart.md` are written in English. User conversation continues in Spanish. | ✅ PASS. |

Initial gate result: **all 7 gates PASS**. No entries required in *Complexity
Tracking*. Re-evaluation after Phase 1 is recorded at the end of this file.

## Project Structure

### Documentation (this feature)

```text
specs/001-reservation-system/
├── plan.md              # This file
├── research.md          # Phase 0 output
├── data-model.md        # Phase 1 output
├── quickstart.md        # Phase 1 output
├── contracts/
│   └── openapi.yaml     # Phase 1 output (REST contract)
├── checklists/
│   └── requirements.md  # From /speckit.specify (already 16/16 passing)
└── tasks.md             # Phase 2 output (/speckit-tasks command — NOT created here)
```

### Source Code (repository root)

```text
backend/
├── cmd/
│   └── api/
│       └── main.go                  # Composition root: pool, migrations, hub, ticker, server
├── internal/
│   ├── domain/                      # ZERO external deps (Constitution V)
│   │   ├── item.go                  # Item entity + Reserve/Release invariants
│   │   ├── reservation.go           # Reservation entity + status transitions
│   │   ├── idempotency.go           # IdempotencyRecord value object
│   │   └── errors.go                # Sentinel domain errors
│   ├── application/
│   │   ├── ports/
│   │   │   ├── repositories.go      # ItemRepository, ReservationRepository, IdempotencyRepository
│   │   │   ├── unit_of_work.go      # UnitOfWork, Tx
│   │   │   ├── broadcaster.go       # Broadcaster (WebSocket fanout port)
│   │   │   └── clock.go             # Clock (Now()) for deterministic tests
│   │   └── usecases/
│   │       ├── list_inventory.go    # GET /items
│   │       ├── reserve_item.go      # POST /reservations
│   │       ├── release_reservation.go  # DELETE /reservations/:id
│   │       └── reclaim_expired.go   # Ticker work
│   ├── infrastructure/
│   │   ├── postgres/
│   │   │   ├── pool.go              # pgxpool setup from env
│   │   │   ├── unit_of_work.go      # UnitOfWork adapter
│   │   │   ├── item_repository.go
│   │   │   ├── reservation_repository.go
│   │   │   └── idempotency_repository.go
│   │   ├── ws/
│   │   │   ├── hub.go               # Connection registry + fanout
│   │   │   └── client.go            # Per-connection reader/writer goroutines
│   │   ├── broadcaster/
│   │   │   └── noop.go              # No-op Broadcaster used until the hub lands (Phase 5)
│   │   ├── ticker/
│   │   │   └── ticker.go            # 5s loop calling ReclaimExpired
│   │   └── logging/
│   │       └── logger.go            # slog JSON handler factory (FR-021, research.md R-10)
│   ├── interfaces/
│   │   └── http/
│   │       ├── router.go            # Chi router wiring
│   │       ├── errors.go            # Domain-error → HTTP status/code envelope mapper
│   │       ├── middleware/          # request-id, logging, recovery, idempotency-key extractor
│   │       ├── handlers/
│   │       │   ├── inventory.go     # GET /items
│   │       │   ├── reservations.go  # POST /reservations, DELETE /reservations/:id
│   │       │   ├── health.go        # GET /healthz, GET /readyz
│   │       │   └── websocket.go     # GET /ws (upgrade + hub registration)
│   │       └── dto/                 # Request/response DTOs + canonical JSON hashing
│   └── testutil/
│       └── postgres.go              # testcontainers-go Postgres helper for integration tests
└── go.mod

db/
└── migrations/
    ├── 0001_init.up.sql             # items, reservations, idempotency_keys + indexes + CHECKs
    ├── 0001_init.down.sql
    ├── 0002_reservation_code.up.sql # Adds reservation_code IDENTITY column (FR-020)
    └── 0002_reservation_code.down.sql

contracts/
└── openapi.yaml                     # Authoritative REST contract (FR-014)

frontend/
├── src/
│   ├── api/                         # fetch wrappers + generated TS types (when applicable)
│   ├── ws/                          # WebSocket client + reconnect logic
│   ├── components/
│   │   ├── InventoryGrid.tsx
│   │   ├── ItemCard.tsx
│   │   ├── ReservationSidebar.tsx
│   │   ├── ReservationRow.tsx       # Countdown timer + Release button
│   │   └── Toast.tsx                # "Item Taken" / error notifications
│   ├── state/                       # Reservation-id localStorage + in-memory store
│   ├── App.tsx
│   └── main.tsx
├── tests/                           # Vitest + RTL
├── index.html
└── vite.config.ts

docs/                                # Already populated (challenge-brief, constraints, etc.)
.specify/                            # SpecKit memory + templates (already present)
spec-kit-notes.md                    # Phase log + assumptions + pivots
CLAUDE.md                            # Agent context (will be updated to reference this plan)
```

**Structure Decision**: Web application layout (Option 2 in the template).
`backend/` and `frontend/` are independent build units; `db/migrations/` and
`contracts/` live at the repo root so they are not "owned" by either side — the
backend embeds migrations via the goose Go API (no `cd backend` required for
testcontainers), and the OpenAPI contract is the source of truth for both the
backend handlers (FR-014) and the frontend's typed fetch layer. The Onion layout
under `backend/internal/` directly mirrors Constitution Principle V.

## Complexity Tracking

> Filled only if Constitution Check has violations that must be justified.

No violations; all seven gates pass cleanly. This table is intentionally empty.

| Violation | Why Needed | Simpler Alternative Rejected Because |
|-----------|------------|-------------------------------------|
| —         | —          | —                                    |

## Post-Design Constitution Re-Check

*Executed after Phase 1 artifacts (`data-model.md`, `contracts/openapi.yaml`,
`quickstart.md`) were generated.*

| # | Principle | Re-Check | Status |
|---|-----------|----------|--------|
| I | SDD Mandatory | No application code added in this phase; only design artifacts under `specs/001-reservation-system/`. | ✅ PASS |
| II | Concurrency Correctness | `data-model.md` §3 codifies the reserve transaction; `openapi.yaml` reflects the `409 insufficient_stock` and `409 idempotency_conflict` distinction; `quickstart.md` documents the `go test -race -count=10` command and the four required tests. | ✅ PASS |
| III | Idempotency | `data-model.md` §2 defines `IdempotencyRecord`; `openapi.yaml` requires `Idempotency-Key` on `POST /reservations` and documents both the replay and conflict responses. | ✅ PASS |
| IV | No ORM | Plan and design artifacts assume `pgx` + plain SQL throughout; no schema generator is invoked. | ✅ PASS |
| V | Onion + UoW | `data-model.md` §4 places entities in `domain/`, ports in `application/`, repositories in `infrastructure/postgres/`. UoW envelope documented. | ✅ PASS |
| VI | Edge Cases | Every Edge Case in `spec.md` maps to either an OpenAPI response code, a domain invariant, or a flow in `data-model.md` (cross-reference table in §6 of `data-model.md`). | ✅ PASS |
| VII | Language | All design artifacts authored in English. | ✅ PASS |

**Post-design gate result**: 7/7 PASS. Plan is ready to feed `/speckit.tasks`.
