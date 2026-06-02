package postgres_test

import (
	"context"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/testutil"
)

// newReleaseReservation builds a ReleaseReservation wired to the real
// adapters over pool (the release counterpart to newReserveItem).
func newReleaseReservation(pool *pgxpool.Pool) *usecases.ReleaseReservation {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return usecases.NewReleaseReservation(
		postgres.NewUnitOfWork(pool),
		postgres.NewItemRepository(pool),
		postgres.NewReservationRepository(),
		ports.RealClock{},
		noopBroadcaster{},
		logger,
	)
}

// seedActiveReservation inserts an item with the held quantity already
// reflected in reserved_stock, plus one active reservation for it, and
// returns the reservation id. This mimics the post-reserve state the
// release flow operates on.
func seedActiveReservation(t *testing.T, pool *pgxpool.Pool, quantity int) uuid.UUID {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	itemID := seedSingleItem(t, pool, quantity)
	if _, err := pool.Exec(ctx,
		"UPDATE items SET reserved_stock = $2 WHERE id = $1", itemID, quantity); err != nil {
		t.Fatalf("seed reserved_stock: %v", err)
	}
	resID := uuid.New()
	now := time.Now().UTC()
	if _, err := pool.Exec(ctx,
		`INSERT INTO reservations (id, item_id, quantity, status, expires_at, created_at)
		 VALUES ($1, $2, $3, 'active', $4, $5)`,
		resID, itemID, quantity, now.Add(60*time.Second), now); err != nil {
		t.Fatalf("seed reservation: %v", err)
	}
	return resID
}

// reservedStockOf returns the persisted reserved_stock for the item that
// owns the given reservation.
func reservedStockOf(t *testing.T, pool *pgxpool.Pool, reservationID uuid.UUID) int {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var reserved int
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT i.reserved_stock FROM items i
		 JOIN reservations r ON r.item_id = i.id
		 WHERE r.id = $1`, reservationID).Scan(&reserved))
	return reserved
}

// TestRelease_TwiceIdempotent is Constitution Principle II concurrency
// test #4 (the fourth and final rubric test). Releasing the same
// reservation twice — sequentially or in parallel — must return the held
// stock exactly once. The item row lock serializes the two releases: the
// first flips active -> released, the second observes `released` and
// short-circuits without touching stock (FR-010, data-model.md §3.2).
func TestRelease_TwiceIdempotent(t *testing.T) {
	t.Run("sequential", func(t *testing.T) {
		pool := testutil.StartPostgres(t)
		resID := seedActiveReservation(t, pool, 3)
		uc := newReleaseReservation(pool)

		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()

		first, err := uc.Execute(ctx, resID, "seq-1")
		require.NoError(t, err)
		require.Equal(t, usecases.ReleaseReleasedNow, first.Status)

		second, err := uc.Execute(ctx, resID, "seq-2")
		require.NoError(t, err)
		require.Equal(t, usecases.ReleaseAlreadyReleased, second.Status)

		require.Equal(t, 0, reservedStockOf(t, pool, resID),
			"stock must be returned exactly once")
	})

	t.Run("parallel", func(t *testing.T) {
		pool := testutil.StartPostgres(t)
		resID := seedActiveReservation(t, pool, 3)
		uc := newReleaseReservation(pool)

		var (
			wg       sync.WaitGroup
			mu       sync.Mutex
			released int
			noop     int
			other    []error
		)
		start := make(chan struct{})
		for i := 0; i < 2; i++ {
			wg.Add(1)
			go func(n int) {
				defer wg.Done()
				<-start
				ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
				defer cancel()
				res, err := uc.Execute(ctx, resID, "par")
				mu.Lock()
				defer mu.Unlock()
				switch {
				case err != nil:
					other = append(other, err)
				case res.Status == usecases.ReleaseReleasedNow:
					released++
				case res.Status == usecases.ReleaseAlreadyReleased:
					noop++
				default:
					other = append(other, nil)
				}
			}(i)
		}
		close(start)
		wg.Wait()

		require.Empty(t, other, "unexpected errors: %v", other)
		require.Equal(t, 1, released, "exactly one release moves stock")
		require.Equal(t, 1, noop, "the other observes already_released")
		require.Equal(t, 0, reservedStockOf(t, pool, resID),
			"stock must be returned exactly once under concurrency")
	})
}
