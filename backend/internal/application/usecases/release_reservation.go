package usecases

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// ReleaseStatus is the outcome the handler maps to the ReleaseResponse
// `status` field (contracts/openapi.yaml). All three are 200 responses;
// only StatusReleasedNow moved stock.
type ReleaseStatus string

const (
	// ReleaseReleasedNow: this call flipped active -> released and
	// returned the held stock.
	ReleaseReleasedNow ReleaseStatus = "released"
	// ReleaseAlreadyReleased: a prior release already returned the stock;
	// no-op (FR-010, Edge Case 6).
	ReleaseAlreadyReleased ReleaseStatus = "already_released"
	// ReleaseAlreadyExpired: the TTL reclaim already returned the stock;
	// no-op (FR-010, Edge Case 7).
	ReleaseAlreadyExpired ReleaseStatus = "already_expired"
)

// ReleaseResult is what ReleaseReservation.Execute returns. The handler
// (T056) maps Status to the wire ReleaseResponse and writes 200. Item is
// set only when stock actually moved (Status == released) so the caller
// can broadcast inventory.updated; ReleasedAt mirrors the persisted stamp.
type ReleaseResult struct {
	Status      ReleaseStatus
	Reservation *domain.Reservation
	Item        *domain.Item
	ReleasedAt  *time.Time
}

// ReleaseReservation is the use case behind DELETE /reservations/{id}
// (data-model.md §3.2). It releases an active reservation and returns its
// held stock, or short-circuits to a no-op when the reservation is already
// released or expired — the idempotency guarantee for release (FR-010).
// The whole flow runs in one UnitOfWork transaction; the row lock on the
// item serializes a concurrent release vs. the reclaim ticker (Edge Case 2).
type ReleaseReservation struct {
	uow          ports.UnitOfWork
	items        ports.ItemRepository
	reservations ports.ReservationRepository
	clock        ports.Clock
	broadcaster  ports.Broadcaster
	logger       *slog.Logger
}

// NewReleaseReservation wires the ports, clock, broadcaster, and logger.
func NewReleaseReservation(
	uow ports.UnitOfWork,
	items ports.ItemRepository,
	reservations ports.ReservationRepository,
	clock ports.Clock,
	broadcaster ports.Broadcaster,
	logger *slog.Logger,
) *ReleaseReservation {
	return &ReleaseReservation{
		uow:          uow,
		items:        items,
		reservations: reservations,
		clock:        clock,
		broadcaster:  broadcaster,
		logger:       logger,
	}
}

// Execute releases the reservation and, only when stock actually moved,
// broadcasts reservation.released + inventory.updated AFTER commit (never
// before — emitting for state that might roll back would show fictional
// stock, data-model.md §3.2).
func (uc *ReleaseReservation) Execute(ctx context.Context, reservationID uuid.UUID, requestID string) (*ReleaseResult, error) {
	start := uc.clock.Now()

	var result *ReleaseResult
	err := uc.uow.Do(ctx, func(tx ports.Tx) error {
		r, txErr := uc.releaseTx(ctx, tx, reservationID, start, requestID)
		if txErr != nil {
			return txErr
		}
		result = r
		return nil
	})
	if err != nil {
		return nil, err
	}

	if result.Status == ReleaseReleasedNow {
		uc.broadcaster.Publish("reservation.released", result.Reservation)
		uc.broadcaster.Publish("inventory.updated", result.Item)
		uc.logEvent("broadcast.published", start, requestID, reservationID, result.Reservation.ItemID)
	}
	return result, nil
}

// releaseTx is the transactional body (data-model.md §3.2).
func (uc *ReleaseReservation) releaseTx(ctx context.Context, tx ports.Tx, reservationID uuid.UUID, start time.Time, requestID string) (*ReleaseResult, error) {
	res, err := uc.reservations.GetByID(ctx, tx, reservationID)
	if err != nil {
		return nil, err // domain.ErrReservationNotFound -> 404
	}

	// Fast-path short-circuit: if the first read already shows the
	// reservation finalized, there is nothing to lock or move (FR-010).
	if sc := uc.shortCircuit(res, start, requestID); sc != nil {
		return sc, nil
	}

	// Active so far: lock the item to serialize against a concurrent
	// release/reclaim of the same reservation.
	item, err := uc.items.LockForUpdate(ctx, tx, res.ItemID)
	if err != nil {
		return nil, err
	}
	uc.logEvent("lock.acquired", start, requestID, reservationID, res.ItemID)

	// Re-read the reservation UNDER the item lock. The first GetByID ran
	// before we held the lock (READ COMMITTED), so a concurrent release or
	// the reclaim tick could have finalized it in between (Edge Case 2).
	// Re-checking here is what prevents a double stock return / over-release
	// (domain invariant violation); the lock guarantees this view is final.
	res, err = uc.reservations.GetByID(ctx, tx, reservationID)
	if err != nil {
		return nil, err
	}
	if sc := uc.shortCircuit(res, start, requestID); sc != nil {
		return sc, nil
	}

	if err := item.Release(res.Quantity); err != nil {
		return nil, err
	}
	if err := uc.items.UpdateReservedStock(ctx, tx, item.ID, item.ReservedStock); err != nil {
		return nil, err
	}
	uc.logEvent("stock.updated", start, requestID, reservationID, res.ItemID)

	releasedAt := uc.clock.Now()
	if err := uc.reservations.UpdateStatus(ctx, tx, res.ID, string(domain.StatusReleased), &releasedAt); err != nil {
		return nil, err
	}
	uc.logEvent("reservation.released", start, requestID, reservationID, res.ItemID)

	res.Status = domain.StatusReleased
	res.ReleasedAt = &releasedAt
	return &ReleaseResult{
		Status:      ReleaseReleasedNow,
		Reservation: res,
		Item:        item,
		ReleasedAt:  &releasedAt,
	}, nil
}

// shortCircuit returns a no-op ReleaseResult when res is already finalized
// (released or expired), or nil when it is still active and the caller must
// proceed. Called twice: once on the pre-lock read (fast path) and once on
// the post-lock re-read (the authoritative check that closes the race).
func (uc *ReleaseReservation) shortCircuit(res *domain.Reservation, start time.Time, requestID string) *ReleaseResult {
	switch res.Status {
	case domain.StatusReleased:
		uc.logShortCircuit(start, requestID, res, "released")
		return &ReleaseResult{Status: ReleaseAlreadyReleased, Reservation: res, ReleasedAt: res.ReleasedAt}
	case domain.StatusExpired:
		uc.logShortCircuit(start, requestID, res, "expired")
		return &ReleaseResult{Status: ReleaseAlreadyExpired, Reservation: res}
	default:
		return nil
	}
}

// logEvent emits one structured line with the FR-021 / research.md R-10
// attribute envelope shared by the release events.
func (uc *ReleaseReservation) logEvent(msg string, start time.Time, requestID string, reservationID, itemID uuid.UUID) {
	uc.logger.Info(msg,
		"request_id", requestID,
		"reservation_id", reservationID,
		"item_id", itemID,
		"duration_ms", uc.clock.Now().Sub(start).Milliseconds(),
	)
}

// logShortCircuit records a no-op release with the prior status, so the
// idempotent-replay path is observable (FR-021).
func (uc *ReleaseReservation) logShortCircuit(start time.Time, requestID string, res *domain.Reservation, priorStatus string) {
	uc.logger.Info("release.short_circuit",
		"request_id", requestID,
		"reservation_id", res.ID,
		"item_id", res.ItemID,
		"prior_status", priorStatus,
		"duration_ms", uc.clock.Now().Sub(start).Milliseconds(),
	)
}
