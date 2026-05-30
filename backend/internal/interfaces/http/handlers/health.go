// Package handlers hosts the HTTP request handlers for the Reservation
// System. Each file groups handlers by resource (health.go for the
// probe endpoints, inventory.go for /items, reservations.go for
// /reservations, websocket.go for /ws). Wired by cmd/api/main.go
// (T023+) on the Chi router from interfaces/http/router.go.
package handlers

import (
	"context"
	"log/slog"
	nethttp "net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
)

// readyzPingTimeout is short on purpose: a slow /readyz means the
// orchestrator should NOT route traffic to this instance, so failing
// fast is the correct behavior (research.md R-11).
const readyzPingTimeout = 500 * time.Millisecond

// Healthz returns the liveness handler. 200 OK + `{"status":"ok"}` as
// long as the HTTP server is accepting connections — NO dependency
// checks (Kubernetes-style liveness: "is the process responsive?").
// Per FR-022 and research.md R-11.
//
// Body is a fixed string literal (not json.Marshal'd) because the
// response is invariant and probe loops are high-frequency. The
// logging middleware (T018) already demotes /healthz access logs to
// DEBUG so probe noise doesn't drown business events.
func Healthz() nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, _ *nethttp.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
}

// Readyz returns the readiness handler. It pings the supplied pool
// with a 500 ms timeout: 200 OK + `{"status":"ok"}` on success, 503
// Service Unavailable + the internal_error envelope on failure. Per
// FR-022 and research.md R-11.
//
// The timeout context is derived from r.Context() so a client
// cancellation propagates to the underlying pgx Ping query. The
// failure path logs at WARN (operational, not a code bug) and
// includes the request_id so on-call can correlate with the
// orchestrator's probe records.
//
// The 503 body is hardcoded rather than reusing http.WriteError
// because importing the parent `http` package from this `handlers`
// subpackage would create an import cycle. The shape still matches
// contracts/openapi.yaml ErrorEnvelope.
func Readyz(pool *pgxpool.Pool, logger *slog.Logger) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyzPingTimeout)
		defer cancel()

		if err := pool.Ping(ctx); err != nil {
			logger.Warn("http.readyz.ping_failed",
				"request_id", middleware.RequestIDFromContext(r.Context()),
				"error", err.Error(),
			)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(nethttp.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"code":"internal_error","message":"database unreachable"}`))
			return
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
}
