package postgres

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
)

// UnitOfWork is the PostgreSQL adapter for ports.UnitOfWork. Each Do
// call opens a pgx.Tx with READ COMMITTED isolation per research.md
// R-05 — FOR UPDATE already serializes at row level, so Serializable
// would add retry overhead without extra safety for this workload.
//
// The companion repositories (T030 ItemRepository, T031
// ReservationRepository, T032 IdempotencyRepository) live in this
// same package and call toPgxTx below to extract the underlying
// pgx.Tx from the opaque ports.Tx that Do hands their callback.
type UnitOfWork struct {
	pool *pgxpool.Pool
}

// NewUnitOfWork wires the adapter to a *pgxpool.Pool (the value
// returned by postgres.New / NewWithConfig in T010).
func NewUnitOfWork(pool *pgxpool.Pool) *UnitOfWork {
	return &UnitOfWork{pool: pool}
}

// Do runs fn in a single transaction.
//
// Lifecycle:
//   - BeginTx with READ COMMITTED.
//   - defer Rollback registered unconditionally. If Commit succeeds
//     first, pgx documents Rollback as a no-op; if fn panics or
//     returns an error early, Rollback runs as the fail-safe.
//   - If fn returns nil, Commit runs. A commit failure is wrapped
//     with a `postgres: commit tx:` prefix.
//   - Domain errors returned by fn are passed through verbatim so
//     callers can errors.Is(err, domain.ErrXxx) without losing
//     the chain.
//
// The Tx passed to fn is the underlying pgx.Tx, wrapped as the
// opaque ports.Tx alias. Repositories use toPgxTx to recover it.
func (u *UnitOfWork) Do(ctx context.Context, fn func(tx ports.Tx) error) error {
	pgTx, err := u.pool.BeginTx(ctx, pgx.TxOptions{
		IsoLevel: pgx.ReadCommitted,
	})
	if err != nil {
		return fmt.Errorf("postgres: begin tx: %w", err)
	}
	defer func() { _ = pgTx.Rollback(ctx) }()

	if err := fn(pgTx); err != nil {
		return err
	}
	if err := pgTx.Commit(ctx); err != nil {
		return fmt.Errorf("postgres: commit tx: %w", err)
	}
	return nil
}

// toPgxTx extracts the underlying pgx.Tx from a ports.Tx. Package-
// private: only the repositories in this package call it; external
// packages cannot reach inside the opaque handle. Returns an error
// only when a ports.Tx of a foreign concrete type is passed in (a
// programming bug at the composition root).
func toPgxTx(tx ports.Tx) (pgx.Tx, error) {
	pgTx, ok := tx.(pgx.Tx)
	if !ok {
		return nil, fmt.Errorf("postgres: ports.Tx is not pgx.Tx (got %T)", tx)
	}
	return pgTx, nil
}
