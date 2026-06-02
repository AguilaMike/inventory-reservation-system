package usecases

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// ReserveCommand is the input to ReserveItem.Execute. The handler (T040)
// parses and validates the HTTP request, computes the canonical hash
// from the raw body, and hands these fields over — the use case never
// touches HTTP types.
type ReserveCommand struct {
	ItemID         uuid.UUID
	Quantity       int
	IdempotencyKey string
	RequestHash    string // domain.CanonicalSHA256 of the raw request body
	RequestID      string // for structured-log correlation only
}

// ReserveResult is what Execute returns. The handler writes Status
// verbatim (201 on a fresh reservation, the stored status on replay) and
// Body as-is, so a retry reproduces the original response with the same
// status and the same JSON data. The replay Body is read back from the
// JSONB column, so its key order / whitespace may differ from the fresh
// body — JSON object order is insignificant (RFC 8259) and the
// reservation id, code, and status are preserved, which is what the
// idempotency guarantee (FR-004 / FR-005) and T045 require. On a fresh
// reservation, Reservation and Item are set for the handler's
// convenience and the post-commit broadcast; on a replay they are nil.
type ReserveResult struct {
	Status      int
	Body        json.RawMessage
	Replayed    bool
	Reservation *domain.Reservation
	Item        *domain.Item
}

// ReservationSerializer renders the success response body for a freshly
// created reservation. It is injected by the composition root (T041) so
// the JSON shape (snake_case matching contracts/openapi.yaml) stays in
// the interfaces layer (T037 DTO) and never leaks into application —
// Onion keeps the dependency arrow pointing inward. The use case calls
// it once inside the transaction and uses the same bytes both for the
// 201 response and for the stored idempotency record; a later replay
// reads that record back from JSONB (same data, possibly re-ordered keys).
type ReservationSerializer func(res *domain.Reservation, item *domain.Item) (json.RawMessage, error)

// ReserveItem is the use case behind POST /reservations — the atomic
// reserve flow of data-model.md §3.1 and the heart of Constitution
// Principle II/III. The whole flow runs in one UnitOfWork transaction so
// the idempotency check, the FOR UPDATE lock, the stock update, the
// reservation insert, and the idempotency Store commit together.
type ReserveItem struct {
	uow          ports.UnitOfWork
	items        ports.ItemRepository
	reservations ports.ReservationRepository
	idempotency  ports.IdempotencyRepository
	clock        ports.Clock
	broadcaster  ports.Broadcaster
	serialize    ReservationSerializer
	logger       *slog.Logger
}

// NewReserveItem wires the ports, the response serializer seam, and the
// structured logger.
func NewReserveItem(
	uow ports.UnitOfWork,
	items ports.ItemRepository,
	reservations ports.ReservationRepository,
	idempotency ports.IdempotencyRepository,
	clock ports.Clock,
	broadcaster ports.Broadcaster,
	serialize ReservationSerializer,
	logger *slog.Logger,
) *ReserveItem {
	return &ReserveItem{
		uow:          uow,
		items:        items,
		reservations: reservations,
		idempotency:  idempotency,
		clock:        clock,
		broadcaster:  broadcaster,
		serialize:    serialize,
		logger:       logger,
	}
}

// Execute runs the reserve transaction and, on a fresh reservation,
// broadcasts inventory.updated AFTER commit (never before — emitting an
// event for state that might roll back would show clients fictional
// stock, data-model.md §3.1).
//
// It retries the transaction once on domain.ErrIdempotencyKeyExists: when
// two requests with the same key race, the loser's Find runs before the
// winner commits, so its Store hits the primary key. On the retry the
// loser's Find sees the committed record and replays — the idempotency
// guarantee (FR-004 / FR-005). One retry is sufficient: the 23505 proves
// the winner has committed, so the second Find cannot miss.
func (uc *ReserveItem) Execute(ctx context.Context, cmd ReserveCommand) (*ReserveResult, error) {
	start := uc.clock.Now()

	result, err := uc.runOnce(ctx, cmd, start)
	if errors.Is(err, domain.ErrIdempotencyKeyExists) {
		uc.logEvent("idempotency.race_retry", start, cmd, nil)
		result, err = uc.runOnce(ctx, cmd, start)
	}
	if err != nil {
		return nil, err
	}

	if !result.Replayed {
		uc.broadcaster.Publish("inventory.updated", result.Item)
		uc.logEvent("broadcast.published", start, cmd, &result.Reservation.ID)
		uc.logEvent("reservation.created", start, cmd, &result.Reservation.ID)
	}
	return result, nil
}

// runOnce executes the reserve transaction a single time. A nil error
// guarantees a non-nil result.
func (uc *ReserveItem) runOnce(ctx context.Context, cmd ReserveCommand, start time.Time) (*ReserveResult, error) {
	var result *ReserveResult
	err := uc.uow.Do(ctx, func(tx ports.Tx) error {
		r, txErr := uc.reserveTx(ctx, tx, cmd, start)
		if txErr != nil {
			return txErr
		}
		result = r
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// reserveTx is the transactional body (data-model.md §3.1). Kept separate
// from Execute so each function stays well under the gocyclo cap and the
// post-commit side effects are clearly outside the transaction.
func (uc *ReserveItem) reserveTx(ctx context.Context, tx ports.Tx, cmd ReserveCommand, start time.Time) (*ReserveResult, error) {
	// 1. Idempotency: replay on identical retry, conflict on key reuse.
	existing, err := uc.idempotency.Find(ctx, tx, cmd.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		if existing.Matches(cmd.RequestHash) {
			uc.logEvent("idempotency.hit", start, cmd, existing.ReservationID)
			return &ReserveResult{
				Status:   existing.ResponseStatus,
				Body:     existing.ResponseBody,
				Replayed: true,
			}, nil
		}
		uc.logEvent("idempotency.conflict", start, cmd, nil)
		return nil, domain.ErrIdempotencyConflict
	}
	uc.logEvent("idempotency.miss", start, cmd, nil)

	// 2. Lock the item row, then enforce the domain invariant.
	item, err := uc.items.LockForUpdate(ctx, tx, cmd.ItemID)
	if err != nil {
		return nil, err
	}
	uc.logEvent("lock.acquired", start, cmd, nil)

	if err := item.Reserve(cmd.Quantity); err != nil {
		// Enrich insufficient_stock with the current available count so
		// the handler can satisfy FR-007 without a second round-trip. The
		// wrapper keeps errors.Is(err, domain.ErrInsufficientStock) true.
		if errors.Is(err, domain.ErrInsufficientStock) {
			return nil, NewServiceError(err).WithAvailableStock(item.AvailableStock())
		}
		return nil, err // ErrInvalidQuantity
	}

	// 3. Persist the reservation (reservation_code filled by Insert) and
	//    the updated stock.
	res, err := domain.NewReservation(cmd.ItemID, cmd.Quantity, uc.clock.Now())
	if err != nil {
		return nil, err
	}
	if err := uc.reservations.Insert(ctx, tx, res); err != nil {
		return nil, err
	}
	if err := uc.items.UpdateReservedStock(ctx, tx, item.ID, item.ReservedStock); err != nil {
		return nil, err
	}
	uc.logEvent("stock.updated", start, cmd, &res.ID)

	// 4. Serialize the response and store it for idempotent replay. The
	//    same bytes become the 201 body; a later retry replays the stored
	//    record (same status and JSON data, JSONB-normalized).
	body, err := uc.serialize(res, item)
	if err != nil {
		return nil, err
	}
	record := &domain.IdempotencyRecord{
		Key:            cmd.IdempotencyKey,
		RequestHash:    cmd.RequestHash,
		ResponseStatus: http.StatusCreated,
		ResponseBody:   body,
		ReservationID:  &res.ID,
	}
	if err := uc.idempotency.Store(ctx, tx, record); err != nil {
		return nil, err
	}

	return &ReserveResult{
		Status:      http.StatusCreated,
		Body:        body,
		Replayed:    false,
		Reservation: res,
		Item:        item,
	}, nil
}

// logEvent emits one structured line with the FR-021 / research.md R-10
// attribute envelope shared by every reserve event. reservationID is
// omitted when not yet known (e.g. idempotency.miss before the insert).
func (uc *ReserveItem) logEvent(msg string, start time.Time, cmd ReserveCommand, reservationID *uuid.UUID) {
	attrs := []any{
		"request_id", cmd.RequestID,
		"idempotency_key", cmd.IdempotencyKey,
		"item_id", cmd.ItemID,
		"quantity", cmd.Quantity,
		"duration_ms", uc.clock.Now().Sub(start).Milliseconds(),
	}
	if reservationID != nil {
		attrs = append(attrs, "reservation_id", *reservationID)
	}
	uc.logger.Info(msg, attrs...)
}
