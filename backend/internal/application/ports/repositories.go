package ports

import (
	"context"
	"time"

	"github.com/google/uuid"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// ItemRepository is the persistence port for the items table.
//
// Signatures match data-model.md §4. The split between List (no Tx,
// pool-backed) and the FOR UPDATE / UPDATE methods (Tx-bound) is
// intentional: lazy expiration on inventory reads is mandatory
// (FR-012 + Constitution Technical Standards "TTL evaluation") and
// must run outside a transaction; the write path must serialize on
// the items row inside the UoW transaction (data-model.md §3.4).
//
// The struct that implements this (T030) holds the *pgxpool.Pool for
// List and accepts the Tx for the locked methods.
type ItemRepository interface {
	// List runs the lazy-filter SQL from data-model.md §3.4 and
	// returns the inventory snapshot. ReservedStock on the returned
	// items is COMPUTED on the fly from a JOIN on active reservations
	// with expires_at > NOW(), not read from the items column. The
	// persisted column is the write-path source of truth; the read
	// path is FR-012-correct without waiting for the 5 s tick.
	List(ctx context.Context) ([]*domain.Item, error)

	// LockForUpdate issues `SELECT ... FROM items WHERE id = $1 FOR
	// UPDATE` inside the supplied transaction and returns the row.
	// The returned Item carries the PERSISTED reserved_stock value
	// (the write-path source of truth), not the lazy-computed value.
	// Returns domain.ErrItemNotFound when the row does not exist.
	LockForUpdate(ctx context.Context, tx Tx, id uuid.UUID) (*domain.Item, error)

	// UpdateReservedStock issues `UPDATE items SET reserved_stock =
	// $reserved, updated_at = NOW() WHERE id = $id` inside the
	// supplied transaction. Callers are expected to have called
	// LockForUpdate first; the CHECK constraint on the column
	// (reserved_stock between 0 and total_stock) is the
	// database-level oversell safety net.
	UpdateReservedStock(ctx context.Context, tx Tx, id uuid.UUID, reserved int) error
}

// ReservationRepository is the persistence port for the reservations
// table. All methods take a Tx because every operation participates in
// the UoW transaction (Reserve / Release / Reclaim flows in
// data-model.md §3.1, §3.2, §3.3).
type ReservationRepository interface {
	// Insert persists a new reservation. On success the input's
	// ReservationCode is populated from the DB-issued IDENTITY
	// column (FR-020). The handler then surfaces both the UUID id
	// (bearer credential) and the display short code to the client.
	Insert(ctx context.Context, tx Tx, r *domain.Reservation) error

	// GetByID fetches by primary key. Returns domain.ErrReservationNotFound
	// when the row does not exist (the implicit-bearer-credential
	// model: a wrong UUID can never resolve to a real reservation,
	// so 404 is correct here even though we have no auth).
	GetByID(ctx context.Context, tx Tx, id uuid.UUID) (*domain.Reservation, error)

	// UpdateStatus transitions the reservation to status (one of the
	// closed enum values from domain.Status). releasedAt is set only
	// on the active -> released transition (manual DELETE via T055);
	// pass nil for active -> expired (the ticker via T035).
	UpdateStatus(ctx context.Context, tx Tx, id uuid.UUID, status string, releasedAt *time.Time) error

	// ListExpired returns active reservations whose deadline has
	// passed (`status = 'active' AND expires_at <= NOW()`). The
	// 5 s reclaim tick (T036) consumes this to flip them to
	// expired and return their held stock.
	ListExpired(ctx context.Context, tx Tx) ([]*domain.Reservation, error)
}

// IdempotencyRepository is the persistence port for the
// idempotency_keys table that anchors Constitution Principle III.
//
// Reserve flow (T034) sequence: Find -> branch on hash match -> if no
// match and no row, Store after the rest of the transaction succeeds.
// The whole sequence runs inside the same Tx as the FOR UPDATE lock
// so a concurrent duplicate either blocks on the lock or hits the
// unique-key conflict on Store.
type IdempotencyRepository interface {
	// Find looks up the record by key. Returns (nil, nil) when no
	// row matches — callers branch on the pointer rather than on a
	// sentinel error, because "not found" is the happy path here
	// (first-time request).
	Find(ctx context.Context, tx Tx, key string) (*domain.IdempotencyRecord, error)

	// Store inserts the record. Callers MUST set RequestHash,
	// ResponseStatus, ResponseBody, ReservationID (when applicable)
	// before calling. Returns an error on duplicate key — callers
	// treat that as a concurrent race the FOR UPDATE lock already
	// resolved (the winning goroutine's Find on its second pass sees
	// the stored row and replays).
	Store(ctx context.Context, tx Tx, record *domain.IdempotencyRecord) error
}
