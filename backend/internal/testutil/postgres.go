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
	"fmt"
	"sync"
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

// One shared container+pool per test process. Each Go test package compiles
// to its own test binary, so this yields ONE postgres container per package
// rather than one per StartPostgres call. That is what keeps
// `go test ./... -race -count=10` (T076, the Constitution II gate) from
// saturating Docker: a per-call container would spin up dozens of containers
// at once and trip "connection refused" during migrations. The container is
// reaped by testcontainers' Ryuk sidecar when the test process exits, so no
// explicit teardown is needed (and must not be per-test — the pool outlives
// every individual test).
var (
	sharedOnce sync.Once
	sharedPool *pgxpool.Pool
	sharedErr  error
)

// StartPostgres returns a *pgxpool.Pool connected to a postgres:16-alpine
// container with all db/migrations/ applied and db/seed.sql executed. The
// container is created once per test process and shared; every call
// truncates and re-seeds (TruncateAll) so each test still starts from the
// pristine six-item baseline — tests stay isolated without paying for a
// fresh container each time.
//
// On any setup failure the helper calls t.Fatalf so the test fails
// immediately with a clear message.
func StartPostgres(t *testing.T) *pgxpool.Pool {
	t.Helper()

	sharedOnce.Do(func() {
		sharedPool, sharedErr = bootstrapSharedContainer()
	})
	if sharedErr != nil {
		t.Fatalf("testutil: start shared postgres: %v", sharedErr)
	}

	// Reset to the seeded baseline so this test is isolated from whatever
	// the previous test in this package left behind.
	TruncateAll(t, sharedPool)
	return sharedPool
}

// bootstrapSharedContainer starts the container, builds the pool, and runs
// migrations + seed via the same code path production uses. It returns an
// error (rather than calling t.Fatalf) so the failure surfaces on whichever
// test first triggered the sync.Once, with the pool left nil.
func bootstrapSharedContainer() (*pgxpool.Pool, error) {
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
		return nil, fmt.Errorf("start postgres container: %w", err)
	}

	dsn, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		return nil, fmt.Errorf("build connection string: %w", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		return nil, fmt.Errorf("build pool: %w", err)
	}

	// Tests run quietly: an ERROR-level logger swallows the migration/seed
	// INFO lines.
	logger := logging.New("ERROR")

	migrationsDir, err := pg.FindRepoPath("db", "migrations")
	if err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		return nil, fmt.Errorf("locate db/migrations: %w", err)
	}
	if err := pg.ApplyMigrations(ctx, pool, migrationsDir, logger); err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	seedPath, err := pg.FindRepoPath("db", "seed.sql")
	if err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		return nil, fmt.Errorf("locate db/seed.sql: %w", err)
	}
	if err := pg.ApplySeed(ctx, pool, seedPath, logger); err != nil {
		pool.Close()
		_ = testcontainers.TerminateContainer(ctr)
		return nil, fmt.Errorf("apply seed: %w", err)
	}

	return pool, nil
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
