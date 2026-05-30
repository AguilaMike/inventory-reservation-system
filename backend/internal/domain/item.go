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
