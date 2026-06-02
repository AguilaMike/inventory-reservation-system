-- ItemRepository.List — inventory snapshot for GET /items (data-model.md §3.4).
--
-- reserved_stock is COMPUTED on the fly, NOT read from the items column:
-- the correlated subquery sums the quantity of only the still-active,
-- not-yet-expired reservations. This is mandatory lazy expiration
-- (FR-012 + Constitution "TTL evaluation") — clients reading after a
-- 60 s deadline see the returned stock before the 5 s reclaim tick runs.
SELECT
    i.id,
    i.name,
    i.total_stock,
    COALESCE((
        SELECT SUM(r.quantity)::INT
        FROM reservations r
        WHERE r.item_id = i.id
          AND r.status = 'active'
          AND r.expires_at > NOW()
    ), 0) AS reserved_stock,
    i.created_at,
    i.updated_at
FROM items i
ORDER BY i.name;
