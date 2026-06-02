# Data Model: Reservation System

**Phase**: 1 (Design & Contracts) — output of `/speckit.plan`.

This document is the canonical data-model contract for the feature. It defines
the domain entities (the inner layer of the Onion architecture), the use-case
ports, the database schema, the lifecycle rules, and the cross-reference between
spec edge cases and the layer that enforces them.

Everything below is intended to be read in this order: entities → invariants →
transactions → ports → schema → cross-reference. Code-side artifacts must
respect this order: `domain/` defines invariants before `application/usecases/`
orchestrates them, before `infrastructure/postgres/` persists them.

---

## 1. Entities

### 1.1 Item

A stockable product with an immutable name and total stock count. Available
stock is derived; the entity does not store it.

| Field            | Type                | Required | Notes |
|------------------|---------------------|----------|-------|
| `id`             | UUID v4             | yes      | Primary key. Seeded at migration time; never mutated. |
| `name`           | string (1..200)     | yes      | Display name. |
| `total_stock`    | int >= 0            | yes      | Set at seed time; immutable in this feature. |
| `reserved_stock` | int >= 0            | yes      | Mutated only by `Reserve` and `Release` use cases. |
| `created_at`     | timestamptz         | yes      | DB default `NOW()`. |
| `updated_at`     | timestamptz         | yes      | Set on every `UpdateReservedStock`. |

**Derived**:
- `available_stock = total_stock - reserved_stock`. Never persisted.
- `out_of_stock = (available_stock == 0)`. Never persisted.

**Invariants** (enforced both in `domain.Item` and by DB `CHECK`):
- `total_stock >= 0`
- `0 <= reserved_stock <= total_stock`

**Operations on `domain.Item`** (pure, no I/O):
- `Reserve(qty int) error` — adds `qty` to `reserved_stock`; returns
  `ErrInsufficientStock` if `qty > available_stock`; returns
  `ErrInvalidQuantity` if `qty <= 0`.
- `Release(qty int) error` — subtracts `qty` from `reserved_stock`; returns
  `ErrInvariantViolation` if `qty > reserved_stock` (this would mean the
  caller passed a reservation whose quantity exceeds the recorded reserved
  stock — a bug, not a user error).

### 1.2 Reservation

A held quantity of an item for a fixed 60-second window.

| Field               | Type                                   | Required | Notes |
|---------------------|----------------------------------------|----------|-------|
| `id`                | UUID v4 (cryptographically random)     | yes      | Primary key AND implicit bearer credential (FR-019). |
| `reservation_code`  | bigint (generated identity, monotonic) | yes      | Display only; rendered as `#RES-NNN` (FR-020). |
| `item_id`           | UUID                                   | yes      | FK → `items.id`. |
| `quantity`          | int > 0                                | yes      | Immutable once set. |
| `status`            | enum { `active`, `released`, `expired` } | yes    | See lifecycle below. |
| `expires_at`        | timestamptz                            | yes      | `created_at + 60 s`. |
| `created_at`        | timestamptz                            | yes      | DB default `NOW()`. |
| `released_at`       | timestamptz (nullable)                 | when status=released | Stamped by `Release` use case. |

**Lifecycle** (strict state machine — any other transition is a bug):

```text
  ┌─────────┐  manual DELETE      ┌──────────┐
  │ active  │ ──────────────────► │ released │
  │         │  ticker / lazy read │          │
  │         │ ──────────────────► │ expired  │
  └─────────┘                     └──────────┘
       ▲
       │  POST /reservations (success)
       │
   (initial)
```

- `active → released` (FR-009): manual `DELETE` on a reservation whose
  current status is `active`.
- `active → expired` (FR-011, FR-012): the server tick (every 5 s) or a lazy
  read after `expires_at`.
- No other transitions exist. `released → released` and `expired → expired`
  are no-ops by short-circuit in the use case (FR-010, Edge Cases 6 & 7).

### 1.3 IdempotencyRecord

Captures the side-effect outcome of a `POST /reservations` request so retries
return the same answer without re-decrementing stock.

| Field            | Type                          | Required | Notes |
|------------------|-------------------------------|----------|-------|
| `key`            | string (1..255)               | yes      | Primary key. Verbatim `Idempotency-Key` header value. |
| `request_hash`   | string (hex SHA-256, 64 chars)| yes      | SHA-256 of canonical-JSON payload (keys sorted, no insignificant whitespace). |
| `response_body`  | JSONB                         | yes      | Captured response body (success OR client-error). Replayed on hit. |
| `response_status`| int                           | yes      | HTTP status of the original response (e.g., `201`, `409`). Replayed on hit. |
| `reservation_id` | UUID (nullable)               | when applicable | FK → `reservations.id` when the original request produced a reservation. |
| `created_at`     | timestamptz                   | yes      | DB default `NOW()`. |

**Operations** (pure):
- `Matches(otherHash string) bool` — `true` when `request_hash == otherHash`.

---

## 2. Domain Errors

A small, named set lives in `internal/domain/errors.go` so handlers can map
them deterministically to HTTP responses and the OpenAPI error codes:

| Sentinel error              | Cause                                                       | OpenAPI error code         | HTTP status |
|-----------------------------|-------------------------------------------------------------|----------------------------|-------------|
| `ErrItemNotFound`           | `Item` lookup by id returned no row.                        | `item_not_found`           | 404         |
| `ErrReservationNotFound`    | `Reservation` lookup by id returned no row.                 | `reservation_not_found`    | 404         |
| `ErrInvalidQuantity`        | `quantity <= 0`, missing, or non-integer.                   | `invalid_quantity`         | 400         |
| `ErrInvalidPayload`         | Request body is not valid JSON or required fields missing.  | `invalid_payload`          | 400         |
| `ErrInsufficientStock`      | `qty > available_stock` at the moment of the lock.          | `insufficient_stock`       | 409         |
| `ErrIdempotencyConflict`    | Same key, different `request_hash`.                         | `idempotency_conflict`     | 409         |
| `ErrMissingIdempotencyKey`  | `Idempotency-Key` header absent or empty.                   | `missing_idempotency_key`  | 400         |
| `ErrInvalidIdempotencyKey`  | Key fails format/length validation.                         | `invalid_idempotency_key`  | 400         |
| `ErrInvariantViolation`     | A domain invariant was violated (e.g., release qty too big).| `internal_error`           | 500         |

The mapping table lives in one place (`interfaces/http/errors.go`); handlers
never duplicate it.

---

## 3. Critical Transactions

These flows are the heart of the system. Each is a single `pgx.Tx` opened by
the `UnitOfWork` adapter; no use case opens a transaction directly.

### 3.1 Reserve (`POST /reservations`)

```text
UnitOfWork.Do(ctx, func(tx Tx) error {
  hash := CanonicalSHA256(request.Body)
  record, err := IdempotencyRepo.Find(tx, request.Header["Idempotency-Key"])
  switch {
    case err == ErrNotFound:
      // proceed
    case record.request_hash == hash:
      // Replay: short-circuit with stored response/status. No stock movement.
      return ReplayResponse{status: record.response_status, body: record.response_body}
    default:
      return ErrIdempotencyConflict
  }

  item, err := ItemRepo.LockForUpdate(tx, request.ItemID)  // SELECT ... FOR UPDATE
  if err == ErrItemNotFound { return ErrItemNotFound }

  if err := item.Reserve(request.Quantity); err != nil {
    return err  // ErrInsufficientStock | ErrInvalidQuantity
  }

  reservation := domain.NewReservation(item.ID, request.Quantity, clock.Now())
  if err := ReservationRepo.Insert(tx, reservation); err != nil { return err }
  if err := ItemRepo.UpdateReservedStock(tx, item.ID, item.ReservedStock); err != nil { return err }

  response := DTO.NewReservationResponse(reservation, item)
  if err := IdempotencyRepo.Store(tx, request.Key, hash, response, 201, reservation.ID); err != nil {
    return err
  }
  return nil
})
// After commit:
Broadcaster.Publish("inventory.updated", item)
```

**Why every line is in the same transaction**: the idempotency check
(`Find` + `Store`), the row lock (`LockForUpdate`), the stock update, and the
reservation insert must commit atomically. If they didn't, a concurrent
duplicate could pass the `Find` check and then race against the `Store`.

**Why the broadcast happens after commit**: emitting an event for state that
might still roll back would let other clients see fictional stock.

### 3.2 Release (`DELETE /reservations/:id`)

```text
UnitOfWork.Do(ctx, func(tx Tx) error {
  reservation, err := ReservationRepo.GetByID(tx, request.ReservationID)
  if err == ErrNotFound { return ErrReservationNotFound }
  if reservation.Status == "released" || reservation.Status == "expired" {
    return NoOp{reservation: reservation}  // success short-circuit
  }

  item, err := ItemRepo.LockForUpdate(tx, reservation.ItemID)
  if err != nil { return err }

  if err := item.Release(reservation.Quantity); err != nil { return err }
  if err := ItemRepo.UpdateReservedStock(tx, item.ID, item.ReservedStock); err != nil { return err }
  if err := ReservationRepo.UpdateStatus(tx, reservation.ID, "released", clock.Now()); err != nil { return err }
  return nil
})
// After commit (only when state actually changed):
Broadcaster.Publish("reservation.released", reservation)
Broadcaster.Publish("inventory.updated", item)
```

**State-machine guarantee**: only one goroutine can flip `active → released`
because the row lock serializes any concurrent `Release` calls against the same
reservation's item. Subsequent calls observe `released`/`expired` and
short-circuit — that's the idempotency guarantee for FR-010.

### 3.3 Reclaim Expired (server tick, every 5 s)

```text
UnitOfWork.Do(ctx, func(tx Tx) error {
  expired := ReservationRepo.ListExpired(tx)  // status='active' AND expires_at <= NOW()
  affectedItems := make(map[ItemID]*domain.Item)
  for _, r := range expired {
    item, err := ItemRepo.LockForUpdate(tx, r.ItemID)
    if err != nil { return err }
    if err := item.Release(r.Quantity); err != nil { return err }
    if err := ItemRepo.UpdateReservedStock(tx, item.ID, item.ReservedStock); err != nil { return err }
    if err := ReservationRepo.UpdateStatus(tx, r.ID, "expired", nil); err != nil { return err }
    affectedItems[item.ID] = item
  }
  return nil
})
// After commit:
for _, item := range affectedItems { Broadcaster.Publish("inventory.updated", item) }
for _, r := range expired         { Broadcaster.Publish("reservation.expired", r) }
```

**Bounded work per tick**: in this challenge the active-reservation set is
small; we do not paginate. A future enhancement would cap the batch and run
multiple transactions per tick.

### 3.4 List Inventory (`GET /items`) — read-only

```text
items := ItemRepo.List(ctx)
// SELECT i.id, i.name, i.total_stock,
//        COALESCE((SELECT SUM(r.quantity)::INT
//                  FROM reservations r
//                  WHERE r.item_id = i.id
//                    AND r.status = 'active'
//                    AND r.expires_at > NOW()), 0) AS reserved_stock,
//        i.created_at, i.updated_at
// FROM items i
// ORDER BY i.name;
```

Read-only queries do not open a transaction. **Lazy expiration is mandatory**
(Constitution Technical Standards "TTL evaluation", `research.md` R-06,
spec.md FR-012): the read computes the effective `reserved_stock` as
`total_stock - SUM(quantity OF active reservations WHERE expires_at > NOW())`
on the fly, bypassing the persisted `items.reserved_stock` column. This is
what guarantees that clients reading the inventory after a 60 s deadline see
the returned stock **before** the 5 s tick runs — i.e., FR-012's
"clients reading the inventory after the deadline see the returned stock
even before the reclaim tick runs" clause.

The write path (Reserve, Release) continues to read the persisted
`items.reserved_stock` under `FOR UPDATE`; the 5 s tick converges the
persisted value into agreement with the effective value within FR-012's
5 s window. A transient gap where the read suggests more available than
the write path can grant is acceptable in the flash-sale model: the write
returns `409 insufficient_stock` with the current available count, and
the client surfaces the "Item Taken" toast (SC-006, Edge Case 1).

---

## 4. Application Ports

Defined in `internal/application/ports/`. Adapters live in
`internal/infrastructure/`. The domain layer never imports ports.

```go
// ports/unit_of_work.go
type Tx interface {
    // Opaque marker; concrete adapters extract pgx.Tx via type assertion.
}

type UnitOfWork interface {
    Do(ctx context.Context, fn func(tx Tx) error) error
}

// ports/repositories.go
type ItemRepository interface {
    List(ctx context.Context) ([]*domain.Item, error)
    LockForUpdate(ctx context.Context, tx Tx, id uuid.UUID) (*domain.Item, error)
    UpdateReservedStock(ctx context.Context, tx Tx, id uuid.UUID, reserved int) error
}

type ReservationRepository interface {
    Insert(ctx context.Context, tx Tx, r *domain.Reservation) error
    GetByID(ctx context.Context, tx Tx, id uuid.UUID) (*domain.Reservation, error)
    UpdateStatus(ctx context.Context, tx Tx, id uuid.UUID, status string, releasedAt *time.Time) error
    ListExpired(ctx context.Context, tx Tx) ([]*domain.Reservation, error)
}

type IdempotencyRepository interface {
    Find(ctx context.Context, tx Tx, key string) (*domain.IdempotencyRecord, error)
    Store(ctx context.Context, tx Tx, record *domain.IdempotencyRecord) error
}

// ports/broadcaster.go
type Broadcaster interface {
    Publish(eventType string, payload any)  // non-blocking; hub buffers
}

// ports/clock.go
type Clock interface {
    Now() time.Time
}
```

The use cases (`ReserveItem`, `ReleaseReservation`, `ReclaimExpired`,
`ListInventory`) accept these ports via constructor injection. Tests inject
fakes / in-memory implementations; `cmd/api/main.go` injects the real ones.

---

## 5. Database Schema

The full DDL ships in `db/migrations/0001_init.sql` and
`db/migrations/0002_reservation_code.sql` (single-file goose convention
with `-- +goose Up` / `-- +goose Down` directives). The shape is locked
here so the migration file and the OpenAPI contract stay in sync.

```sql
-- 0001_init.sql (excerpt of the Up block; full file also has a `-- +goose Down` half)
CREATE TABLE items (
  id              UUID PRIMARY KEY,
  name            TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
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
  key              TEXT PRIMARY KEY,
  request_hash     TEXT NOT NULL CHECK (length(request_hash) = 64),
  response_status  INTEGER NOT NULL CHECK (response_status BETWEEN 100 AND 599),
  response_body    JSONB NOT NULL,
  reservation_id   UUID REFERENCES reservations(id),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- (Seed data lives in db/seed.sql — see note below the code block.)
```

The six-item demo seed (research.md R-15) is **not** part of the
migration. It lives in `db/seed.sql` and is applied separately,
AFTER migrations, by:

- `cmd/api/main.go` (T023) at server startup.
- `backend/internal/testutil/postgres.go` (T022) in `StartPostgres`
  after migrations, and again in `TruncateAll` between subtests.

`ON CONFLICT (id) DO NOTHING` in `db/seed.sql` makes the apply
idempotent — both consumers can re-run it without duplicate-key
errors. Keeping schema and data separate avoids duplicating the
INSERT block in Go test helpers (see spec-kit-notes.md
"Refinements / Pivots" 2026-05-30 for the discovery) and lets the
schema be reviewed as pure DDL.

```sql
-- 0002_reservation_code.sql (Up block; Down drops the column)
ALTER TABLE reservations
  ADD COLUMN reservation_code BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE;
```

**Why the `reservation_code` is in a separate migration**: it's an FR-020
addition that arrived during `/speckit.clarify`. Keeping the original
`0001_init.sql` intact preserves the "spec before plan" audit trail in Git.

---

## 6. Cross-Reference: Spec Edge Cases → Enforcement Layer

This table proves Constitution VI: every edge case the spec enumerates is
mechanized somewhere concrete.

| Spec Edge Case                                          | Enforcement                                                                  |
|---------------------------------------------------------|------------------------------------------------------------------------------|
| (1) Concurrent race for the last unit                   | `ItemRepo.LockForUpdate` + DB `CHECK` constraint (§3.1 + §5).                |
| (2) Release while expiring                              | Row lock on `items` serializes `Release` vs. the ticker (§3.2 vs §3.3).      |
| (3) Same `Idempotency-Key` with divergent payload       | `ErrIdempotencyConflict` → `409 idempotency_conflict` (§2 + §3.1 step 1).    |
| (4) Same `Idempotency-Key` with identical payload       | Replay branch returns stored response/status (§3.1 step 1).                  |
| (5) Network retry of reserve                            | Same as (4) — idempotency replay (§3.1).                                     |
| (6) Release of an already-released reservation          | `NoOp{}` short-circuit when status ∈ {released, expired} (§3.2).             |
| (7) Release after TTL has elapsed                       | Same as (6) — short-circuit on `expired` (§3.2).                             |
| (8) Invalid quantity                                    | `ErrInvalidQuantity` in `domain.Item.Reserve` (§1.1).                        |
| (9) Insufficient stock                                  | `ErrInsufficientStock` in `domain.Item.Reserve` (§1.1).                      |
| (10) WebSocket reconnect with stale client state        | Client `GET /items` on reconnect + envelope is full-state (`research.md` R-12). |

---

## 7. Test Surfaces by Layer

| Layer            | Test type        | Focus                                                                          |
|------------------|------------------|--------------------------------------------------------------------------------|
| `domain/`        | Unit (pure Go)   | `Item.Reserve` / `Item.Release` invariants; `Reservation` lifecycle transitions; canonical-JSON hashing of idempotency payloads. |
| `application/`   | Unit (fakes)     | Use cases with in-memory `Tx` + repository fakes; verifies the *orchestration* (idempotency check before lock before insert). |
| `infrastructure/postgres/` | Integration (testcontainers) | The four mandatory concurrency tests from `research.md` R-08; CHECK-constraint enforcement; lazy expiration in `List`. |
| `interfaces/http/` | Integration (httptest) | Status codes, error envelopes, header validation, OpenAPI conformance. |
| `infrastructure/ws/` | Integration (in-process) | Hub fanout to N clients; reconnect drops the connection cleanly; no goroutine leak (validated under `-race`). |

The domain-level unit tests are the only layer that must reach 100% on
branches; the others are tested *for behavior*, not coverage.
