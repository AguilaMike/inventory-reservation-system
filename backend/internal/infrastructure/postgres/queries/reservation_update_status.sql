-- ReservationRepository.UpdateStatus — transition the reservation
-- (data-model.md §3.2 step 5, §3.3).
--
-- released_at ($3) is set only on the active -> released transition
-- (manual DELETE, T055); pass NULL for active -> expired (the 5 s tick,
-- T035). The WHERE clause carries no status guard — the use case already
-- verified the current status under the items FOR UPDATE lock, which
-- serializes concurrent transitions on the same reservation.
UPDATE reservations
SET status = $2,
    released_at = $3
WHERE id = $1;
