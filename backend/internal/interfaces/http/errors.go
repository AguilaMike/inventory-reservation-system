package http

import (
	"encoding/json"
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
)

// ErrorEnvelope matches the Error schema in
// specs/001-reservation-system/contracts/openapi.yaml. JSON tags are
// the wire contract; renaming any of them is a breaking change.
type ErrorEnvelope struct {
	Code           string `json:"code"`
	Message        string `json:"message"`
	Field          string `json:"field,omitempty"`
	AvailableStock *int   `json:"available_stock,omitempty"`
}

// ErrorOptions carries the FR-required extras that some envelopes
// must include:
//   - Field           for FR-006 (invalid_quantity / invalid_payload).
//   - AvailableStock  for FR-007 (insufficient_stock must include the
//     current count so the client can correct user input without an
//     extra round-trip).
type ErrorOptions struct {
	Field          string
	AvailableStock *int
}

// errorMapping enumerates one row of the data-model.md §2 table.
type errorMapping struct {
	status  int
	code    string
	message string
}

// orderedMappings is a slice (deliberately not a map) so iteration
// order is deterministic. Map iteration in Go is randomized, which
// would matter only in the pathological case of an error chain
// wrapping two sentinels — but that's the kind of landmine we'd
// rather avoid than document.
var orderedMappings = []struct {
	sentinel error
	mapping  errorMapping
}{
	{domain.ErrItemNotFound, errorMapping{nethttp.StatusNotFound, "item_not_found", "item not found"}},
	{domain.ErrReservationNotFound, errorMapping{nethttp.StatusNotFound, "reservation_not_found", "reservation not found"}},
	{domain.ErrInvalidQuantity, errorMapping{nethttp.StatusBadRequest, "invalid_quantity", "quantity must be a positive integer"}},
	{domain.ErrInvalidPayload, errorMapping{nethttp.StatusBadRequest, "invalid_payload", "request body could not be parsed"}},
	{domain.ErrInsufficientStock, errorMapping{nethttp.StatusConflict, "insufficient_stock", "not enough available stock"}},
	{domain.ErrIdempotencyConflict, errorMapping{nethttp.StatusConflict, "idempotency_conflict", "idempotency key reused with different payload"}},
	{domain.ErrMissingIdempotencyKey, errorMapping{nethttp.StatusBadRequest, "missing_idempotency_key", "Idempotency-Key header is required"}},
	{domain.ErrInvalidIdempotencyKey, errorMapping{nethttp.StatusBadRequest, "invalid_idempotency_key", "Idempotency-Key must be 1-255 ASCII printable characters"}},
	{domain.ErrInvariantViolation, errorMapping{nethttp.StatusInternalServerError, "internal_error", "internal server error"}},
}

// fallbackMapping is what an unmapped error becomes on the wire.
// The full error string never reaches the client — it goes to the
// log at ERROR for observability (basic OWASP-A05 hardening,
// matching the recovery middleware's stack-trace handling).
var fallbackMapping = errorMapping{nethttp.StatusInternalServerError, "internal_error", "internal server error"}

// WriteError writes a JSON error envelope to w mapped from err. The
// mapping follows the data-model.md §2 table:
//
//   - sentinel matches via errors.Is -> documented (status, code, message).
//   - no match                       -> 500 internal_error + ERROR log.
//
// Handlers MUST go through this function (or WriteErrorWith) instead
// of writing status codes directly — that's the only way the wire
// surface stays in lockstep with the OpenAPI contract.
func WriteError(w nethttp.ResponseWriter, r *nethttp.Request, logger *slog.Logger, err error) {
	writeMapped(w, r, logger, err, ErrorOptions{})
}

// WriteErrorWith is the variant for callers that need to populate
// the optional Field / AvailableStock fields of the envelope.
func WriteErrorWith(w nethttp.ResponseWriter, r *nethttp.Request, logger *slog.Logger, err error, opts ErrorOptions) {
	writeMapped(w, r, logger, err, opts)
}

func writeMapped(w nethttp.ResponseWriter, r *nethttp.Request, logger *slog.Logger, err error, opts ErrorOptions) {
	if err == nil {
		return
	}
	m, matched := lookupMapping(err)
	if !matched {
		logger.Error("http.unmapped_error",
			"request_id", middleware.RequestIDFromContext(r.Context()),
			"method", r.Method,
			"path", r.URL.Path,
			"error", err.Error(),
		)
		m = fallbackMapping
	}
	env := ErrorEnvelope{
		Code:           m.code,
		Message:        m.message,
		Field:          opts.Field,
		AvailableStock: opts.AvailableStock,
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(m.status)
	// json.Encoder writes a trailing newline; that's standard JSON
	// over HTTP and fine for clients.
	_ = json.NewEncoder(w).Encode(env)
}

func lookupMapping(err error) (errorMapping, bool) {
	for _, entry := range orderedMappings {
		if errors.Is(err, entry.sentinel) {
			return entry.mapping, true
		}
	}
	return errorMapping{}, false
}
