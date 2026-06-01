package middleware

import (
	"context"
	"net/http"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// HeaderIdempotencyKey is the mandatory header on POST /reservations
// (FR-004). Its value is the client-generated UUID v4 (T049) that anchors
// the idempotency replay semantics.
const HeaderIdempotencyKey = "Idempotency-Key"

// ctxKeyIdempotency is this package's second context key (request_id uses
// the zero value in request_id.go). Distinct value, same unexported type,
// so neither collides nor is reachable from outside the package.
const ctxKeyIdempotency contextKey = 1

// idempotencyOutcome is what the middleware stashes in the context: the
// validated key on success, or the sentinel error the handler must map.
// Carrying the error (instead of writing it here) keeps a single error
// mapper — interfaces/http/errors.go WriteError — and avoids an import
// cycle (the http package already imports this one).
type idempotencyOutcome struct {
	key string
	err error
}

// IdempotencyKey extracts and validates the Idempotency-Key header, then
// stores the outcome in the request context for the handler to consume
// via IdempotencyKeyFromContext. It deliberately does NOT short-circuit:
// POST /reservations reads the key first thing anyway, so letting the
// handler surface the error through the shared WriteError mapper keeps the
// wire-format mapping in exactly one place (data-model.md §2).
//
// Validation (research.md R-07):
//   - absent / empty   -> domain.ErrMissingIdempotencyKey (400)
//   - >255 chars or any non-printable-ASCII byte -> domain.ErrInvalidIdempotencyKey (400)
func IdempotencyKey(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		outcome := validateIdempotencyKey(r.Header.Get(HeaderIdempotencyKey))
		ctx := context.WithValue(r.Context(), ctxKeyIdempotency, outcome)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func validateIdempotencyKey(raw string) idempotencyOutcome {
	if raw == "" {
		return idempotencyOutcome{err: domain.ErrMissingIdempotencyKey}
	}
	if len(raw) > 255 || !isASCIIPrintable(raw) {
		return idempotencyOutcome{err: domain.ErrInvalidIdempotencyKey}
	}
	return idempotencyOutcome{key: raw}
}

// isASCIIPrintable reports whether every byte is in the printable ASCII
// range 0x20 (space) .. 0x7E (~). Iterating bytes (not runes) is correct
// here: any multi-byte UTF-8 sequence contains bytes >= 0x80, which this
// rejects, so non-ASCII input never slips through.
func isASCIIPrintable(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < 0x20 || s[i] > 0x7e {
			return false
		}
	}
	return true
}

// IdempotencyKeyFromContext returns the validated key, or the sentinel
// error the handler maps via WriteError. If the middleware did not run
// (e.g. a handler unit-tested in isolation), it returns
// ErrMissingIdempotencyKey — the safe default for a mandatory header.
func IdempotencyKeyFromContext(ctx context.Context) (string, error) {
	if v, ok := ctx.Value(ctxKeyIdempotency).(idempotencyOutcome); ok {
		return v.key, v.err
	}
	return "", domain.ErrMissingIdempotencyKey
}
