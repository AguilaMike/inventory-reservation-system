package postgres_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/testutil"
)

// noopBroadcaster drops events; concurrency tests assert on DB state, not
// on fanout.
type noopBroadcaster struct{}

func (noopBroadcaster) Publish(string, any) {}

// serializeReservation is the test stand-in for dto.MarshalReservation:
// the use case only needs SOME serializer; the concurrency assertions are
// about stock invariants, not the body shape.
func serializeReservation(res *domain.Reservation, _ *domain.Item) (json.RawMessage, error) {
	return json.Marshal(map[string]any{
		"id":               res.ID,
		"reservation_code": res.ReservationCode,
	})
}

// newReserveItem builds a ReserveItem wired to the real adapters over pool.
func newReserveItem(pool *pgxpool.Pool) *usecases.ReserveItem {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return usecases.NewReserveItem(
		postgres.NewUnitOfWork(pool),
		postgres.NewItemRepository(pool),
		postgres.NewReservationRepository(),
		postgres.NewIdempotencyRepository(),
		ports.RealClock{},
		noopBroadcaster{},
		serializeReservation,
		logger,
	)
}

// seedSingleItem inserts one item with the given total_stock and returns
// its id. TruncateAll re-seeds the six demo items first, so this test item
// is added on top with a fresh UUID.
func seedSingleItem(t *testing.T, pool *pgxpool.Pool, total int) uuid.UUID {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	id := uuid.New()
	_, err := pool.Exec(ctx,
		"INSERT INTO items (id, name, total_stock, reserved_stock) VALUES ($1, $2, $3, 0)",
		id, "Concurrency Item "+id.String(), total)
	require.NoError(t, err)
	return id
}

// TestReserve_LastUnit_Concurrent is Constitution Principle II concurrency
// test #1: 50 goroutines race for a single unit. The SELECT ... FOR UPDATE
// lock serializes them on the item row, so exactly one wins and the other
// 49 see available == 0 and get ErrInsufficientStock. No oversell; the
// persisted reserved_stock ends at exactly 1.
func TestReserve_LastUnit_Concurrent(t *testing.T) {
	pool := testutil.StartPostgres(t)
	itemID := seedSingleItem(t, pool, 1)
	uc := newReserveItem(pool)

	const goroutines = 50
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		ok     int
		insuff int
		other  []error
	)

	start := make(chan struct{}) // release all goroutines at once
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, err := uc.Execute(ctx, usecases.ReserveCommand{
				ItemID:         itemID,
				Quantity:       1,
				IdempotencyKey: "lastunit-" + strconv.Itoa(n), // distinct key per goroutine
				// Real 64-char hex digest: the idempotency_keys.request_hash
				// CHECK constraint requires length 64. Each goroutine hashes
				// a distinct payload so keys never collide.
				RequestHash: domain.CanonicalSHA256([]byte(`{"n":` + strconv.Itoa(n) + `}`)),
				RequestID:   "req-" + strconv.Itoa(n),
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, domain.ErrInsufficientStock):
				insuff++
			default:
				other = append(other, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	require.Empty(t, other, "unexpected errors: %v", other)
	require.Equal(t, 1, ok, "exactly one goroutine may reserve the single unit")
	require.Equal(t, goroutines-1, insuff, "the rest must get ErrInsufficientStock")

	// The persisted column reflects exactly one held unit — no oversell.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var reserved int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT reserved_stock FROM items WHERE id = $1", itemID).Scan(&reserved))
	require.Equal(t, 1, reserved, "reserved_stock must be exactly 1")

	// Exactly one reservation row exists for the item.
	var count int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT count(*) FROM reservations WHERE item_id = $1", itemID).Scan(&count))
	require.Equal(t, 1, count, "exactly one reservation persisted")
}

// TestReserve_TenSlots_HundredRequests is Constitution Principle II
// concurrency test #2 and the spec's flash-sale scenario: 100 goroutines
// race for 10 units of one item. Exactly 10 succeed, 90 get
// ErrInsufficientStock, the CHECK (reserved_stock <= total_stock) is never
// violated, and the persisted reserved_stock lands at exactly 10.
func TestReserve_TenSlots_HundredRequests(t *testing.T) {
	pool := testutil.StartPostgres(t)
	itemID := seedSingleItem(t, pool, 10)
	uc := newReserveItem(pool)

	const goroutines = 100
	var (
		wg     sync.WaitGroup
		mu     sync.Mutex
		ok     int
		insuff int
		other  []error
	)

	start := make(chan struct{})
	for i := 0; i < goroutines; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			_, err := uc.Execute(ctx, usecases.ReserveCommand{
				ItemID:         itemID,
				Quantity:       1,
				IdempotencyKey: "tenslots-" + strconv.Itoa(n),
				RequestHash:    domain.CanonicalSHA256([]byte(`{"n":` + strconv.Itoa(n) + `}`)),
				RequestID:      "req-" + strconv.Itoa(n),
			})
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				ok++
			case errors.Is(err, domain.ErrInsufficientStock):
				insuff++
			default:
				other = append(other, err)
			}
		}(i)
	}
	close(start)
	wg.Wait()

	require.Empty(t, other, "unexpected errors: %v", other)
	require.Equal(t, 10, ok, "exactly ten goroutines may reserve the ten units")
	require.Equal(t, goroutines-10, insuff, "the other 90 must get ErrInsufficientStock")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	var reserved int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT reserved_stock FROM items WHERE id = $1", itemID).Scan(&reserved))
	require.Equal(t, 10, reserved, "reserved_stock must be exactly 10 — no oversell")

	var count int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT count(*) FROM reservations WHERE item_id = $1", itemID).Scan(&count))
	require.Equal(t, 10, count, "exactly ten reservations persisted")
}

// TestReserve_SameIdempotencyKey_Parallel is Constitution Principle II
// concurrency test #3: two goroutines fire the SAME Idempotency-Key with
// the SAME payload at the same time. One wins and inserts the reservation
// + idempotency record; the other either replays the stored response or
// blocks on the row lock and then replays. Both observers must see the
// SAME reservation UUID and reservation_code, and the stock must decrement
// exactly once (FR-004 / FR-005).
func TestReserve_SameIdempotencyKey_Parallel(t *testing.T) {
	pool := testutil.StartPostgres(t)
	itemID := seedSingleItem(t, pool, 10)
	uc := newReserveItem(pool)

	const key = "shared-idempotency-key"
	hash := domain.CanonicalSHA256([]byte(`{"item_id":"x","quantity":1}`))

	type outcome struct {
		body json.RawMessage
		err  error
	}
	results := make([]outcome, 2)
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func(n int) {
			defer wg.Done()
			<-start
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			res, err := uc.Execute(ctx, usecases.ReserveCommand{
				ItemID:         itemID,
				Quantity:       1,
				IdempotencyKey: key,
				RequestHash:    hash,
				RequestID:      "req-" + strconv.Itoa(n),
			})
			if err != nil {
				results[n] = outcome{err: err}
				return
			}
			results[n] = outcome{body: res.Body}
		}(i)
	}
	close(start)
	wg.Wait()

	// Both calls must succeed (no conflict — same payload).
	require.NoError(t, results[0].err)
	require.NoError(t, results[1].err)

	// Both responses describe the SAME reservation.
	id0, code0 := reservationIDAndCode(t, results[0].body)
	id1, code1 := reservationIDAndCode(t, results[1].body)
	require.Equal(t, id0, id1, "both responses must carry the same reservation UUID")
	require.Equal(t, code0, code1, "both responses must carry the same reservation_code")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Stock decremented exactly once.
	var reserved int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT reserved_stock FROM items WHERE id = $1", itemID).Scan(&reserved))
	require.Equal(t, 1, reserved, "shared key must decrement stock exactly once")

	// Exactly one reservation row exists.
	var count int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT count(*) FROM reservations WHERE item_id = $1", itemID).Scan(&count))
	require.Equal(t, 1, count, "exactly one reservation persisted for the shared key")
}

// reservationIDAndCode extracts the id and reservation_code from a
// serialized reserve response body (serializeReservation's shape).
func reservationIDAndCode(t *testing.T, body json.RawMessage) (string, int64) {
	t.Helper()
	var parsed struct {
		ID              string `json:"id"`
		ReservationCode int64  `json:"reservation_code"`
	}
	require.NoError(t, json.Unmarshal(body, &parsed), "body=%s", string(body))
	require.NotEmpty(t, parsed.ID)
	return parsed.ID, parsed.ReservationCode
}

// TestReserve_DivergentPayload_Conflict covers spec.md Edge Case 3 /
// FR-005: reusing an Idempotency-Key with a DIFFERENT payload (a different
// request_hash) is a conflict, not a replay. The first call succeeds; the
// second returns ErrIdempotencyConflict (mapped to 409), and the stock is
// decremented only once — the conflicting call never reserves.
func TestReserve_DivergentPayload_Conflict(t *testing.T) {
	pool := testutil.StartPostgres(t)
	itemID := seedSingleItem(t, pool, 10)
	uc := newReserveItem(pool)

	const key = "divergent-key"
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// First call: succeeds and stores the idempotency record.
	first, err := uc.Execute(ctx, usecases.ReserveCommand{
		ItemID:         itemID,
		Quantity:       1,
		IdempotencyKey: key,
		RequestHash:    domain.CanonicalSHA256([]byte(`{"quantity":1}`)),
		RequestID:      "req-first",
	})
	require.NoError(t, err)
	require.False(t, first.Replayed)

	// Second call: SAME key, DIFFERENT payload -> conflict.
	_, err = uc.Execute(ctx, usecases.ReserveCommand{
		ItemID:         itemID,
		Quantity:       2,
		IdempotencyKey: key,
		RequestHash:    domain.CanonicalSHA256([]byte(`{"quantity":2}`)),
		RequestID:      "req-second",
	})
	require.ErrorIs(t, err, domain.ErrIdempotencyConflict)

	// Stock moved exactly once (the conflicting call did not reserve).
	var reserved int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT reserved_stock FROM items WHERE id = $1", itemID).Scan(&reserved))
	require.Equal(t, 1, reserved, "conflicting call must not decrement stock")

	var count int
	require.NoError(t, pool.QueryRow(ctx,
		"SELECT count(*) FROM reservations WHERE item_id = $1", itemID).Scan(&count))
	require.Equal(t, 1, count, "only the first call's reservation persists")
}
