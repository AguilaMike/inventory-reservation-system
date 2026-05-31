// Package testutil holds test-only helpers shared across integration
// tests. The only consumer of this package is *_test.go files; it is
// intentionally outside the user-facing `internal/` layers so it can
// be imported from any test in the module.
//
// StartPostgres spins up a postgres:16-alpine container via
// testcontainers-go, then bootstraps it via the SAME code path
// cmd/api/main.go uses at startup (postgres.ApplyMigrations +
// postgres.ApplySeed from infrastructure/postgres/bootstrap.go). One
// source of truth for "how to bring a Postgres up to a usable state"
// — production and tests cannot drift.
package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/logging"
	pg "github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
)

// containerStartupTimeout is the upper bound for the postgres image to
// become ready. The official postgres:16-alpine entrypoint emits the
// "ready to accept connections" log line twice during init (initdb
// finishes, then the real server starts); the WaitStrategy below
// requires the SECOND occurrence so the readiness signal is honest.
const containerStartupTimeout = 60 * time.Second

// StartPostgres returns a *pgxpool.Pool connected to a fresh
// postgres:16-alpine container with all db/migrations/ applied AND
// db/seed.sql executed. The caller (a test, hence the *testing.T)
// reuses the pool across subtests; call TruncateAll to reset state
// between cases.
//
// t.Cleanup terminates the container and closes the pool.
// On any setup failure the helper calls t.Fatalf so the test fails
// immediately with a clear message.
func StartPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), containerStartupTimeout)
	defer cancel()

	const (
		dbName = "reservation"
		dbUser = "reservation"
		dbPass = "reservation"
	)

	ctr, err := postgres.Run(ctx,
		"postgres:16-alpine",
		postgres.WithDatabase(dbName),
		postgres.WithUsername(dbUser),
		postgres.WithPassword(dbPass),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(containerStartupTimeout),
		),
	)
	if err != nil {
		t.Fatalf("testutil: start postgres container: %v", err)
	}

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: build connection string: %v", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: build pool: %v", err)
	}

	// Tests run quietly: silence the bootstrap INFO logs by default
	// (an ERROR-level logger swallows the migration / seed lines).
	// Tests that want to inspect bootstrap behavior can shadow this
	// by constructing their own logger and calling pg.Apply* directly.
	logger := logging.New("ERROR")

	migrationsDir, err := pg.FindRepoPath("db", "migrations")
	if err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: locate db/migrations: %v", err)
	}
	if err := pg.ApplyMigrations(ctx, pool, migrationsDir, logger); err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: apply migrations: %v", err)
	}

	seedPath, err := pg.FindRepoPath("db", "seed.sql")
	if err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: locate db/seed.sql: %v", err)
	}
	if err := pg.ApplySeed(ctx, pool, seedPath, logger); err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: apply seed: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		if err := testcontainers.TerminateContainer(ctr); err != nil {
			t.Logf("testutil: terminate container (non-fatal): %v", err)
		}
	})

	return pool
}

// TruncateAll wipes items, reservations, and idempotency_keys with
// RESTART IDENTITY CASCADE, then re-applies db/seed.sql via
// pg.ApplySeed so each subtest starts from the seeded baseline. Use
// between subtests that share a single container.
//
// The goose_db_version table is intentionally NOT touched so the
// migration tracking survives across cases.
func TruncateAll(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// CASCADE handles the FK on idempotency_keys -> reservations and
	// the FK on reservations -> items in one call. RESTART IDENTITY
	// resets reservation_code back to 1 for deterministic test data.
	if _, err := pool.Exec(ctx,
		`TRUNCATE TABLE idempotency_keys, reservations, items RESTART IDENTITY CASCADE`,
	); err != nil {
		t.Fatalf("testutil: truncate: %v", err)
	}
	seedPath, err := pg.FindRepoPath("db", "seed.sql")
	if err != nil {
		t.Fatalf("testutil: locate db/seed.sql: %v", err)
	}
	if err := pg.ApplySeed(ctx, pool, seedPath, logging.New("ERROR")); err != nil {
		t.Fatalf("testutil: re-apply seed: %v", err)
	}
}
