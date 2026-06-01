-- IdempotencyRepository.Find — look up a stored response by key
-- (data-model.md §3.1 step 1).
--
-- Runs inside the UnitOfWork transaction. A miss is the happy path of a
-- first-time request, so the Go layer turns pgx.ErrNoRows into (nil, nil)
-- and the caller branches on the pointer rather than on a sentinel error.
SELECT
    key,
    request_hash,
    response_status,
    response_body,
    reservation_id,
    created_at
FROM idempotency_keys
WHERE key = $1;
