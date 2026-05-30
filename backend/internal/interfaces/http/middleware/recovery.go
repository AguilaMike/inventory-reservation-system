package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"
)

// internalErrorBody is the exact body the OpenAPI contract specifies
// for unexpected 5xx outcomes (interfaces/http/errors.go T019 emits
// the same envelope for sentinel errors that map to internal_error).
const internalErrorBody = `{"code":"internal_error","message":"internal server error"}`

// Recovery returns middleware that catches panics from any
// downstream handler. The recovered value and the stack trace go
// to the slog logger at ERROR (tagged with request_id when the
// RequestID middleware ran upstream); the client receives the
// documented internal_error envelope with status 500 and never
// sees the stack trace (basic OWASP-A05 hardening: do not leak
// implementation detail).
func Recovery(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				rec := recover()
				if rec == nil {
					return
				}
				logger.Error(
					"http.panic",
					"request_id", RequestIDFromContext(r.Context()),
					"method", r.Method,
					"path", r.URL.Path,
					"panic", rec,
					"stack", string(debug.Stack()),
				)
				w.Header().Set("Content-Type", "application/json; charset=utf-8")
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte(internalErrorBody))
			}()
			next.ServeHTTP(w, r)
		})
	}
}
