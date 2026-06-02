-- db/seed.sql — Reservation System demo data.
--
-- Single source of truth for the six demo items the spec describes
-- (research.md R-15 + the visual reference). Applied AFTER migrations
-- by:
--   - cmd/api/main.go (T023) at server startup.
--   - backend/internal/testutil/postgres.go (T022) in StartPostgres
--     after migrations, and again in TruncateAll between subtests.
--
-- UUIDs are fixed literals so demo recipes, tests, and fixtures can
-- reference them by value without a read-back step. Running Shoes is
-- seeded at zero so the dashboard shows the "Out of Stock" state
-- from first load.
--
-- ON CONFLICT (id) DO NOTHING makes the seed idempotent — re-applying
-- on an already-populated database is a no-op, which is what the
-- T023 startup path and TruncateAll both rely on.

INSERT INTO items (id, name, total_stock) VALUES
  ('11111111-1111-4111-8111-111111111111', 'Vintage Camera',   12),
  ('22222222-2222-4222-8222-222222222222', 'Mechanical Watch',  8),
  ('33333333-3333-4333-8333-333333333333', 'Acoustic Guitar',   5),
  ('44444444-4444-4444-8444-444444444444', 'Smart Flask',      25),
  ('55555555-5555-4555-8555-555555555555', 'Running Shoes',     0),
  ('66666666-6666-4666-8666-666666666666', 'Gaming Mouse',     30)
ON CONFLICT (id) DO NOTHING;
