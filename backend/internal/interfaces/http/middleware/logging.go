package middleware

import (
	"log/slog"
	"net/http"
	"time"

	chimiddleware "github.com/go-chi/chi/v5/middleware"
)

// probePaths are demoted from INFO to DEBUG to avoid drowning
// business events in orchestrator probe noise (kubelet, ALB, etc.
// hit /healthz and /readyz on tight loops).
var probePaths = map[string]struct{}{
	"/healthz": {},
	"/readyz":  {},
}

// Logging emits one slog access log per HTTP request, matching the
// envelope from research.md R-10 (the logger factory T011 set up
// the JSON handler; this middleware just adds the per-request
// attrs).
//
// Levels:
//   - DEBUG  probe paths and OPTIONS preflight (high-frequency noise).
//   - ERROR  status >= 500 (panics and explicit 5xx outcomes).
//   - INFO   everything else.
func Logging(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			// NewWrapResponseWriter preserves Hijacker/Flusher/Pusher so
			// WebSocket upgrades (T064) keep working through this layer.
			ww := chimiddleware.NewWrapResponseWriter(w, r.ProtoMajor)

			next.ServeHTTP(ww, r)
			elapsed := time.Since(start)

			level := slog.LevelInfo
			if _, isProbe := probePaths[r.URL.Path]; isProbe || r.Method == http.MethodOptions {
				level = slog.LevelDebug
			}
			if ww.Status() >= 500 {
				level = slog.LevelError
			}

			logger.Log(r.Context(), level, "http.request",
				"request_id", RequestIDFromContext(r.Context()),
				"method", r.Method,
				"path", r.URL.Path,
				"status", ww.Status(),
				"duration_ms", elapsed.Milliseconds(),
				"bytes", ww.BytesWritten(),
				"remote_addr", r.RemoteAddr,
			)
		})
	}
}
