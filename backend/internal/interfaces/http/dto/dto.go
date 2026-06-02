// Package dto holds the wire-format structs for the HTTP API. Every JSON
// tag here MUST match contracts/openapi.yaml exactly — the OpenAPI
// document is the source of truth (Constitution Technical Standards), and
// these types are the only place in the codebase that knows the cable
// format. Mapping from domain entities to DTOs happens in this package so
// the application layer never imports interfaces/http (Onion).
package dto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// Item is the GET /items element and the inventory.updated payload
// (openapi.yaml #/components/schemas/Item). available_stock and
// out_of_stock are server-computed derived fields, never persisted.
type Item struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	TotalStock     int       `json:"total_stock"`
	ReservedStock  int       `json:"reserved_stock"`
	AvailableStock int       `json:"available_stock"`
	OutOfStock     bool      `json:"out_of_stock"`
}

// NewItem maps a domain.Item to its wire form, computing the derived
// fields from the entity's methods.
func NewItem(it *domain.Item) Item {
	return Item{
		ID:             it.ID,
		Name:           it.Name,
		TotalStock:     it.TotalStock,
		ReservedStock:  it.ReservedStock,
		AvailableStock: it.AvailableStock(),
		OutOfStock:     it.OutOfStock(),
	}
}

// ListItemsResponse is the GET /items 200 body: { "items": [...] }.
type ListItemsResponse struct {
	Items []Item `json:"items"`
}

// NewListItemsResponse maps a slice of domain items to the response,
// guaranteeing a non-nil slice so the JSON is `[]` rather than `null`
// when the inventory is empty.
func NewListItemsResponse(items []*domain.Item) ListItemsResponse {
	out := make([]Item, 0, len(items))
	for _, it := range items {
		out = append(out, NewItem(it))
	}
	return ListItemsResponse{Items: out}
}

// CreateReservationRequest is the POST /reservations body
// (openapi.yaml #/components/schemas/CreateReservationRequest).
type CreateReservationRequest struct {
	ItemID   uuid.UUID `json:"item_id"`
	Quantity int       `json:"quantity"`
}

// Reservation is the POST /reservations 201 body
// (openapi.yaml #/components/schemas/Reservation). released_at is a
// pointer so it serializes to null when unset (status != released).
type Reservation struct {
	ID              uuid.UUID  `json:"id"`
	ReservationCode int64      `json:"reservation_code"`
	ItemID          uuid.UUID  `json:"item_id"`
	Quantity        int        `json:"quantity"`
	Status          string     `json:"status"`
	CreatedAt       time.Time  `json:"created_at"`
	ExpiresAt       time.Time  `json:"expires_at"`
	ReleasedAt      *time.Time `json:"released_at"`
}

// NewReservation maps a domain.Reservation to its wire form.
func NewReservation(res *domain.Reservation) Reservation {
	return Reservation{
		ID:              res.ID,
		ReservationCode: res.ReservationCode,
		ItemID:          res.ItemID,
		Quantity:        res.Quantity,
		Status:          string(res.Status),
		CreatedAt:       res.CreatedAt,
		ExpiresAt:       res.ExpiresAt,
		ReleasedAt:      res.ReleasedAt,
	}
}

// MarshalReservation renders the 201 response body for a created
// reservation. It is the usecases.ReservationSerializer the composition
// root injects into ReserveItem (T034/T041): keeping it here means the
// JSON shape lives in the interfaces layer while the use case stays
// HTTP-agnostic. The item argument is unused — the contract's 201 body is
// the Reservation alone — but the seam's signature carries it so future
// response shapes need no wiring change.
func MarshalReservation(res *domain.Reservation, _ *domain.Item) (json.RawMessage, error) {
	return json.Marshal(NewReservation(res))
}

// ReleaseResponse is the DELETE /reservations/{id} 200 body
// (openapi.yaml #/components/schemas/ReleaseResponse). Used by US2 (T056).
type ReleaseResponse struct {
	ID         uuid.UUID  `json:"id"`
	ItemID     uuid.UUID  `json:"item_id"`
	Status     string     `json:"status"`
	ReleasedAt *time.Time `json:"released_at"`
}

// The error envelope DTO (openapi.yaml #/components/schemas/Error) is NOT
// duplicated here: it already lives as http.ErrorEnvelope in errors.go
// (T019), written exclusively by the WriteError mapper. Handlers route all
// errors through that mapper, so there is a single source of truth for the
// error wire format.

// ReservationEvent is the data payload for the reservation.expired and
// reservation.released WebSocket events (research.md R-12): just the two
// UUIDs the client needs to reconcile its sidebar.
type ReservationEvent struct {
	ReservationID uuid.UUID `json:"reservation_id"`
	ItemID        uuid.UUID `json:"item_id"`
}

// WSEventPayload converts a domain value into the wire-format payload the
// WebSocket envelope carries (research.md R-12). It is the seam the hub
// (T065) applies before serializing, so the JSON shape stays in the
// interfaces layer and the use cases keep publishing plain domain values
// (Onion: application never imports this package).
//
//   - *domain.Item        -> the Item DTO (snake_case + derived fields),
//     matching the contract's inventory.updated payload.
//   - *domain.Reservation -> ReservationEvent {reservation_id, item_id},
//     matching reservation.expired / reservation.released.
//
// An unrecognized type is returned unchanged so an accidental new event
// still serializes (visibly wrong, not silently dropped).
func WSEventPayload(payload any) any {
	switch v := payload.(type) {
	case *domain.Item:
		return NewItem(v)
	case *domain.Reservation:
		return ReservationEvent{ReservationID: v.ID, ItemID: v.ItemID}
	default:
		return payload
	}
}
