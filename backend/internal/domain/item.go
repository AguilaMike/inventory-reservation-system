package domain

import (
	"time"

	"github.com/google/uuid"
)

// Item is the inner-Onion entity for a stockable product. Fields below
// match data-model.md §1.1 verbatim and the items table schema from
// db/migrations/0001_init.sql.
//
// Phase 2 T014 lands the struct definition so ports/repositories.go
// compiles; the Reserve / Release / AvailableStock / OutOfStock methods
// arrive in T024 (Phase 3 US1) along with the invariant checks. Fields
// will NOT change in T024 — only behavior is added.
type Item struct {
	ID            uuid.UUID
	Name          string // 1..200 chars
	TotalStock    int    // >= 0
	ReservedStock int    // 0 <= ReservedStock <= TotalStock
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// AvailableStock is the derived quantity a shopper can still reserve
// (data-model.md §1.1). It is never persisted; the items table stores
// only TotalStock and ReservedStock.
func (i *Item) AvailableStock() int {
	return i.TotalStock - i.ReservedStock
}

// OutOfStock reports whether nothing is available to reserve. Derived,
// never persisted (data-model.md §1.1).
func (i *Item) OutOfStock() bool {
	return i.AvailableStock() == 0
}

// Reserve adds qty to ReservedStock after enforcing the invariants
// (data-model.md §1.1). It mutates the receiver only on success.
//
//   - qty <= 0          -> ErrInvalidQuantity
//   - qty > available   -> ErrInsufficientStock
//
// The DB CHECK (reserved_stock <= total_stock) is the persistence-layer
// safety net; this method is the first line of defense so the use case
// never issues an over-reserving UPDATE.
func (i *Item) Reserve(qty int) error {
	if qty <= 0 {
		return ErrInvalidQuantity
	}
	if qty > i.AvailableStock() {
		return ErrInsufficientStock
	}
	i.ReservedStock += qty
	return nil
}

// Release subtracts qty from ReservedStock (data-model.md §1.1). It
// mutates the receiver only on success.
//
//   - qty > ReservedStock -> ErrInvariantViolation
//
// Over-release means the caller passed a reservation whose quantity
// exceeds the recorded reserved stock — a bug, not a user error — so it
// maps to HTTP 500 (data-model.md §2), never a 4xx.
func (i *Item) Release(qty int) error {
	if qty > i.ReservedStock {
		return ErrInvariantViolation
	}
	i.ReservedStock -= qty
	return nil
}
