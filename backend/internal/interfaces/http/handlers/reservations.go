package handlers

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	nethttp "net/http"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/dto"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
)

// maxReservationBody caps the request body read so a malicious or buggy
// client cannot stream an unbounded payload into memory before the hash is
// computed. A reservation request is a tiny JSON object; 4 KiB is generous.
const maxReservationBody = 4 << 10

// ReserveExecutor is the slice of usecases.ReserveItem this handler needs
// (accept-interfaces): the use case satisfies it without importing this
// package, and tests inject a fake.
type ReserveExecutor interface {
	Execute(ctx context.Context, cmd usecases.ReserveCommand) (*usecases.ReserveResult, error)
}

// CreateReservation returns the POST /reservations handler (data-model.md
// §3.1). It reads the validated Idempotency-Key from context (middleware
// T038), reads and hashes the raw body, parses the request, and delegates
// to the use case. Both the fresh 201 and the idempotent replay carry
// Status + Body in the ReserveResult, so a single write path serves both
// (the replay's status is whatever the original outcome was). Every error
// flows through the shared mapper bridge.
func CreateReservation(uc ReserveExecutor, logger *slog.Logger) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		key, err := middleware.IdempotencyKeyFromContext(r.Context())
		if err != nil {
			writeError(w, r, logger, err)
			return
		}

		body, err := io.ReadAll(io.LimitReader(r.Body, maxReservationBody))
		if err != nil {
			writeError(w, r, logger, domain.ErrInvalidPayload)
			return
		}

		var req dto.CreateReservationRequest
		if err := json.Unmarshal(body, &req); err != nil {
			writeError(w, r, logger, domain.ErrInvalidPayload)
			return
		}

		result, err := uc.Execute(r.Context(), usecases.ReserveCommand{
			ItemID:         req.ItemID,
			Quantity:       req.Quantity,
			IdempotencyKey: key,
			RequestHash:    domain.CanonicalSHA256(body),
			RequestID:      middleware.RequestIDFromContext(r.Context()),
		})
		if err != nil {
			writeError(w, r, logger, err)
			return
		}

		// Both fresh (201) and replay write the stored status + body
		// verbatim. The body is already-serialized JSON from the use case.
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(result.Status)
		_, _ = w.Write(result.Body)
	}
}

// ReleaseExecutor is the slice of usecases.ReleaseReservation this handler
// needs (accept-interfaces). The use case satisfies it; tests inject a fake.
type ReleaseExecutor interface {
	Execute(ctx context.Context, reservationID uuid.UUID, requestID string) (*usecases.ReleaseResult, error)
}

// ReleaseReservation returns the DELETE /reservations/{id} handler
// (data-model.md §3.2). It parses the path UUID, delegates to the use case,
// and maps the three release outcomes to 200 with a ReleaseResponse body
// (released / already_released / already_expired, all no-error per FR-010).
// A malformed UUID can never match a real reservation, so it maps to the
// same 404 as a missing one (the bearer-credential model, FR-019).
func ReleaseReservation(uc ReleaseExecutor, logger *slog.Logger) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "id"))
		if err != nil {
			writeError(w, r, logger, domain.ErrReservationNotFound)
			return
		}

		result, err := uc.Execute(r.Context(), id, middleware.RequestIDFromContext(r.Context()))
		if err != nil {
			writeError(w, r, logger, err) // ErrReservationNotFound -> 404
			return
		}

		resp := dto.ReleaseResponse{
			ID:         result.Reservation.ID,
			ItemID:     result.Reservation.ItemID,
			Status:     string(result.Status),
			ReleasedAt: result.ReleasedAt,
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusOK)
		_ = json.NewEncoder(w).Encode(resp)
	}
}
