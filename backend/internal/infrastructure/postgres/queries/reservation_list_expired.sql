-- ReservationRepository.ListExpired — active reservations past deadline
-- (data-model.md §3.3). Consumed by the 5 s reclaim tick (T035/T036) to
-- flip them to expired and return their held stock.
--
-- The partial index idx_reservations_expires_at (status = 'active')
-- backs this scan. Ordered by created_at for deterministic processing.
SELECT
    id,
    reservation_code,
    item_id,
    quantity,
    status,
    expires_at,
    created_at,
    released_at
FROM reservations
WHERE status = 'active'
  AND expires_at <= NOW()
ORDER BY created_at;
