-- 0001_init.sql — Reservation System initial schema.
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

-- Seed: six deterministic items matching the visual reference and
-- research.md R-15. UUIDs are fixed literals so demo recipes, tests,
-- and fixtures can reference them by value without a read-back step.
-- Running Shoes is seeded at zero so the dashboard shows the
-- "Out of Stock" state from first load. ON CONFLICT keeps the
-- migration idempotent on accidental re-apply (a defense-in-depth
-- belt-and-suspenders alongside goose's own version tracking).
INSERT INTO items (id, name, total_stock) VALUES
  ('11111111-1111-4111-8111-111111111111', 'Vintage Camera',   12),
  ('22222222-2222-4222-8222-222222222222', 'Mechanical Watch',  8),
  ('33333333-3333-4333-8333-333333333333', 'Acoustic Guitar',   5),
  ('44444444-4444-4444-8444-444444444444', 'Smart Flask',      25),
  ('55555555-5555-4555-8555-555555555555', 'Running Shoes',     0),
  ('66666666-6666-4666-8666-666666666666', 'Gaming Mouse',     30)
ON CONFLICT (id) DO NOTHING;

-- +goose Down

-- DROP order is FK-reverse: idempotency_keys -> reservations -> items.
-- Partial indexes drop automatically with their owning table.
DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS reservations;
DROP TABLE IF EXISTS items;
