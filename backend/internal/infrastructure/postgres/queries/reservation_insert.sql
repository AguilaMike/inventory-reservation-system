-- ReservationRepository.Insert — persist a new active reservation
-- (data-model.md §3.1 step 5).
--
-- created_at is supplied explicitly (not left to DEFAULT NOW()) so it
-- stays consistent with expires_at, which the domain computed as
-- created_at + 60s from the injected Clock. reservation_code is omitted
-- on purpose: the column is GENERATED ALWAYS AS IDENTITY, so PostgreSQL
-- issues it and we read it back via RETURNING to populate the struct
-- (FR-020). released_at stays NULL until an active -> released transition.
INSERT INTO reservations (id, item_id, quantity, status, expires_at, created_at)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING reservation_code;
