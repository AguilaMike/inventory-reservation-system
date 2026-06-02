// Package http hosts the HTTP entrypoint of the Reservation System:
// the Chi router skeleton, the cross-cutting middlewares (in the
// middleware/ subpackage), the error envelope mapper (errors.go,
// T019), and the per-endpoint handlers (handlers/, T020..T071).
//
// Note on the package name: this package is `http`, which collides
// with stdlib net/http when imported from outside. External callers
// (cmd/api/main.go T023, integration tests T022) import it with an
// alias, e.g. `httpiface "github.com/.../interfaces/http"`. Inside
// this package's files, `http.X` refers to net/http — your own
// package is never referenced by name from within itself, so the
// collision is only visible at the import boundary.
package http

import (
	"log/slog"

	"github.com/go-chi/chi/v5"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
)

// NewRouter returns a *chi.Mux with the four cross-cutting middlewares
// wired in this order:
//
//	RequestID -> Recovery -> Logging -> CORS
//
// Reasoning:
//   - RequestID first so every downstream layer (Recovery's panic
//     log, Logging's access log, future business logs) carries the
//     same request_id.
//   - Recovery before Logging so a panic-induced 500 is still
//     captured by the access log (Logging is the second-innermost
//     wrapper; it observes the response after Recovery wrote it).
//   - CORS last so it sets headers on the actual response and can
//     short-circuit OPTIONS preflight without disturbing the chain.
//
// Business routes are NOT registered here. They land in:
//   - T020 GET  /healthz
//   - T021 GET  /readyz
//   - T039 GET  /items
//   - T040 POST /reservations
//   - T056 DELETE /reservations/{id}
//   - T064 GET  /ws
//
// cmd/api/main.go (T023) calls NewRouter, attaches the handlers,
// and starts http.Server.
func NewRouter(logger *slog.Logger) *chi.Mux {
	r := chi.NewRouter()
	r.Use(middleware.RequestID)
	r.Use(middleware.Recovery(logger))
	r.Use(middleware.Logging(logger))
	r.Use(middleware.CORS)
	return r
}
