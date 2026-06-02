-- IdempotencyRepository.Store — persist the outcome of POST /reservations
-- (data-model.md §3.1 step 6).
--
-- Runs inside the same UnitOfWork transaction as the FOR UPDATE lock. A
-- duplicate-key error is propagated verbatim: the caller treats it as a
-- concurrent race the row lock already resolved (the winning goroutine's
-- second Find sees the stored row and replays). reservation_id is NULL
-- when the original outcome produced no reservation (e.g. a 4xx response).
INSERT INTO idempotency_keys
    (key, request_hash, response_status, response_body, reservation_id)
VALUES ($1, $2, $3, $4, $5);
