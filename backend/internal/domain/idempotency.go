package domain

import (
	"crypto/sha256"
	"encoding/hex"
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

// Matches reports whether otherHash is the canonical hash of the request
// that originally produced this record (data-model.md §1.3). The Reserve
// use case (T034) calls it to tell a replay (same key, same payload ->
// return the stored response) from a conflict (same key, different
// payload -> ErrIdempotencyConflict, FR-005).
func (r *IdempotencyRecord) Matches(otherHash string) bool {
	return r.RequestHash == otherHash
}

// CanonicalSHA256 returns the lowercase hex SHA-256 of payload after
// canonicalizing it: every JSON object's keys are sorted lexicographically
// and insignificant whitespace is dropped (data-model.md §1.3,
// research.md R-07). Two requests that are semantically identical but
// differ only in key order or whitespace therefore hash to the same value,
// which is what lets a retried POST /reservations replay instead of
// conflict (FR-004 / FR-005).
//
// Canonicalization works by unmarshaling into the empty interface and
// re-marshaling: encoding/json emits map keys in sorted order and without
// gratuitous whitespace, so a single round-trip is sufficient — nested
// objects are normalized too. If payload is not valid JSON, the raw bytes
// are hashed as-is; the handler (T040) rejects malformed bodies with
// ErrInvalidPayload before this is reached on the happy path, so the
// fallback only ever guards against a non-JSON replay probe and still
// yields a stable, comparable digest.
func CanonicalSHA256(payload []byte) string {
	canonical := payload
	var v any
	if json.Unmarshal(payload, &v) == nil {
		// Re-marshaling a value decoded into `any` cannot fail: it holds
		// only JSON-native types (objects, arrays, strings, numbers,
		// bools, null), all of which encoding/json can serialize. The
		// error is discarded for that reason.
		canonical, _ = json.Marshal(v)
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}
