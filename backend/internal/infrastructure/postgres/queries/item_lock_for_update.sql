-- ItemRepository.LockForUpdate — write-path row lock (data-model.md §3.1, §3.4).
--
-- Runs inside the UnitOfWork transaction. FOR UPDATE serializes any
-- concurrent reserve/release against the same item: the second goroutine
-- blocks here until the first commits, which is what prevents overselling
-- the last unit (spec.md Edge Case 1).
--
-- Unlike List, this reads the PERSISTED reserved_stock column — the
-- write-path source of truth that the 5 s tick converges with the
-- lazy-computed value.
SELECT
    id,
    name,
    total_stock,
    reserved_stock,
    created_at,
    updated_at
FROM items
WHERE id = $1
FOR UPDATE;
