# Data Access Strategy

This document defines how the backend interacts with PostgreSQL. It is the contract that
`/speckit.plan` will translate into `plan.md` and `tasks.md`.

## 1. Driver and Connection Pool

- **Driver**: `github.com/jackc/pgx/v5` (native PostgreSQL types: UUID, JSONB, timestamptz).
- **Pool**: `pgxpool.Pool` configured at startup from environment variables
  (`DATABASE_URL`, `DB_MAX_CONNS`, `DB_MIN_CONNS`, `DB_MAX_CONN_LIFETIME`).
- **Why pgx and not database/sql**: faster, no driver conversion overhead, exposes
  `pgx.Tx` semantics needed for explicit row-level locking.
- **No ORM**: the challenge forbids ORMs that hide SQL. All queries are plain SQL strings
  with positional parameters (`$1`, `$2`, ...).

## 2. Repository Pattern + Unit of Work

### Ports (defined in `internal/application/ports/`)

```go
type ItemRepository interface {
    LockForUpdate(ctx context.Context, tx Tx, id ItemID) (*domain.Item, error)
    UpdateReservedStock(ctx context.Context, tx Tx, id ItemID, reserved int) error
    List(ctx context.Context) ([]domain.Item, error)
}

type ReservationRepository interface {
    Insert(ctx context.Context, tx Tx, r *domain.Reservation) error
    GetByID(ctx context.Context, tx Tx, id ReservationID) (*domain.Reservation, error)
    UpdateStatus(ctx context.Context, tx Tx, id ReservationID, status string, releasedAt *time.Time) error
    ListActiveByUser(ctx context.Context, userID string) ([]domain.Reservation, error)
    ListExpired(ctx context.Context, tx Tx) ([]domain.Reservation, error)
}

type IdempotencyRepository interface {
    Find(ctx context.Context, tx Tx, key string) (*domain.IdempotencyRecord, error)
    Store(ctx context.Context, tx Tx, record *domain.IdempotencyRecord) error
}

type UnitOfWork interface {
    Do(ctx context.Context, fn func(tx Tx) error) error
}

type Tx interface { /* abstracts pgx.Tx for testability */ }
```

### Adapters (implementations in `internal/infrastructure/postgres/`)

- `postgres.UnitOfWork` wraps `pgxpool.Pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: ReadCommitted})`.
- Repositories accept the `Tx` parameter (NEVER the pool directly) so a single transaction
  spans the entire reserve/release flow.
- All `ItemRepository.LockForUpdate` calls issue `SELECT ... FROM items WHERE id = $1 FOR UPDATE`.

### Why Unit of Work and not "transactional repositories"

The reserve flow requires **one transaction** that spans: idempotency check → row lock →
stock update → reservation insert → idempotency record. If each repository opened its own
transaction we would lose serializability and the `FOR UPDATE` lock would be useless.

## 3. Critical Flow: Reserve

```text
HTTP handler
  ├─ Parse + validate DTO (quantity > 0, valid UUIDs, Idempotency-Key present)
  └─ usecase.ReserveItem.Execute(ctx, cmd)
        └─ UnitOfWork.Do(ctx, func(tx) {
              1. IdempotencyRepo.Find(tx, key)
                   - found + same hash  → return stored response (200 OK)
                   - found + diff hash  → return 409 Conflict
              2. ItemRepo.LockForUpdate(tx, itemID)        -- SELECT ... FOR UPDATE
              3. domain.Item.Reserve(quantity)             -- invariant check
              4. ItemRepo.UpdateReservedStock(tx, item.ID, item.ReservedStock)
              5. ReservationRepo.Insert(tx, reservation)
              6. IdempotencyRepo.Store(tx, key, hash, response)
           })
        └─ Broadcaster.Publish("inventory.updated", item)
        └─ return reservation DTO
```

The PostgreSQL `CHECK (reserved_stock <= total_stock)` constraint is the database-level
safety net: even if the application logic were buggy, the DB would reject the UPDATE.

## 4. Critical Flow: Release (idempotent DELETE)

```text
HTTP handler
  └─ usecase.ReleaseReservation.Execute(ctx, reservationID)
        └─ UnitOfWork.Do(ctx, func(tx) {
              1. ReservationRepo.GetByID(tx, id)
                   - not found  → 404 (we never created it)
                   - released   → return 200 (no-op, already released)
                   - expired    → return 200 (stock already returned by tick)
              2. ItemRepo.LockForUpdate(tx, reservation.ItemID)
              3. domain.Item.Release(reservation.Quantity)
              4. ItemRepo.UpdateReservedStock(tx, ...)
              5. ReservationRepo.UpdateStatus(tx, id, "released", now)
           })
        └─ Broadcaster.Publish("reservation.released", reservation)
```

The `status` column transitioning from `active → released` exactly once is the idempotency
guarantee for release: subsequent calls find `released` and short-circuit before touching stock.

## 5. TTL Expiration (server tick)

A goroutine in `cmd/api/main.go` runs every 5 seconds:

```text
UnitOfWork.Do(ctx, func(tx) {
    expired := ReservationRepo.ListExpired(tx)  -- WHERE status='active' AND expires_at <= NOW()
    for r in expired:
        ItemRepo.LockForUpdate(tx, r.ItemID)
        item.Release(r.Quantity)
        ItemRepo.UpdateReservedStock(tx, item.ID, item.ReservedStock)
        ReservationRepo.UpdateStatus(tx, r.ID, "expired", null)
    for each affected item: Broadcaster.Publish("inventory.updated", item)
    for each expired reservation: Broadcaster.Publish("reservation.expired", r)
})
```

Read queries (e.g. `ListItems` for the dashboard) additionally filter
`WHERE status='active' AND expires_at > NOW()` so lazy expiration also works between ticks.

## 6. Migrations

- **Tool**: `github.com/pressly/goose/v3`.
- **Why goose**: dual API (CLI + embeddable in Go) lets us run migrations from `main.go`
  at startup and from integration tests via testcontainers without shelling out.
- **Location**: `db/migrations/` at repo root (not under `backend/` so tests and CI can find them).
- **Naming**: one SQL file per migration (e.g. `0001_init.sql`) carrying
  goose's `-- +goose Up` and `-- +goose Down` directives inline. The
  `XXX.up.sql` / `XXX.down.sql` split-file convention belongs to
  `golang-migrate/migrate` and is **not** supported by goose — feeding
  goose split files makes it panic with `duplicate version detected`.
  See `spec-kit-notes.md` "Refinements / Pivots" 2026-05-30.

## 7. Schema (initial migration)

```sql
CREATE TABLE items (
  id              UUID PRIMARY KEY,
  name            TEXT NOT NULL,
  total_stock     INTEGER NOT NULL CHECK (total_stock >= 0),
  reserved_stock  INTEGER NOT NULL DEFAULT 0,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)
);

CREATE TABLE reservations (
  id            UUID PRIMARY KEY,
  item_id       UUID NOT NULL REFERENCES items(id),
  quantity      INTEGER NOT NULL CHECK (quantity > 0),
  status        TEXT NOT NULL CHECK (status IN ('active','released','expired')),
  expires_at    TIMESTAMPTZ NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  released_at   TIMESTAMPTZ
);

CREATE INDEX idx_reservations_active_by_item
  ON reservations(item_id) WHERE status = 'active';

CREATE INDEX idx_reservations_expires_at
  ON reservations(expires_at) WHERE status = 'active';

CREATE TABLE idempotency_keys (
  key             TEXT PRIMARY KEY,
  request_hash    TEXT NOT NULL,
  response_body   JSONB NOT NULL,
  reservation_id  UUID REFERENCES reservations(id),
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
```

`request_hash` is a SHA-256 of the canonical JSON payload (sorted keys) so equivalent
payloads with different whitespace match.

## 8. Testing Strategy for the Data Layer

- **Integration tests**: `testcontainers-go` spins up a real PostgreSQL container per
  test suite. Goose migrations run against it. Tests reset state via `TRUNCATE` between
  cases or use distinct items per test.
- **Why not mocks**: the four required concurrency tests validate row-level locking
  behavior that only exists in real PostgreSQL. Mocking would produce false positives.
- **Unit tests for the domain**: pure Go, no DB. They cover `Item.Reserve`, `Item.Release`,
  and reservation state transitions.

## 9. Configuration

All DB config via environment variables (12-factor):

| Variable | Default | Purpose |
| --- | --- | --- |
| `DATABASE_URL` | (required) | Full `postgres://...` URL |
| `DB_MAX_CONNS` | 25 | Pool upper bound |
| `DB_MIN_CONNS` | 2 | Warm connections |
| `DB_MAX_CONN_LIFETIME` | 30m | Recycle to avoid stale connections |
| `EXPIRATION_TICK_INTERVAL` | 5s | Server tick cadence |

## 10. Trade-offs Considered and Rejected

| Option | Rejected because |
| --- | --- |
| Optimistic locking with `version` column | Retry storms under flash-sale contention |
| Redis-based distributed lock | Adds infra; PostgreSQL row lock is enough at this scale |
| `sqlc` code generation | Adds tooling; manual `pgx` calls keep concurrency code explicit |
| Background worker for expiration | A dead goroutine would silently break TTL; lazy + tick is more robust |
| `database/sql` instead of pgx | Slower, no native JSONB/UUID handling, no `pgx.Batch` |
