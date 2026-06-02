package handlers

import (
	"log/slog"
	nethttp "net/http"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
)

// WebSocketServer is the slice of ws.Hub this handler needs
// (accept-interfaces): Serve upgrades the request, registers the client,
// and starts its pumps. The hub satisfies it; a fake can stand in for tests.
type WebSocketServer interface {
	Serve(w nethttp.ResponseWriter, r *nethttp.Request) error
}

// WebSocket returns the GET /ws handler (T064). It delegates the upgrade,
// registration, and pump startup to the hub's Serve seam, keeping the
// WebSocket internals private to the ws package. Connections are anonymous
// (R-12: the dashboard has no auth; the client is a passive subscriber).
//
// On a successful upgrade the response has already been hijacked, so the
// handler returns without writing anything further. An upgrade failure has
// already written its own HTTP error; we only log it.
func WebSocket(hub WebSocketServer, logger *slog.Logger) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		if err := hub.Serve(w, r); err != nil {
			logger.Warn("ws.upgrade.failed",
				"request_id", middleware.RequestIDFromContext(r.Context()),
				"error", err.Error(),
			)
		}
	}
}
