-- ItemRepository.UpdateReservedStock — persist the new hold (data-model.md §3.1).
--
-- Runs inside the UnitOfWork transaction, after LockForUpdate. The
-- CHECK (reserved_stock BETWEEN 0 AND total_stock) on the column is the
-- database-level oversell safety net: even a buggy caller cannot push
-- reserved_stock past total_stock — the UPDATE fails instead.
UPDATE items
SET reserved_stock = $2,
    updated_at = NOW()
WHERE id = $1;
