package usecases

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// ReclaimResult is what ReclaimExpired.Execute returns: the items whose
// stock was returned and the reservations that flipped to expired. The
// caller (the 5 s ticker, T036) uses it only to log a one-line summary
// per tick; the broadcasts already happened inside Execute (option A —
// same pattern as ReserveItem so all "mutate stock then announce" logic
// lives in one place).
type ReclaimResult struct {
	AffectedItems       []*domain.Item
	ExpiredReservations []*domain.Reservation
}

// ReclaimExpired is the use case behind the 5 s server tick (data-model.md
// §3.3). It finds active reservations past their 60 s deadline, returns
// their held stock to the pool, and flips them to expired — all in one
// UnitOfWork transaction. The row lock on each item serializes this
// against a concurrent manual Release of the same reservation (spec.md
// Edge Case 2): whichever transaction commits first wins, the other sees
// the already-changed state.
type ReclaimExpired struct {
	uow          ports.UnitOfWork
	items        ports.ItemRepository
	reservations ports.ReservationRepository
	broadcaster  ports.Broadcaster
	logger       *slog.Logger
}

// NewReclaimExpired wires the ports and the structured logger. No Clock
// is injected: the expiry comparison is done in SQL (expires_at <= NOW())
// so the database clock is the single source of truth for "expired".
func NewReclaimExpired(
	uow ports.UnitOfWork,
	items ports.ItemRepository,
	reservations ports.ReservationRepository,
	broadcaster ports.Broadcaster,
	logger *slog.Logger,
) *ReclaimExpired {
	return &ReclaimExpired{
		uow:          uow,
		items:        items,
		reservations: reservations,
		broadcaster:  broadcaster,
		logger:       logger,
	}
}

// Execute reclaims every expired reservation in one transaction, then
// broadcasts AFTER commit: inventory.updated per affected item and
// reservation.expired per expired reservation. Broadcasting before commit
// would expose stock that might roll back (data-model.md §3.3).
//
// An empty expired set is the common case (the tick fires every 5 s); it
// commits an empty transaction and returns a zero-value result with no
// broadcasts.
func (uc *ReclaimExpired) Execute(ctx context.Context) (*ReclaimResult, error) {
	var result ReclaimResult
	err := uc.uow.Do(ctx, func(tx ports.Tx) error {
		r, txErr := uc.reclaimTx(ctx, tx)
		if txErr != nil {
			return txErr
		}
		result = r
		return nil
	})
	if err != nil {
		return nil, err
	}

	for _, item := range result.AffectedItems {
		uc.broadcaster.Publish("inventory.updated", item)
	}
	for _, res := range result.ExpiredReservations {
		uc.broadcaster.Publish("reservation.expired", res)
		uc.logger.Info("reservation.expired",
			"reservation_id", res.ID,
			"item_id", res.ItemID,
			"quantity", res.Quantity,
		)
	}
	return &result, nil
}

// reclaimTx is the transactional body (data-model.md §3.3). When one item
// owns several expired reservations, each iteration re-locks it: inside
// the transaction LockForUpdate reads back the reserved_stock this loop
// just wrote (read-your-own-writes), so successive Releases accumulate
// without any in-memory carry. The affected map deduplicates by item ID
// so the post-commit inventory.updated fires once per item.
func (uc *ReclaimExpired) reclaimTx(ctx context.Context, tx ports.Tx) (ReclaimResult, error) {
	expired, err := uc.reservations.ListExpired(ctx, tx)
	if err != nil {
		return ReclaimResult{}, err
	}

	affected := make(map[uuid.UUID]*domain.Item)
	expiredReservations := make([]*domain.Reservation, 0, len(expired))
	for _, res := range expired {
		item, err := uc.items.LockForUpdate(ctx, tx, res.ItemID)
		if err != nil {
			return ReclaimResult{}, err
		}
		uc.logEvent("lock.acquired", res)

		// Re-read the reservation under the item lock. ListExpired ran
		// before we held the lock, so a concurrent manual Release could
		// have flipped this reservation to released (and returned its
		// stock) in between (spec.md Edge Case 2). If it is no longer
		// active, skip it — releasing again would over-release and trip
		// ErrInvariantViolation. This mirrors the short-circuit in
		// ReleaseReservation.
		current, err := uc.reservations.GetByID(ctx, tx, res.ID)
		if err != nil {
			return ReclaimResult{}, err
		}
		if current.Status != domain.StatusActive {
			continue
		}

		if err := item.Release(res.Quantity); err != nil {
			return ReclaimResult{}, err
		}
		if err := uc.items.UpdateReservedStock(ctx, tx, item.ID, item.ReservedStock); err != nil {
			return ReclaimResult{}, err
		}
		uc.logEvent("stock.updated", res)

		if err := uc.reservations.UpdateStatus(ctx, tx, res.ID, string(domain.StatusExpired), nil); err != nil {
			return ReclaimResult{}, err
		}
		affected[item.ID] = item
		expiredReservations = append(expiredReservations, res)
	}

	items := make([]*domain.Item, 0, len(affected))
	for _, item := range affected {
		items = append(items, item)
	}
	// ExpiredReservations carries only the rows this call actually expired
	// (skipped ones were already finalized by a concurrent Release), so the
	// post-commit reservation.expired broadcasts match reality.
	return ReclaimResult{AffectedItems: items, ExpiredReservations: expiredReservations}, nil
}

// logEvent emits one structured line with the FR-021 / research.md R-10
// attribute envelope shared by the reclaim events.
func (uc *ReclaimExpired) logEvent(msg string, res *domain.Reservation) {
	uc.logger.Info(msg,
		"reservation_id", res.ID,
		"item_id", res.ItemID,
		"quantity", res.Quantity,
		"at", time.Now().UTC(),
	)
}
