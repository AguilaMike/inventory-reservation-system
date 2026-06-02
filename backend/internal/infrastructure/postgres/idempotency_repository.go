package postgres

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// pgUniqueViolation is PostgreSQL's SQLSTATE for a unique/primary-key
// constraint violation (Class 23 — Integrity Constraint Violation).
const pgUniqueViolation = "23505"

var (
	//go:embed queries/idempotency_find.sql
	idempotencyFindSQL string
	//go:embed queries/idempotency_store.sql
	idempotencyStoreSQL string
)

// IdempotencyRepository is the PostgreSQL adapter for
// ports.IdempotencyRepository, the table that anchors Constitution
// Principle III. Both methods run inside the UnitOfWork transaction
// (recovered via toPgxTx); the struct is stateless.
type IdempotencyRepository struct{}

// NewIdempotencyRepository constructs the adapter.
func NewIdempotencyRepository() *IdempotencyRepository {
	return &IdempotencyRepository{}
}

var _ ports.IdempotencyRepository = (*IdempotencyRepository)(nil)

// Find returns the stored record for key, or (nil, nil) when no row
// exists — the happy path of a first-time request (callers branch on the
// pointer, not on a sentinel error). Any other error is propagated.
func (r *IdempotencyRepository) Find(ctx context.Context, tx ports.Tx, key string) (*domain.IdempotencyRecord, error) {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return nil, err
	}

	var rec domain.IdempotencyRecord
	err = pgTx.QueryRow(ctx, idempotencyFindSQL, key).Scan(
		&rec.Key,
		&rec.RequestHash,
		&rec.ResponseStatus,
		&rec.ResponseBody,
		&rec.ReservationID,
		&rec.CreatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("postgres: find idempotency record: %w", err)
	}
	return &rec, nil
}

// Store inserts record inside tx. A duplicate-key error is propagated
// verbatim so the caller can treat it as the concurrent race the FOR
// UPDATE lock already resolved.
func (r *IdempotencyRepository) Store(ctx context.Context, tx ports.Tx, record *domain.IdempotencyRecord) error {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return err
	}

	_, err = pgTx.Exec(ctx, idempotencyStoreSQL,
		record.Key,
		record.RequestHash,
		record.ResponseStatus,
		record.ResponseBody,
		record.ReservationID,
	)
	if err != nil {
		// A primary-key violation here means a concurrent request with
		// the same key committed first (the row-lock race documented on
		// the port). Translate it to the domain sentinel so the use case
		// can retry-and-replay instead of surfacing a 500.
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return domain.ErrIdempotencyKeyExists
		}
		return fmt.Errorf("postgres: store idempotency record: %w", err)
	}
	return nil
}
