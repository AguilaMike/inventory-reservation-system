package handlers

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	nethttp "net/http"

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
