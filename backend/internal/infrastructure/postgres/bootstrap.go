package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // database/sql driver registration for goose
	"github.com/pressly/goose/v3"
)

// FindRepoPath walks up from os.Getwd() looking for an ancestor that
// contains the joined path. Returns the absolute path on success.
//
// Used by cmd/api/main.go (T023) to locate db/migrations and
// db/seed.sql regardless of where the binary is invoked from, and by
// internal/testutil/postgres.go which had its own private walker
// before this refactor.
func FindRepoPath(parts ...string) (string, error) {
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

// ApplyMigrations runs `goose up` against the database backing pool.
// dir is the goose migrations directory (typically the value returned
// by FindRepoPath("db", "migrations")). logger receives one INFO line
// reporting how many ms goose took.
//
// Goose needs a *sql.DB, so this opens one against the same DSN as
// pool via the pgx/v5/stdlib driver (registered by the blank import
// at the top), runs migrations, and closes the sql.DB. The pool
// stays untouched.
func ApplyMigrations(ctx context.Context, pool *pgxpool.Pool, dir string, logger *slog.Logger) error {
	dsn := pool.Config().ConnString()
	db, err := sql.Open("pgx", dsn)
	if err != nil {
		return fmt.Errorf("postgres: open db for migrations: %w", err)
	}
	defer func() { _ = db.Close() }()

	if err := goose.SetDialect("postgres"); err != nil {
		return fmt.Errorf("postgres: goose set dialect: %w", err)
	}

	start := time.Now()
	if err := goose.UpContext(ctx, db, dir); err != nil {
		return fmt.Errorf("postgres: goose up: %w", err)
	}
	logger.Info("postgres.migrations.applied",
		"dir", dir,
		"duration_ms", time.Since(start).Milliseconds(),
	)
	return nil
}

// ApplySeed reads the SQL file at seedPath and executes it via pool.
// The expected file is db/seed.sql (six demo items, ON CONFLICT
// DO NOTHING) — the SAME file consumed by testutil so production and
// tests share a single source of truth (see commit 3396826 and
// memory feedback_no_sql_in_go_const).
//
// Idempotent by virtue of ON CONFLICT, so calling at every startup is
// safe — re-applying an already-populated database is a no-op.
func ApplySeed(ctx context.Context, pool *pgxpool.Pool, seedPath string, logger *slog.Logger) error {
	// gosec G304 false positive: seedPath is computed by the caller
	// from FindRepoPath with hardcoded components ("db", "seed.sql"),
	// never user input.
	sqlBytes, err := os.ReadFile(seedPath) // #nosec G304
	if err != nil {
		return fmt.Errorf("postgres: read seed: %w", err)
	}

	start := time.Now()
	tag, err := pool.Exec(ctx, string(sqlBytes))
	if err != nil {
		return fmt.Errorf("postgres: exec seed: %w", err)
	}
	logger.Info("postgres.seed.applied",
		"path", seedPath,
		"rows_affected", tag.RowsAffected(),
		"duration_ms", time.Since(start).Milliseconds(),
	)
	return nil
}
