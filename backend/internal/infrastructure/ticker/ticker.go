// Package ticker drives the periodic stock-reclaim loop. It is the
// infrastructure adapter that turns wall-clock time into repeated
// ReclaimExpired invocations (data-model.md §3.3, T036); the use case
// itself owns the transaction and the post-commit broadcasts (option A),
// so the ticker only schedules the work and logs a one-line summary per
// tick.
package ticker

import (
	"context"
	"log/slog"
	"time"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
)

// DefaultInterval is the reclaim cadence when EXPIRATION_TICK_INTERVAL is
// unset. The composition root (T041) reads the env var and passes the
// resolved duration to NewTicker, so this package never touches os.Getenv
// and stays unit-testable with an injected interval.
const DefaultInterval = 5 * time.Second

// Ticker runs ReclaimExpired on a fixed interval until its context is
// cancelled.
type Ticker struct {
	reclaim  *usecases.ReclaimExpired
	interval time.Duration
	logger   *slog.Logger
}

// NewTicker wires the reclaim use case, the resolved interval, and the
// logger. interval must be > 0; callers (T041) clamp the env value before
// constructing.
func NewTicker(reclaim *usecases.ReclaimExpired, interval time.Duration, logger *slog.Logger) *Ticker {
	return &Ticker{reclaim: reclaim, interval: interval, logger: logger}
}

// Start blocks running the reclaim loop until ctx is cancelled, then
// returns. It is meant to run in its own goroutine, sharing the server's
// signal context so SIGINT/SIGTERM stops it together with the HTTP
// server (cmd/api/main.go, T041).
//
// The first reclaim runs after one interval, not immediately: at startup
// there is nothing to reclaim, and deferring avoids racing the server's
// readiness. A reclaim error is logged and the loop continues — a single
// failed tick (e.g. a transient DB blip) must not kill the reclaimer; the
// next tick retries.
func (t *Ticker) Start(ctx context.Context) {
	ticker := time.NewTicker(t.interval)
	defer ticker.Stop()

	t.logger.Info("ticker.started", "interval_ms", t.interval.Milliseconds())
	for {
		select {
		case <-ctx.Done():
			t.logger.Info("ticker.stopped")
			return
		case <-ticker.C:
			t.runOnce(ctx)
		}
	}
}

// runOnce executes a single reclaim pass and logs the summary. Errors are
// logged, never propagated — the loop owns resilience.
func (t *Ticker) runOnce(ctx context.Context) {
	result, err := t.reclaim.Execute(ctx)
	if err != nil {
		t.logger.Error("ticker.reclaim", "error", err.Error())
		return
	}
	if len(result.ExpiredReservations) == 0 {
		return // quiet tick — the common case; no noise in the logs
	}
	t.logger.Info("ticker.reclaimed",
		"items_affected", len(result.AffectedItems),
		"reservations_expired", len(result.ExpiredReservations),
	)
}
