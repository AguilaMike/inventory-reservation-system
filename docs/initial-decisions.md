# Pre-Approved Technical Decisions

These decisions were made during initial planning before SDD phases began.
They feed into `/speckit.constitution` and `/speckit.plan`.

For implementation-level detail on persistence (driver, pool, repositories, schema,
migrations, testing), see [`data-access-strategy.md`](./data-access-strategy.md).

## 0. Language and Framework Versions

| Component        | Version                                | Rationale                          |
| ---------------- | -------------------------------------- | ---------------------------------- |
| Go               | 1.26 (latest stable as of 2026-05-27)  | Challenge requires latest stable.  |
| Router           | `github.com/go-chi/chi/v5`             | See section 7.                     |
| DB driver        | `github.com/jackc/pgx/v5`              | Native PG types, explicit tx ctl.  |
| Pool             | `pgxpool` (pgx-native)                 | Tight integration with pgx.        |
| Migrations       | `github.com/pressly/goose/v3`          | See section 8.                     |
| WebSockets       | `github.com/gorilla/websocket`         | De-facto standard; hub pattern.    |
| Testing helpers  | `github.com/stretchr/testify`          | Assertions + suites.               |
| Integration DB   | `github.com/testcontainers/testcontainers-go` | Real Postgres per test suite. |
| Logging          | `log/slog` (stdlib)                    | Structured, zero extra deps.       |
| UUID             | `github.com/google/uuid`               | RFC-4122 v4 via `crypto/rand`; FR-019 requires a cryptographically secure RNG. |

## 1. Concurrency Strategy: PostgreSQL Row-Level Locking
**Choice**: `SELECT ... FOR UPDATE` inside a transaction, plus a `CHECK (available_stock >= 0)` constraint as a safety net.

**Why**:
- Pessimistic locking is appropriate for high-contention Flash Sale scenarios.
- The CHECK constraint guarantees the database rejects any logic bug that would cause overselling.
- No need for Redis or external coordination at this scale.

**Rejected alternative**: Optimistic locking with version columns. Simpler in code, but causes retry storms under heavy contention.

## 2. TTL Expiration: Lazy Evaluation + Server Tick
**Choice**: Reservations carry an `expires_at` timestamp. Every read filters out expired rows (`WHERE expires_at > NOW() AND status = 'active'`). A lightweight server tick every 5 seconds runs a cleanup query and broadcasts changes via WebSocket.

**Why**:
- Lazy expiration eliminates "ghost stock" without a separate worker process.
- The 5s tick ensures the dashboard reflects expirations even with no user activity.
- A dead background goroutine cannot silently break the system.

## 3. Idempotency: Dedicated Table
**Choice**: Table `idempotency_keys (key, request_hash, response_body, reservation_id, created_at)`.

On `POST /reservations`:
- If key exists and `request_hash` matches → return the stored response.
- If key exists and `request_hash` differs → 409 Conflict.
- If key doesn't exist → process normally, store result inside the same transaction.

For `DELETE /reservations/:id`: handled at the reservation state level. State machine: `active → released | expired`. Repeated DELETEs on a released reservation return 200 OK with the same response body.

## 4. Real-Time Sync: WebSockets via Hub Pattern
**Choice**: Single WebSocket hub in the backend (gorilla/websocket). Clients subscribe to inventory changes; backend broadcasts on every state change.

**Events**:
- `inventory.updated`: item stock changed.
- `reservation.expired`: a specific reservation expired.
- `reservation.released`: a reservation was manually released.

## 5. Architecture: Onion
**Choice**: Onion architecture for the backend.

**Why**:
- Project is small enough that full Hexagonal would be over-engineering.
- Onion still enforces dependency inversion (domain at the center).
- Easier to onboard reviewers.

**Layers (inside-out)**:
1. `domain/` — Entities, value objects, domain errors. Zero dependencies.
2. `application/` — Use cases and ports (interfaces). Depends only on `domain/`.
3. `infrastructure/` — PostgreSQL adapters, WebSocket hub. Implements ports.
4. `interfaces/http/` — Chi handlers, middleware, DTOs. Wires everything.

`pkg/` is reserved for framework-agnostic helpers (HTTP response helpers, structured
logging wrapper). Anything domain-specific stays under `internal/`. If `pkg/` ends up
empty by the end of the project, it is removed before submission.

## 6. LLM: Claude (via Claude Code) with GitHub SpecKit
**Why**:
- Strong long-context architectural reasoning.
- High-quality Go and React/TypeScript code generation.
- Native integration with SpecKit via the Claude Code agent.
- Will be documented in the final `README.md`.

## 7. HTTP Router: Chi
**Choice**: `github.com/go-chi/chi/v5`.

**Why**:
- Handlers remain `http.HandlerFunc` — no coupling to a framework-specific context type.
  This preserves the Onion boundary and keeps handler tests trivial with `httptest`.
- Middleware uses the standard `http.Handler` chain, so we can mix Chi middleware,
  community middleware, or stdlib middleware without adapters.
- Comparable performance to Gin for our workload (routing is not the bottleneck;
  the row-level lock is).

**Rejected alternatives**:
- **Gin**: faster claims, but couples handlers to `gin.Context`. Hurts testability
  and the architecture rubric.
- **Standard library only**: viable in Go 1.22+ with the new `ServeMux` patterns,
  but Chi gives us mature middleware (logging, recovery, request ID, real IP)
  out of the box.

## 8. Database Migrations: pressly/goose
**Choice**: `github.com/pressly/goose/v3`, SQL-based migrations in `db/migrations/`.

**Why**:
- Dual API: CLI for local dev (`goose up`) AND embeddable Go API. The embedded API
  lets us run migrations from `main.go` at startup and from integration tests
  (testcontainers) without shelling out to a binary.
- SQL files (`0001_init.sql` with goose `-- +goose Up` / `-- +goose Down`
  directives) match the "no ORM" constraint and keep schema changes
  reviewable line-by-line. (Convention discovered during T009 verification
  — see `spec-kit-notes.md` 2026-05-30; goose does not support the
  `.up.sql` / `.down.sql` split that `golang-migrate/migrate` uses.)
- Lighter footprint than `golang-migrate/migrate` for embedding.

## 9. Persistence Pattern: Repository + Unit of Work
**Choice**: ports in `application/`, adapters in `infrastructure/postgres/`, a
single `UnitOfWork.Do(ctx, func(tx) { ... })` envelope per use case.

**Why**:
- The reserve flow MUST span one transaction (idempotency check → `FOR UPDATE` lock
  → stock update → reservation insert → idempotency record). Per-repository
  transactions would break serializability and make the row lock useless.
- Repositories accept the `Tx` instead of holding a pool reference, so the same
  repository works inside or outside a transaction.

Full schema, query catalog, and flow diagrams live in `data-access-strategy.md`.
