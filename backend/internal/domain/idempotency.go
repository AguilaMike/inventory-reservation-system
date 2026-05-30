package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// IdempotencyRecord captures the side-effect outcome of a
// POST /reservations request so retries return the same answer without
// re-decrementing stock (Constitution Principle III, data-model.md
// §1.3, FR-004 / FR-005).
//
// Phase 2 T014 lands the struct definition. The companion canonical-JSON
// SHA-256 helper (used to compute RequestHash) arrives in T026
// (Phase 3 US1).
type IdempotencyRecord struct {
	// Key is the verbatim `Idempotency-Key` header value (1..255
	// ASCII printable, validated by the middleware T038).
	Key string

	// RequestHash is the lowercase hex SHA-256 (64 chars) of the
	// canonical JSON payload — keys sorted, no insignificant
	// whitespace — produced by the helper in T026.
	RequestHash string

	// ResponseStatus is the HTTP status of the original response
	// (e.g., 201 on success, 409 on insufficient_stock). Replayed
	// verbatim on a matching key+hash.
	ResponseStatus int

	// ResponseBody is the captured response body. RawMessage so we
	// store and replay JSON without re-parsing; the bytes are written
	// straight to the response writer on replay.
	ResponseBody json.RawMessage

	// ReservationID is non-nil only when the original outcome
	// produced a reservation (i.e., ResponseStatus == 201).
	ReservationID *uuid.UUID

	CreatedAt time.Time
}
