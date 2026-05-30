package ports

// Broadcaster is the port use cases and the 5 s reclaim ticker call to
// fan out state changes to connected WebSocket clients. Implementations
// MUST be non-blocking: the real hub (T062, Phase 5) evicts slow
// consumers rather than backpressuring the caller, so a use case that
// publishes inside a transaction never stalls the transaction.
//
// During Phase 2 / 3 / 4 the composition root (T023) injects the no-op
// implementation in infrastructure/broadcaster/Noop so use cases
// compile and run end-to-end without WebSocket support. T065
// (Phase 5) swaps the binding to the real Hub; the port stays the
// same.
//
// Event type strings are stable identifiers shared with the OpenAPI
// WebSocket annex (specs/001-reservation-system/contracts/openapi.yaml)
// and research.md R-12:
//
//	"inventory.updated"      payload: full Item DTO
//	"reservation.expired"    payload: { reservation_id, item_id }
//	"reservation.released"   payload: { reservation_id, item_id }
//
// The hub adapter is responsible for JSON-encoding the payload inside
// the envelope research.md R-12 defines ({ type, ts, data }).
type Broadcaster interface {
	Publish(eventType string, payload any)
}
