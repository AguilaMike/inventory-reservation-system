-- 0002_reservation_code.sql — display short code for FR-020.
--
-- Single-file goose convention (directives inline). See
-- spec-kit-notes.md "Refinements / Pivots" 2026-05-30 for the
-- discovery and the sister fix commits.
--
-- Adds a BIGINT column to reservations using PostgreSQL's modern
-- GENERATED ALWAYS AS IDENTITY syntax (research.md R-09). The UUID
-- id column remains the primary key and the implicit bearer
-- credential (FR-019); reservation_code is display-only — rendered
-- by the UI as #RES-<code> (e.g., #RES-001).
--
-- GENERATED ALWAYS (vs BY DEFAULT or BIGSERIAL) is intentional: any
-- INSERT that tries to supply an explicit reservation_code is
-- rejected by PostgreSQL, preventing accidental sequence ownership
-- transfer and making the column tamper-resistant at the database
-- boundary.
--
-- Kept as a separate migration (not folded into 0001_init.sql) on
-- purpose: the column was introduced during /speckit.clarify after
-- 0001 was already designed in docs/data-access-strategy.md. The
-- SDD audit trail demands we preserve that history rather than
-- edit upstream files in place (pivot recorded in
-- spec-kit-notes.md 2026-05-28).

-- +goose Up
ALTER TABLE reservations
  ADD COLUMN reservation_code BIGINT GENERATED ALWAYS AS IDENTITY UNIQUE;

-- +goose Down
ALTER TABLE reservations
  DROP COLUMN IF EXISTS reservation_code;
