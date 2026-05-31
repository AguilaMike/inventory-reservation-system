package testutil_test

import (
	"context"
	"testing"
	"time"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/testutil"
)

// TestStartPostgres exercises the full happy path of the helper:
// container starts, migrations apply, the 6 seed items are reachable
// from the returned pool, TruncateAll resets state without breaking
// migrations. Catches regressions in any of testcontainers, goose,
// pgx, or the seed itself.
//
// This is the only test in the testutil package; integration tests
// for the actual repositories/use cases live in T042+ and consume
// this helper.
func TestStartPostgres(t *testing.T) {
	pool := testutil.StartPostgres(t)

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// Seed is intact.
	var seedCount int
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM items").Scan(&seedCount); err != nil {
		t.Fatalf("count items: %v", err)
	}
	if seedCount != 6 {
		t.Fatalf("seed items: got %d, want 6", seedCount)
	}

	// Migration 0002 applied — reservation_code column exists.
	var hasCol bool
	const colCheck = `SELECT EXISTS (
		SELECT 1 FROM information_schema.columns
		WHERE table_name = 'reservations' AND column_name = 'reservation_code'
	)`
	if err := pool.QueryRow(ctx, colCheck).Scan(&hasCol); err != nil {
		t.Fatalf("column check: %v", err)
	}
	if !hasCol {
		t.Fatal("reservation_code column missing — 0002 did not apply")
	}

	// TruncateAll wipes and re-seeds.
	testutil.TruncateAll(t, pool)
	if err := pool.QueryRow(ctx, "SELECT count(*) FROM items").Scan(&seedCount); err != nil {
		t.Fatalf("count items after truncate: %v", err)
	}
	if seedCount != 6 {
		t.Fatalf("re-seed: got %d, want 6", seedCount)
	}
}
