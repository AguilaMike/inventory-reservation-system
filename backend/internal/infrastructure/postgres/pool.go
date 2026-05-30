// Package postgres provides the PostgreSQL adapters of the Reservation
// System: the pgxpool factory (this file), the UnitOfWork (T017), and
// the three repository implementations (T030..T032).
package postgres

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolConfig captures the environment-driven knobs that govern the
// pgxpool.Pool returned by New. It is exposed so callers can construct
// the config explicitly (useful in integration tests) instead of going
// through the env path.
type PoolConfig struct {
	// DatabaseURL is required. The expected format is the standard pgx
	// connection URL: postgres://user:pass@host:port/dbname?sslmode=...
	DatabaseURL string

	// MaxConns is the upper bound of the pool. Defaults to 25.
	MaxConns int32

	// MinConns is the warm-connection floor. Defaults to 2.
	MinConns int32

	// MaxConnLifetime recycles connections after this duration to avoid
	// stale TLS sessions and to surface upstream restarts. Defaults to 30m.
	MaxConnLifetime time.Duration
}

const (
	envDatabaseURL     = "DATABASE_URL"
	envMaxConns        = "DB_MAX_CONNS"
	envMinConns        = "DB_MIN_CONNS"
	envMaxConnLifetime = "DB_MAX_CONN_LIFETIME"

	defaultMaxConns        = 25
	defaultMinConns        = 2
	defaultMaxConnLifetime = 30 * time.Minute
)

// New reads the pool configuration from the process environment (see
// docs/data-access-strategy.md §9) and returns a connected
// *pgxpool.Pool. A successful return means the pool reached the
// database — New calls Ping before returning so a misconfigured
// DATABASE_URL or an unreachable host fails fast at startup rather
// than on the first business query.
//
// The pool is not a singleton. The composition root (cmd/api/main.go,
// T023) injects it into use-case constructors; tests inject a
// testcontainers-backed pool via internal/testutil (T022).
func New(ctx context.Context) (*pgxpool.Pool, error) {
	cfg, err := loadConfig()
	if err != nil {
		return nil, err
	}
	return NewWithConfig(ctx, cfg)
}

// NewWithConfig builds a pool from an explicit PoolConfig, skipping the
// environment lookup. Used by integration tests that want to point at
// a testcontainers Postgres without touching the process env.
func NewWithConfig(ctx context.Context, cfg PoolConfig) (*pgxpool.Pool, error) {
	if cfg.DatabaseURL == "" {
		return nil, errors.New("postgres: DatabaseURL is required")
	}
	if cfg.MaxConns < cfg.MinConns {
		return nil, fmt.Errorf(
			"postgres: invalid pool config (MaxConns=%d < MinConns=%d)",
			cfg.MaxConns, cfg.MinConns,
		)
	}

	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("postgres: parse DATABASE_URL: %w", err)
	}
	poolCfg.MaxConns = cfg.MaxConns
	poolCfg.MinConns = cfg.MinConns
	poolCfg.MaxConnLifetime = cfg.MaxConnLifetime

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("postgres: create pool: %w", err)
	}

	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: ping: %w", err)
	}
	return pool, nil
}

func loadConfig() (PoolConfig, error) {
	url := os.Getenv(envDatabaseURL)
	if url == "" {
		return PoolConfig{}, fmt.Errorf("postgres: %s is required", envDatabaseURL)
	}
	maxConns, err := parseInt32Env(envMaxConns, defaultMaxConns)
	if err != nil {
		return PoolConfig{}, err
	}
	minConns, err := parseInt32Env(envMinConns, defaultMinConns)
	if err != nil {
		return PoolConfig{}, err
	}
	maxLifetime, err := parseDurationEnv(envMaxConnLifetime, defaultMaxConnLifetime)
	if err != nil {
		return PoolConfig{}, err
	}
	return PoolConfig{
		DatabaseURL:     url,
		MaxConns:        maxConns,
		MinConns:        minConns,
		MaxConnLifetime: maxLifetime,
	}, nil
}

func parseInt32Env(key string, fallback int32) (int32, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	n, err := strconv.ParseInt(raw, 10, 32)
	if err != nil {
		return 0, fmt.Errorf("postgres: %s=%q is not a valid int32: %w", key, raw, err)
	}
	if n < 0 {
		return 0, fmt.Errorf("postgres: %s=%d must be >= 0", key, n)
	}
	return int32(n), nil
}

func parseDurationEnv(key string, fallback time.Duration) (time.Duration, error) {
	raw := os.Getenv(key)
	if raw == "" {
		return fallback, nil
	}
	d, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("postgres: %s=%q is not a valid duration: %w", key, raw, err)
	}
	if d <= 0 {
		return 0, fmt.Errorf("postgres: %s=%s must be > 0", key, d)
	}
	return d, nil
}
