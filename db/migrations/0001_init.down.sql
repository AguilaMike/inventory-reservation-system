-- 0001_init.down.sql — Rollback for the initial schema.
--
-- DROP order is FK-reverse: idempotency_keys -> reservations -> items.
-- Partial indexes drop automatically with their owning table.

DROP TABLE IF EXISTS idempotency_keys;
DROP TABLE IF EXISTS reservations;
DROP TABLE IF EXISTS items;
