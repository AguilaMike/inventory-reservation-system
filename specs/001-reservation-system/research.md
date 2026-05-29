# Research: Reservation System

**Phase**: 0 (Outline & Research) — input to `plan.md`.
**Status**: All `NEEDS CLARIFICATION` from `plan.md` Technical Context resolved.

This document consolidates the technical decisions that feed the implementation
plan. Most choices were pre-approved in `docs/initial-decisions.md` and
`docs/data-access-strategy.md`; this file restates them in the
*decision / rationale / alternatives* shape required by Phase 0 and resolves the
small set of open questions surfaced by `spec.md`.

Each entry is referenced by ID (`R-NN`) from `plan.md` and from `tasks.md` later.

---

## R-01 — Backend language and version

**Decision**: Go 1.26.

**Rationale**: The challenge requires the latest stable Go (`docs/initial-decisions.md` §0).
Go 1.26 ships native structured logging (`log/slog`), refined `ServeMux` patterns,
generics maturity, and improved `errors.Join` — all of which we use directly.

**Alternatives considered**:
- **Go 1.22 / 1.23 LTS-style pinning**: rejected — the challenge explicitly asks
  for "latest stable", and lock-step alignment to 1.26 lets us use `log/slog` in
  the stdlib with no third-party dependency.
- **Rust / Node**: not considered; both spec and constitution lock the stack to Go.

---

## R-02 — HTTP router

**Decision**: `github.com/go-chi/chi/v5`.

**Rationale**: Handlers stay as `http.HandlerFunc`, so they remain testable with
`httptest.NewRecorder` and are not coupled to a framework context. Chi's
middleware uses the stdlib `http.Handler` chain, so request-ID, recovery, real-IP,
and custom middleware (Idempotency-Key extractor, structured logging) compose
without adapters. Routing is not the bottleneck — the row lock is.

**Alternatives considered**:
- **Gin**: faster benchmarks but couples handlers to `gin.Context`, hurting
  Onion-layer testability and complicating the architecture rubric.
- **Stdlib `net/http` only (Go 1.22+ `ServeMux`)**: viable, but Chi already
  bundles the middleware we would otherwise write by hand.

---

## R-03 — Database driver and pool

**Decision**: `github.com/jackc/pgx/v5` + `pgxpool.Pool`.

**Rationale**: pgx exposes native PostgreSQL types (UUID, JSONB, timestamptz)
without driver-level conversion, and surfaces `pgx.Tx` with explicit
`BeginTx(ctx, pgx.TxOptions{...})` semantics that we depend on to scope
`SELECT ... FOR UPDATE` to the correct transaction. `pgxpool` is the canonical
connection pool for pgx and exposes the metrics we will sample in `/readyz`.

**Alternatives considered**:
- **`database/sql` + `lib/pq` or `pgx` stdlib adapter**: slower, no native JSONB,
  forces `Rows.Scan` ceremony around `interface{}` conversions.
- **An ORM (GORM, Ent)** and **`sqlc`**: prohibited by Constitution IV — the
  reviewer must see every lock acquisition without indirection.

---

## R-04 — Migrations tool

**Decision**: `github.com/pressly/goose/v3` with raw SQL files in `db/migrations/`.

**Rationale**: Goose ships a dual API — a CLI for local dev and an embeddable Go
package. The embedded path lets `cmd/api/main.go` apply migrations at startup
and lets integration tests apply them inside the `testcontainers-go` Postgres
container without shelling out to a binary. SQL files match the "no ORM"
constraint and make the schema reviewable line-by-line.

**Alternatives considered**:
- **`golang-migrate/migrate`**: also supports embedding but pulls a heavier
  driver tree; goose is leaner for our use.
- **Hand-rolled `IF NOT EXISTS` migrations**: gives no rollback path and no
  ordering guarantees.

---

## R-05 — Concurrency strategy

**Decision**: PostgreSQL row-level pessimistic locking
(`SELECT ... FROM items WHERE id = $1 FOR UPDATE`) inside a `pgx.Tx`, combined
with a database-level `CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)`
constraint. Transaction isolation: `READ COMMITTED` (the default;
`FOR UPDATE` already gives the row-level serialization we need; we do not need
the stronger `SERIALIZABLE` mode and its retry overhead).

**Rationale**: Pessimistic locking is the right primitive for flash-sale
contention — optimistic locking with `version` columns produces retry storms
exactly when contention is highest. The `CHECK` constraint is an independent
safety net: a logic bug in the application cannot cause over-selling because
PostgreSQL rejects the `UPDATE` outright. Constitution II makes both layers
mandatory.

**Alternatives considered**:
- **Optimistic locking with a `version` column**: rejected, retry storms under
  contention.
- **Redis-based distributed lock (`SETNX` / Redlock)**: rejected, adds infra and
  a second source of truth; PostgreSQL row lock is sufficient at this scale.
- **Application-level `sync.Mutex` keyed by item ID**: rejected, does not survive
  multiple backend processes and offers no DB-level safety net.

---

## R-06 — TTL expiration model

**Decision**: Two layers:
1. **Lazy expiration on every inventory read.** Inventory read queries
   (`GET /items` and the reservations-sidebar refresh) compute effective
   `reserved_stock` by joining with reservations under
   `WHERE status = 'active' AND expires_at > NOW()`, so a reservation that
   has passed its deadline is treated as already gone *before* the next
   tick runs. The write path (Reserve, Release) continues to read the
   persisted `items.reserved_stock` under `FOR UPDATE`; the 5 s tick
   converges the persisted value within FR-012's window. See
   `data-model.md` §3.4 for the asymmetry rationale.
2. **Server tick every 5 seconds.** A single in-process goroutine wakes every
   5 s, runs `usecases.ReclaimExpired`, transitions matching rows to `expired`,
   returns their held stock to the item via `LockForUpdate` + `UpdateReservedStock`,
   and emits `inventory.updated` + `reservation.expired` WebSocket events.

The tick interval is configurable via `EXPIRATION_TICK_INTERVAL` (default `5s`).

**Rationale**: Lazy filtering eliminates the "ghost stock" window between ticks
and means read endpoints are correct even if the tick goroutine is briefly
delayed. The tick is what actually unfreezes the stock for *write* paths and
emits the real-time events the dashboard depends on. The two together meet
FR-012 (reclaim within 5 s of the 60 s deadline) and SC-005.

**Alternatives considered**:
- **A separate worker process or cron**: introduces a second deployable, a
  cross-process timing contract, and a failure mode (cron not running) that is
  silent. Rejected.
- **PostgreSQL `LISTEN/NOTIFY` driven by a trigger on `expires_at`**: clever but
  adds a trigger we'd then have to test under load; not necessary at this scale.

---

## R-07 — Idempotency

**Decision**: Dedicated `idempotency_keys` table with columns
`(key TEXT PRIMARY KEY, request_hash TEXT NOT NULL, response_body JSONB NOT NULL,
reservation_id UUID REFERENCES reservations(id), created_at TIMESTAMPTZ NOT NULL DEFAULT NOW())`.
The `request_hash` is a SHA-256 of the canonical JSON payload (keys sorted
lexicographically, no insignificant whitespace).

`POST /reservations` flow inside the UoW transaction:

1. `IdempotencyRepo.Find(tx, key)`
   - **found AND `request_hash` matches**: return the stored `response_body`
     with the original status code (`201` or `4xx`).
   - **found AND `request_hash` differs**: return `409` with error code
     `idempotency_conflict`.
   - **not found**: proceed.
2. `ItemRepo.LockForUpdate(tx, itemID)`.
3. `domain.Item.Reserve(qty)` (invariant check).
4. Persist updated item and new reservation.
5. `IdempotencyRepo.Store(tx, key, hash, response, reservation.ID)`.

Because Steps 1 and 5 are in the same transaction as the row lock, a concurrent
duplicate request blocks on `FOR UPDATE` (or on a unique-key conflict at insert)
and gets the stored response on its next pass.

`DELETE /reservations/:id` is idempotent by state: the use case reads the
reservation status and short-circuits if already `released` or `expired`.

**Idempotency-Key validation**:
- **Required** on `POST /reservations`; missing → `400 missing_idempotency_key`.
- **Format**: ASCII printable, length 1..255 (a UUID-v4 string is the
  recommended client-side format but not required). Out-of-range → `400 invalid_idempotency_key`.

**Rationale**: A dedicated table is straightforward, observable, and works with
plain SQL — no surprises. Hashing the canonical JSON of the body protects against
the divergent-payload edge case (spec.md Edge Case 3) without parsing prose.

**Alternatives considered**:
- **Hash-only (no stored response)**: would re-execute on retry and require the
  endpoint to be naturally idempotent; impossible here because reservations
  carry generated UUIDs and timestamps.
- **TTL / cleanup on the table**: out of scope for this challenge; rows can
  accumulate. A future task can add a partial cleanup job; we will not block
  on it.

---

## R-08 — Required tests under `go test -race -count=10`

**Decision**: Four integration tests are mandatory (Constitution II):

1. **`TestReserve_LastUnit_Concurrent`** — 50+ goroutines race for the single
   remaining unit. Exactly one reservation persists; 49+ return
   `insufficient_stock`; `items.reserved_stock` never exceeds `total_stock`.
2. **`TestReserve_TenSlots_HundredRequests`** — 100 concurrent reserve calls
   against an item with `available = 10`. Exactly 10 succeed; 90 fail with
   `insufficient_stock`; the DB-side `CHECK` constraint is never violated.
3. **`TestReserve_SameIdempotencyKey_Parallel`** — Two goroutines submit
   `POST /reservations` simultaneously with the same `Idempotency-Key` and the
   same payload. Both responses contain the same reservation UUID; the item's
   stock is decremented exactly once.
4. **`TestRelease_TwiceIdempotent`** — `DELETE /reservations/:id` invoked twice
   (sequential and parallel variants). The item's `reserved_stock` decreases
   exactly once across all calls.

Each test runs in its own ephemeral `testcontainers-go` Postgres instance, with
the full `db/migrations/` applied via the goose Go API at suite setup. State is
reset with `TRUNCATE ... RESTART IDENTITY CASCADE` between cases.

`go test ./... -race -count=10` must be green; the `-count=10` flag exercises
the same scheduler interleavings multiple times to surface intermittent races.

**Rationale**: Real PostgreSQL is the only way to validate row-level locking
behavior. Mocked transactions would silently pass while production fails. The
`-race` flag catches goroutine races in the hub and the ticker; `-count=10`
catches non-deterministic failures.

**Alternatives considered**:
- **`sqlmock` / `pgxmock`**: rejected for these tests for the reason above.
  They remain available (but unused) for narrow handler-level tests that do
  not exercise the lock.
- **Single shared Postgres for the whole suite**: faster start-up but introduces
  cross-test bleed; rejected in favor of per-suite containers.

---

## R-09 — `reservation_code` (FR-020) implementation

**Decision**: Add a `reservation_code BIGINT GENERATED ALWAYS AS IDENTITY`
column to `reservations` (PostgreSQL 10+ syntax), unique and monotonic. The
column ships in migration `0002_reservation_code.up.sql`. The UUID `id` remains
the primary key and the implicit bearer credential for `DELETE`; the
`reservation_code` is *display only*, surfaced in API responses as the integer
and rendered by the UI as `#RES-<code>`.

Rendering rule for the UI: zero-padded to 3 digits when `code <= 999` to match
the visual reference (`#RES-001`, `#RES-024`), otherwise rendered as-is.

**Rationale**: `GENERATED ALWAYS AS IDENTITY` is the modern PostgreSQL way to
get a monotonic integer; it cannot be overridden by INSERTs without
`OVERRIDING SYSTEM VALUE`, which we never do. The 3-digit padding is purely
cosmetic and lives in the frontend formatter.

**Alternatives considered**:
- **`BIGSERIAL`**: also works but `IDENTITY` is the preferred modern form and
  better at preventing accidental sequence ownership transfer.
- **Hash-based short codes (Hashids etc.)**: rejected — the visual reference
  shows a clearly sequential code; obfuscating it adds work without value.
- **A separate counter table updated in the same transaction**: rejected as
  contention; the IDENTITY sequence is lock-free under concurrent inserts.

---

## R-10 — Logging library (deferred from `spec.md` FR-021)

**Decision**: `log/slog` (Go stdlib).

**Rationale**: `log/slog` provides structured key/value attributes with
ISO-8601 timestamps via `slog.NewJSONHandler(os.Stdout, ...)`, no third-party
dependency, and a clean child-logger story (`logger.With("request_id", ...)`)
that fits cleanly into Chi middleware. FR-021 requires structured logs across
handlers, use cases, and the unit of work; we will pass a `*slog.Logger` down
through application services via constructor injection (no globals).

Log envelope (locked here, referenced by tasks):

```json
{
  "ts": "2026-05-28T10:15:32.123Z",
  "level": "INFO",
  "msg": "reservation.created",
  "request_id": "9c4e...",
  "idempotency_key": "...",
  "item_id": "...",
  "reservation_id": "...",
  "quantity": 3,
  "duration_ms": 14
}
```

Concurrency-critical sections (`lock.acquired`, `idempotency.hit`,
`stock.updated`) emit dedicated event names so they can be grepped during the
challenge demo.

**Alternatives considered**:
- **`zerolog` / `zap`**: faster, but add a dependency for a benefit we don't
  need at this scale and reduce reviewer familiarity.
- **`logrus`**: maintenance mode; not chosen for new code.

---

## R-11 — Health endpoints (FR-022)

**Decision**:
- `GET /healthz`: returns `200 OK` with body `{"status":"ok"}` unconditionally
  as long as the HTTP server is accepting connections. No dependency checks.
- `GET /readyz`: opens a connection from the pool and runs `SELECT 1` with a
  500 ms context timeout. `200 OK` on success; `503 Service Unavailable` with a
  short error body on failure. Does NOT touch the WebSocket hub.

Neither endpoint logs at INFO level on success (to avoid noise from probe
loops); both log at WARN/ERROR on failure.

**Rationale**: Standard Kubernetes-style liveness / readiness separation. The
500 ms ceiling on `SELECT 1` prevents `/readyz` from hanging during DB stalls.
Constitution requires logging across handlers but probe noise would drown the
interesting events; demoting probe success to TRACE / DEBUG / silence is the
common production pattern.

**Alternatives considered**:
- **A single `/health` that includes the DB check**: muddles liveness with
  readiness — the orchestrator can't tell whether to restart vs. wait.
- **Adding WebSocket-hub health to `/readyz`**: the hub is in-process; if it's
  broken the binary is broken and liveness should already fail.

---

## R-12 — WebSocket event envelope and reconnect strategy

**Decision**:

Server → client message envelope (all three event types share one envelope):

```json
{
  "type": "inventory.updated" | "reservation.expired" | "reservation.released",
  "ts": "2026-05-28T10:15:32.123Z",
  "data": { /* type-specific payload */ }
}
```

Payloads:

- `inventory.updated.data`: full `Item` DTO (id, name, total_stock,
  reserved_stock, available_stock, out_of_stock) — broadcast on every successful
  reserve, release, or expiration. Sending the full item state rather than a
  delta avoids cumulative-state drift on the client.
- `reservation.expired.data`: `{ "reservation_id": "...", "item_id": "..." }`.
- `reservation.released.data`: `{ "reservation_id": "...", "item_id": "..." }`.

Client → server messages: **none in this challenge**. The client is a passive
subscriber; reserve and release flow through REST. The WebSocket exists only
for fanout.

**Reconnect strategy (client-side)**:
1. Exponential backoff with jitter: 500 ms, 1 s, 2 s, 5 s, capped at 10 s.
2. On every successful reconnect, the client unconditionally calls
   `GET /items` and re-hydrates the inventory; it also re-reads its
   `localStorage` list of created reservation IDs and (for each) calls
   `GET /reservations/:id` (or, equivalently, derives status from the
   reservation row exposed inside the relevant item) to reconcile its sidebar.
3. The full re-sync MUST complete within 1 second of reconnect (SC-007).

**Rationale**: Sending the full `Item` DTO is simple, idempotent, and tolerant
of dropped events. The reconnect re-sync covers the WebSocket-reconnect edge
case (spec.md Edge Case 10).

**Alternatives considered**:
- **Server-sent deltas only (e.g., "+1 reserved")**: cumulative-drift bugs if
  any event is missed; we'd need sequence numbers and acks. Out of scope.
- **Sequence numbers + replay queue on the server**: same — would buy us
  millisecond-tighter sync at the cost of significant complexity.
- **`socket.io` or SSE instead of raw WebSocket**: `gorilla/websocket` is locked
  by `docs/initial-decisions.md`; raw WS is sufficient.

---

## R-13 — Frontend state management

**Decision**: React 18 with built-in primitives only: `useState`, `useReducer`,
`useContext`, plus a tiny `InventoryStore` module that owns the WebSocket
connection and exposes a `useInventory()` hook. No Redux, no Zustand, no
TanStack Query.

**Rationale**: The state surface is small: a list of items, a list of "my"
reservation IDs (`localStorage`-persisted), and a connection-status flag. A
hook backed by `useSyncExternalStore` over a single WebSocket-driven event
emitter is enough; bringing in a state library would be over-engineering for
the challenge scope.

**Alternatives considered**:
- **Redux Toolkit**: standard but overkill for this surface area.
- **TanStack Query**: excellent for REST polling, but the realtime path is the
  WebSocket here; mixing the two adds noise.

---

## R-14 — Frontend countdown clock drift handling

**Decision**: Each `ReservationRow` derives the visible countdown from the
server-provided `expires_at` minus the client's `Date.now()`. When the displayed
counter reaches `00:00`, the row enters an `expiring` visual state but the
client does NOT remove the row locally; removal happens only when the server
emits `reservation.expired` (or when the user clicks Release and the
`DELETE` succeeds). This guarantees that "client clock drifted ahead" never
fabricates a release.

**Rationale**: Constitution requires release to be safe at any moment and
stock to be authoritative on the server. Letting the server own the row-removal
decision sidesteps the entire class of client-clock-drift bugs (spec.md User
Story 2 mentions explicitly).

**Alternatives considered**:
- **Optimistically removing the row at `00:00`**: cosmetic improvement but
  creates discrepancies if the server's reclaim tick lags by a few hundred ms.
  Rejected.

---

## R-15 — Seed data

**Decision**: Six items shipped as a SQL `INSERT ... ON CONFLICT DO NOTHING`
inside migration `0001_init.up.sql`, matching the visual reference and the
spec's Assumptions list. Names, total stock, and initial reserved values:

| Name             | total_stock | initial reserved_stock |
|------------------|-------------|------------------------|
| Vintage Camera   | 12          | 0                      |
| Mechanical Watch | 8           | 0                      |
| Acoustic Guitar  | 5           | 0                      |
| Smart Flask      | 25          | 0                      |
| Running Shoes    | 0           | 0                      |
| Gaming Mouse     | 30          | 0                      |

Running Shoes is seeded at zero so the dashboard shows the "Out of Stock"
state from the first load (visual reference parity).

Item UUIDs are deterministic constants in the migration (UUID v4 generated once
and committed) so tests and the frontend can reference them by literal where
useful, and so re-running migrations against a fresh DB always yields the same
IDs.

**Rationale**: Deterministic seed makes the demo reproducible and the
integration tests independent of timestamp-based ordering.

**Alternatives considered**:
- **Random UUIDs at migration time**: would force fixtures to read IDs back
  before every test.
- **Seeding via a separate Go fixture**: works, but a SQL seed inside the
  migration matches the "single source of truth in `db/migrations/`" rule.

---

## Summary

All `NEEDS CLARIFICATION` items from `plan.md` Technical Context are resolved:

| Open question                                | Resolved in |
|----------------------------------------------|-------------|
| Logger library (FR-021)                      | R-10        |
| `reservation_code` generation (FR-020)       | R-09        |
| Idempotency-Key validation rules             | R-07        |
| Health/readiness check semantics (FR-022)    | R-11        |
| WebSocket envelope + reconnect (SC-007)      | R-12        |
| Frontend state library choice                | R-13        |
| Required concurrency test list               | R-08        |
| Seed data content                            | R-15        |

The plan is unblocked for Phase 1 design.
