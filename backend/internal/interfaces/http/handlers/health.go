// Package handlers hosts the HTTP request handlers for the Reservation
// System. Each file groups handlers by resource (health.go for the
// probe endpoints, inventory.go for /items, reservations.go for
// /reservations, websocket.go for /ws). Wired by cmd/api/main.go
// (T023+) on the Chi router from interfaces/http/router.go.
package handlers

import nethttp "net/http"

// Healthz returns the liveness handler. 200 OK + `{"status":"ok"}` as
// long as the HTTP server is accepting connections — NO dependency
// checks (Kubernetes-style liveness: "is the process responsive?").
// Per FR-022 and research.md R-11.
//
// Body is a fixed string literal (not json.Marshal'd) because the
// response is invariant and probe loops are high-frequency. The
// logging middleware (T018) already demotes /healthz access logs to
// DEBUG so probe noise doesn't drown business events.
//
// T021 (/readyz) adds the readiness handler to this same file in
// the following commit.
func Healthz() nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, _ *nethttp.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}
}
