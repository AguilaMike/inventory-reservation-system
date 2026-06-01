// Package domain holds the inner Onion layer of the Reservation System:
// entities, value objects, and the sentinel errors below. ZERO external
// dependencies (Constitution Principle V).
package domain

import "errors"

// Sentinel errors for the domain layer. Each value is declared once and
// compared via errors.Is from any caller. The HTTP mapping is the
// authoritative table in data-model.md §2 and is implemented by
// interfaces/http/errors.go (T019); the comments below mirror it so
// the source-of-truth distance is exactly one file.
var (
	// ErrItemNotFound is returned when a lookup by item ID has no
	// matching row. Mapped to HTTP 404 `item_not_found`.
	ErrItemNotFound = errors.New("item not found")

	// ErrReservationNotFound is returned when a lookup by reservation
	// ID has no matching row. Mapped to HTTP 404
	// `reservation_not_found`.
	ErrReservationNotFound = errors.New("reservation not found")

	// ErrInvalidQuantity is raised by domain.Item.Reserve (T024) when
	// quantity is <= 0, missing, or non-integer. Mapped to HTTP 400
	// `invalid_quantity`.
	ErrInvalidQuantity = errors.New("invalid quantity")

	// ErrInvalidPayload is raised by the POST /reservations handler
	// (T040) when the body fails JSON parsing or a required field is
	// missing. Mapped to HTTP 400 `invalid_payload`.
	ErrInvalidPayload = errors.New("invalid payload")

	// ErrInsufficientStock is raised by domain.Item.Reserve (T024)
	// when quantity > available_stock at the moment of the FOR UPDATE
	// lock. Mapped to HTTP 409 `insufficient_stock`; FR-007 requires
	// the response body to include the current available_stock so the
	// client can correct user input without a round-trip.
	ErrInsufficientStock = errors.New("insufficient stock")

	// ErrIdempotencyConflict is raised by usecases.ReserveItem (T034)
	// when the same Idempotency-Key is reused with a different
	// request_hash. Mapped to HTTP 409 `idempotency_conflict` — a
	// distinct error code from `insufficient_stock` so clients can
	// disambiguate without parsing prose (FR-015).
	ErrIdempotencyConflict = errors.New("idempotency conflict")

	// ErrMissingIdempotencyKey is raised by the Idempotency-Key
	// middleware (T038) when the header is absent or empty. Mapped to
	// HTTP 400 `missing_idempotency_key`.
	ErrMissingIdempotencyKey = errors.New("missing idempotency key")

	// ErrInvalidIdempotencyKey is raised by the middleware (T038)
	// when the header fails format/length validation (ASCII printable,
	// 1..255 chars per research.md R-07). Mapped to HTTP 400
	// `invalid_idempotency_key`.
	ErrInvalidIdempotencyKey = errors.New("invalid idempotency key")

	// ErrInvariantViolation is raised when a domain invariant is
	// breached (e.g., domain.Item.Release called with qty larger than
	// the recorded reserved_stock). These represent bugs, not user
	// errors; the mapper (T019) emits HTTP 500 `internal_error` and
	// the handler logs at ERROR level so they surface in observability.
	ErrInvariantViolation = errors.New("domain invariant violation")

	// ErrIdempotencyKeyExists signals that a Store hit the primary-key
	// unique constraint on idempotency_keys: a concurrent request with
	// the SAME key already committed its record between this
	// transaction's Find (which saw nothing) and its Store. This is NOT
	// a client error — it is the row-lock race the IdempotencyRepository
	// port documents. usecases.ReserveItem catches it and retries the
	// transaction once, whose Find then sees the committed row and
	// replays (FR-004 / FR-005). It is internal to the application layer
	// and never reaches the HTTP error mapper.
	ErrIdempotencyKeyExists = errors.New("idempotency key already exists")
)
