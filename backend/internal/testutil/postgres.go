// Package testutil holds test-only helpers shared across integration
// tests. The only consumer of this package is *_test.go files; it is
// intentionally outside the user-facing `internal/` layers so it can
// be imported from any test in the module.
//
// StartPostgres spins up a postgres:16-alpine container via
// testcontainers-go, applies db/migrations/ through the goose Go API
// (the same path cmd/api/main.go T023 will embed at startup), applies
// db/seed.sql (the same file T023 will apply, single source of truth
// — no SQL duplicated in Go consts), and returns a connected
// *pgxpool.Pool. The container survives the caller's lifetime; the
// registered t.Cleanup terminates it.
package testutil

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver registration for goose
	"github.com/pressly/goose/v3"
	"github.com/testcontainers/testcontainers-go"
	"github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"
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
// t.Cleanup terminates the container, closes the pool, and is
// idempotent. On any setup failure the helper calls t.Fatalf so the
// test fails immediately with a clear message.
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

	migrationsDir, err := findRepoPath("db", "migrations")
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: locate db/migrations: %v", err)
	}
	if err := applyMigrations(ctx, dsn, migrationsDir); err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: apply migrations: %v", err)
	}

	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		_ = testcontainers.TerminateContainer(ctr)
		t.Fatalf("testutil: build pool: %v", err)
	}

	if err := applySeed(ctx, pool); err != nil {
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
// RESTART IDENTITY CASCADE, then re-applies db/seed.sql so each
// subtest starts from the seeded baseline. Use between subtests that
// share a single container.
//
// The goose_db_version table is intentionally NOT touched so the
// migration tracking survives across cases.
//
// The seed is loaded from disk every call (cheap: one ReadFile of a
// small SQL file). We deliberately avoid an in-memory cache so that
// hand-editing db/seed.sql during a debugging session takes effect
// immediately on the next subtest.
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
	if err := applySeed(ctx, pool); err != nil {
		t.Fatalf("testutil: re-apply seed: %v", err)
	}
}

// findRepoPath walks up from os.Getwd() looking for a path under the
// repo root. `go test` runs from each package's directory, so the
// walker has to span multiple ancestors to reach the root. Returns
// the absolute path on success.
func findRepoPath(parts ...string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	dir := cwd
	for {
		candidate := filepath.Join(append([]string{dir}, parts...)...)
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir { // filesystem root
			return "", fmt.Errorf("no %v found walking up from %s", parts, cwd)
		}
		dir = parent
	}
}

// applyMigrations runs `goose up` against the supplied DSN using the
// pgx/v5/stdlib driver (registered by the blank import at the top).
// This is the same goose Go API cmd/api/main.go (T023) embeds at
// startup, so any migration the app accepts is exercised by every
// integration test.
func applyMigrations(ctx context.Context, dsn, dir string) error {
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("open db for migrations: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("goose set dialect: %w", err)
	}
	if err := goose.UpContext(ctx, db, dir); err != nil {
		return fmt.Errorf("goose up: %w", err)
	}
	return nil
}

// applySeed reads db/seed.sql and executes it via the pool. The seed
// is the single source of truth for the six demo items and uses
// ON CONFLICT (id) DO NOTHING so this call is idempotent — safe to
// run after migrations (initial seed) and after TRUNCATE (re-seed).
//
// Production startup (cmd/api/main.go T023) uses the SAME file.
func applySeed(ctx context.Context, pool *pgxpool.Pool) error {
	seedPath, err := findRepoPath("db", "seed.sql")
	if err != nil {
		return fmt.Errorf("locate db/seed.sql: %w", err)
	}
	// gosec G304 false positive: seedPath is built from hardcoded
	// constants ("db", "seed.sql") via findRepoPath, no user input.
	sqlBytes, err := os.ReadFile(seedPath) // #nosec G304
	if err != nil {
		return fmt.Errorf("read db/seed.sql: %w", err)
	}
	if _, err := pool.Exec(ctx, string(sqlBytes)); err != nil {
		return fmt.Errorf("exec db/seed.sql: %w", err)
	}
	return nil
}
