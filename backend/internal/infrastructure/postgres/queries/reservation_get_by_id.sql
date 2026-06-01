-- ReservationRepository.GetByID — fetch by primary key inside the tx
-- (data-model.md §3.2 step 1).
--
-- A miss returns domain.ErrReservationNotFound at the Go layer: under
-- the implicit-bearer-credential model (FR-019) a wrong UUID can never
-- resolve to a real reservation, so 404 is the correct response.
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
WHERE id = $1;
