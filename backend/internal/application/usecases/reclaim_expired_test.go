package usecases_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/testutil"
)

// capturingBroadcaster records every published event so the test can
// assert on the post-commit fanout. Safe for concurrent Publish calls
// (the reclaim loop publishes sequentially, but the mutex keeps the race
// detector quiet and the helper reusable).
type capturingBroadcaster struct {
	mu     sync.Mutex
	events []publishedEvent
}

type publishedEvent struct {
	eventType string
	payload   any
}

func (b *capturingBroadcaster) Publish(eventType string, payload any) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.events = append(b.events, publishedEvent{eventType, payload})
}

func (b *capturingBroadcaster) byType(eventType string) []publishedEvent {
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []publishedEvent
	for _, e := range b.events {
		if e.eventType == eventType {
			out = append(out, e)
		}
	}
	return out
}

// TestReclaimExpired is the T047 integration test for the 5 s reclaim
// flow (data-model.md §3.3). An active reservation already past its
// deadline must flip to expired, its held stock must return to the item,
// and the fake broadcaster must capture one inventory.updated for the
// item plus one reservation.expired for the reservation.
func TestReclaimExpired(t *testing.T) {
	pool := testutil.StartPostgres(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	const itemID = "33333333-3333-4333-8333-333333333333" // Acoustic Guitar, total 5

	// Simulate the pre-reclaim state: persisted reserved_stock = 2 and an
	// active reservation whose expires_at is already in the past.
	past := time.Now().UTC().Add(-90 * time.Second)
	resID := uuid.New()
	_, err := pool.Exec(ctx, "UPDATE items SET reserved_stock = 2 WHERE id = $1", itemID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx,
		`INSERT INTO reservations (id, item_id, quantity, status, expires_at, created_at)
		 VALUES ($1, $2, 2, 'active', $3, $4)`,
		resID, itemID, past, past.Add(-60*time.Second))
	require.NoError(t, err)

	bc := &capturingBroadcaster{}
	uc := usecases.NewReclaimExpired(
		postgres.NewUnitOfWork(pool),
		postgres.NewItemRepository(pool),
		postgres.NewReservationRepository(),
		bc,
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)

	result, err := uc.Execute(ctx)
	require.NoError(t, err)
	require.Len(t, result.AffectedItems, 1)
	require.Len(t, result.ExpiredReservations, 1)

	// Reservation flipped to expired.
	var status string
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT status FROM reservations WHERE id = $1", resID).Scan(&status))
	require.Equal(t, "expired", status)

	// Held stock returned to the item (persisted column back to 0).
	var reserved int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT reserved_stock FROM items WHERE id = $1", itemID).Scan(&reserved))
	require.Equal(t, 0, reserved, "expired reservation's stock must be reclaimed")

	// Fanout: one inventory.updated for the item, one reservation.expired.
	invEvents := bc.byType("inventory.updated")
	require.Len(t, invEvents, 1)
	updatedItem, ok := invEvents[0].payload.(*domain.Item)
	require.True(t, ok, "inventory.updated payload must be *domain.Item")
	require.Equal(t, 0, updatedItem.ReservedStock)

	expEvents := bc.byType("reservation.expired")
	require.Len(t, expEvents, 1)
	expiredRes, ok := expEvents[0].payload.(*domain.Reservation)
	require.True(t, ok, "reservation.expired payload must be *domain.Reservation")
	require.Equal(t, resID, expiredRes.ID)
}
