package handlers

import (
	"errors"
	"log/slog"
	nethttp "net/http"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	httpiface "github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http"
)

// writeError is the handlers' single bridge to the error mapper. It
// inspects err for the homologated usecases.ServiceError and forwards its
// enriched fields (available_stock, field) to WriteErrorWith; a plain
// error goes through WriteError. Centralizing the translation here means
// every handler calls one function and the wire-format mapping stays in
// interfaces/http/errors.go (the OpenAPI source of truth).
func writeError(w nethttp.ResponseWriter, r *nethttp.Request, logger *slog.Logger, err error) {
	var svc *usecases.ServiceError
	if errors.As(err, &svc) {
		httpiface.WriteErrorWith(w, r, logger, err, httpiface.ErrorOptions{
			Field:          svc.Field,
			AvailableStock: svc.AvailableStock,
		})
		return
	}
	httpiface.WriteError(w, r, logger, err)
}
