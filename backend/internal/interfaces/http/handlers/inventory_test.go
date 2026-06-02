package handlers_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/handlers"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/testutil"
)

// itemDTO mirrors the GET /items element for decoding the response.
type itemDTO struct {
	ID             uuid.UUID `json:"id"`
	Name           string    `json:"name"`
	TotalStock     int       `json:"total_stock"`
	ReservedStock  int       `json:"reserved_stock"`
	AvailableStock int       `json:"available_stock"`
	OutOfStock     bool      `json:"out_of_stock"`
}

type listItemsResponse struct {
	Items []itemDTO `json:"items"`
}

// getItems mounts the real GET /items handler over pool and returns the
// decoded response, exercising ListInventory + ItemRepository end to end.
func getItems(t *testing.T, pool *pgxpool.Pool) listItemsResponse {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	uc := usecases.NewListInventory(postgres.NewItemRepository(pool))
	h := handlers.ListInventory(uc, logger)

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/items", nil))
	require.Equal(t, 200, rec.Code, "body=%s", rec.Body.String())

	var resp listItemsResponse
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &resp))
	return resp
}

func byName(items []itemDTO, name string) (itemDTO, bool) {
	for _, it := range items {
		if it.Name == name {
			return it, true
		}
	}
	return itemDTO{}, false
}

func TestListInventory_Baseline(t *testing.T) {
	pool := testutil.StartPostgres(t)
	resp := getItems(t, pool)

	require.Len(t, resp.Items, 6, "the seed has six items")

	// Derived fields on the seeded baseline (no reservations yet).
	guitar, ok := byName(resp.Items, "Acoustic Guitar")
	require.True(t, ok)
	require.Equal(t, 5, guitar.TotalStock)
	require.Equal(t, 0, guitar.ReservedStock)
	require.Equal(t, 5, guitar.AvailableStock)
	require.False(t, guitar.OutOfStock)

	// Running Shoes is seeded at zero -> out of stock from first load.
	shoes, ok := byName(resp.Items, "Running Shoes")
	require.True(t, ok)
	require.Equal(t, 0, shoes.TotalStock)
	require.Equal(t, 0, shoes.AvailableStock)
	require.True(t, shoes.OutOfStock)

	// Items are returned ordered by name (the List query's ORDER BY).
	require.Equal(t, "Acoustic Guitar", resp.Items[0].Name)
}

// TestListInventory_LazyFilter is the FR-012 case: a reservation that is
// still status='active' but already past expires_at must NOT count against
// available stock on a read, even before the 5 s reclaim tick runs. The
// lazy-filter SQL (data-model.md §3.4) excludes it via expires_at > NOW().
func TestListInventory_LazyFilter(t *testing.T) {
	pool := testutil.StartPostgres(t)

	const guitarID = "33333333-3333-4333-8333-333333333333" // Acoustic Guitar, total 5
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	// Insert an active reservation that already expired, and bump the
	// persisted reserved_stock to simulate the pre-reclaim state.
	past := time.Now().UTC().Add(-90 * time.Second)
	_, err := pool.Exec(ctx, "UPDATE items SET reserved_stock = 2 WHERE id = $1", guitarID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx,
		`INSERT INTO reservations (id, item_id, quantity, status, expires_at, created_at)
		 VALUES ($1, $2, 2, 'active', $3, $4)`,
		uuid.New(), guitarID, past, past.Add(-60*time.Second))
	require.NoError(t, err)

	resp := getItems(t, pool)
	guitar, ok := byName(resp.Items, "Acoustic Guitar")
	require.True(t, ok)

	// Lazy filter excludes the expired-but-active reservation: the read
	// reports the stock as fully available even though the persisted
	// reserved_stock column still says 2 and no tick has run.
	require.Equal(t, 0, guitar.ReservedStock, "expired reservation must not count on read")
	require.Equal(t, 5, guitar.AvailableStock)
	require.False(t, guitar.OutOfStock)

	// Sanity: the persisted column was NOT touched by the read.
	var persisted int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT reserved_stock FROM items WHERE id = $1", guitarID).Scan(&persisted))
	require.Equal(t, 2, persisted, "List must not mutate the persisted column")
}
