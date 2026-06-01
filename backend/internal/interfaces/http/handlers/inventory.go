package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
	nethttp "net/http"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
	httpiface "github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/dto"
)

// InventoryLister is the slice of usecases.ListInventory this handler
// needs. Declaring the dependency as a local interface (accept-interfaces,
// return-structs) keeps the handler decoupled from the concrete use case
// and trivially fakeable in tests; usecases.ListInventory satisfies it
// without importing this package.
type InventoryLister interface {
	Execute(ctx context.Context) ([]*domain.Item, error)
}

// ListInventory returns the GET /items handler. It calls the inventory
// use case, maps the domain items to the wire DTO (lazy-expired stock is
// already computed by the repository, data-model.md §3.4), and writes the
// 200 snapshot. Any error flows through the shared WriteError mapper so
// the wire format stays in lockstep with the OpenAPI contract.
func ListInventory(uc InventoryLister, logger *slog.Logger) nethttp.HandlerFunc {
	return func(w nethttp.ResponseWriter, r *nethttp.Request) {
		items, err := uc.Execute(r.Context())
		if err != nil {
			httpiface.WriteError(w, r, logger, err)
			return
		}

		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(nethttp.StatusOK)
		_ = json.NewEncoder(w).Encode(dto.NewListItemsResponse(items))
	}
}
