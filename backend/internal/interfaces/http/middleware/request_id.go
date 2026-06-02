// Package middleware holds the cross-cutting HTTP middlewares wired
// by NewRouter (T018). Each middleware is a small, well-documented
// function so reviewers can trace what every request goes through
// before reaching a handler.
package middleware

import (
	"context"
	"net/http"

	"github.com/google/uuid"
)

// HeaderRequestID is the header name read on inbound and echoed on
// outbound. Clients may supply their own ID (useful for tracing
// across services); if absent, the middleware generates a UUID v4.
const HeaderRequestID = "X-Request-ID"

// contextKey is the unexported context-key type used by this
// package. Keeping it unexported prevents collisions from outside
// callers that might write the same string key by accident.
type contextKey int

const ctxKeyRequestID contextKey = iota

// RequestID reads X-Request-ID; generates a UUID v4 if missing;
// stores it in the request context; echoes it in the response
// header. Use RequestIDFromContext to read it from downstream
// handlers, use cases (slog.With("request_id", ...)), or tests.
func RequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rid := r.Header.Get(HeaderRequestID)
		if rid == "" {
			if u, err := uuid.NewRandom(); err == nil {
				rid = u.String()
			} else {
				// Extremely rare (crypto/rand failure). Use a
				// deterministic placeholder so the chain keeps
				// working; the panic recoverer would otherwise be
				// hit by the same RNG failure shortly.
				rid = "rid-rng-failure"
			}
		}
		w.Header().Set(HeaderRequestID, rid)
		ctx := context.WithValue(r.Context(), ctxKeyRequestID, rid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// RequestIDFromContext returns the request_id stored by the
// RequestID middleware. Returns "" if the middleware did not run
// for this request (e.g., a unit test that calls a handler
// directly without going through the router).
func RequestIDFromContext(ctx context.Context) string {
	if v, ok := ctx.Value(ctxKeyRequestID).(string); ok {
		return v
	}
	return ""
}
