// Package usecases holds the application layer: each type orchestrates
// domain entities and ports (repositories, UnitOfWork, Clock, Broadcaster)
// to fulfill one business operation. Per Onion architecture the use cases
// depend only on the domain and the ports — never on interfaces/http or
// any concrete adapter.
package usecases

import (
	"context"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// ListInventory is the read-only use case behind GET /items. It returns
// the inventory snapshot with lazy-expired stock (data-model.md §3.4);
// the HTTP handler (T039) maps the returned domain entities to the
// JSON DTO. Returning domain.Item (not a DTO) keeps the dependency arrow
// pointing inward: application must not import interfaces/http.
type ListInventory struct {
	items ports.ItemRepository
}

// NewListInventory injects the item repository port.
func NewListInventory(items ports.ItemRepository) *ListInventory {
	return &ListInventory{items: items}
}

// Execute reads the inventory outside any transaction. The repository's
// List query computes reserved_stock via lazy expiration, so the result
// is FR-012-correct without waiting for the 5 s reclaim tick. The
// derived available_stock / out_of_stock are exposed by the domain
// entity's methods; the handler reads them when building the response.
func (uc *ListInventory) Execute(ctx context.Context) ([]*domain.Item, error) {
	return uc.items.List(ctx)
}
