// Package broadcaster holds the implementations of the
// ports.Broadcaster contract. The Noop type below is used during
// Phase 2 / 3 / 4 of /speckit.implement so use cases (T034, T035,
// T055) compile and run end-to-end without WebSocket support. T065
// (Phase 5) wires the real Hub from infrastructure/ws/ at the
// composition root — the port doesn't change, only the binding.
//
// This package is deliberately separate from infrastructure/ws/ (per
// the F-08 fix from /speckit.analyze pass 4): ws/ is reserved for the
// real WebSocket Hub (T062..T064), and the no-op is not a WebSocket
// concern.
package broadcaster

import "github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"

// Noop is a Broadcaster that drops every event. Safe for concurrent
// use because it has no state. Use cases that publish through this
// type are correct as-written; only the observable side effect of
// fanout is missing.
type Noop struct{}

// NewNoop returns a stateless no-op Broadcaster. The return type is
// the port interface so callers can store it as ports.Broadcaster
// without an extra conversion.
func NewNoop() ports.Broadcaster {
	return Noop{}
}

// Publish satisfies ports.Broadcaster. Returns immediately.
func (Noop) Publish(_ string, _ any) {}
