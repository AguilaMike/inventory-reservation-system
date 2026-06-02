-- 0001_init.sql — Reservation System initial schema (DDL only).
--
-- File-naming convention: single file per migration with goose Up/Down
-- directives below (this is goose's actual convention; the .up.sql /
-- .down.sql split is from golang-migrate/migrate, not goose). See
-- spec-kit-notes.md "Refinements / Pivots" 2026-05-30 for the discovery.
--
-- Creates the three core tables described in data-model.md section 5
-- with every CHECK constraint Constitution Principle II depends on
-- (the reserved_stock <= total_stock invariant is the database-level
-- safety net that complements the application-level SELECT ... FOR
-- UPDATE pessimistic lock — a logic bug in either layer cannot cause
-- overselling because the other catches it).
--
-- Demo data lives in db/seed.sql and is applied AFTER migrations by
-- cmd/api/main.go (T023) at server startup and by
-- backend/internal/testutil/postgres.go (T022) in StartPostgres /
-- TruncateAll. Keeping schema and data separate avoids duplicating
-- the INSERT block in test helpers and lets the schema be reviewed
-- as pure DDL.

-- +goose Up

-- Items: stockable products, seeded at migration time. Immutable for the
-- scope of this feature (no admin endpoints to create/edit/delete).
CREATE TABLE items (
  id              UUID PRIMARY KEY,
  name            TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
  total_stock     INTEGER NOT NULL CHECK (total_stock >= 0),
  reserved_stock  INTEGER NOT NULL DEFAULT 0,
  created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at      TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  CHECK (reserved_stock >= 0 AND reserved_stock <= total_stock)
);

-- Reservations: held quantity of an item for a 60 s window. The UUID is
-- both the primary key and the implicit bearer credential for DELETE
-- (FR-019). Status transitions are constrained at the column level and
-- enforced at the application layer (see data-model.md §1.2 lifecycle).
CREATE TABLE reservations (
  id            UUID PRIMARY KEY,
  item_id       UUID NOT NULL REFERENCES items(id),
  quantity      INTEGER NOT NULL CHECK (quantity > 0),
  status        TEXT NOT NULL CHECK (status IN ('active','released','expired')),
  expires_at    TIMESTAMPTZ NOT NULL,
  created_at    TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  released_at   TIMESTAMPTZ
);

-- Two partial indexes scoped to active rows only — the hot set that the
-- lazy-filter join (data-model.md §3.4) and the 5 s reclaim tick
-- (§3.3) read. Released/expired rows do not contend for index space.
CREATE INDEX idx_reservations_active_by_item
  ON reservations(item_id) WHERE status = 'active';

CREATE INDEX idx_reservations_expires_at
  ON reservations(expires_at) WHERE status = 'active';

-- Idempotency keys: dedicated table for POST /reservations replay
-- semantics (Constitution Principle III). `request_hash` is the SHA-256
-- of the canonical JSON payload (length 64 hex chars). `response_status`
-- and `response_body` are replayed verbatim on a matching key+hash.
CREATE TABLE idempotency_keys (
  key              TEXT PRIMARY KEY,
  request_hash     TEXT NOT NULL CHECK (length(request_hash) = 64),
  response_status  INTEGER NOT NULL CHECK (response_status BETWEEN 100 AND 599),
  response_body    JSONB NOT NULL,
  reservation_id   UUID REFERENCES reservations(id),
  created_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

-- Seed lives in db/seed.sql (see header comment).

-- +goose Down

-- DROP order is FK-reverse: idempotency_keys -> reservations -> items.
-- Partial indexes drop automatically with their owning table.
DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS reservations;
DROP TABLE IF EXISTS items;
