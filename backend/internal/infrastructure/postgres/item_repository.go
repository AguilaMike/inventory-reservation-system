package postgres

import (
	"context"
	_ "embed"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// SQL lives in adjacent .sql files (embedded at build time) so the
// queries stay syntax-highlightable, lintable, and reviewable as a set
// without hunting through Go string literals. The bytes are baked into
// the binary — no file I/O at runtime.
var (
	//go:embed queries/item_list.sql
	itemListSQL string
	//go:embed queries/item_lock_for_update.sql
	itemLockForUpdateSQL string
	//go:embed queries/item_update_reserved.sql
	itemUpdateReservedSQL string
)

// ItemRepository is the PostgreSQL adapter for ports.ItemRepository.
//
// It holds the pool only for List, the lazy-expiration read that runs
// outside any transaction (data-model.md §3.4). The write-path methods
// (LockForUpdate, UpdateReservedStock) ignore the pool and operate on
// the ports.Tx the UnitOfWork hands them, recovered via toPgxTx.
type ItemRepository struct {
	pool *pgxpool.Pool
}

// NewItemRepository wires the adapter to the connection pool (T010).
func NewItemRepository(pool *pgxpool.Pool) *ItemRepository {
	return &ItemRepository{pool: pool}
}

var _ ports.ItemRepository = (*ItemRepository)(nil)

// List returns the inventory snapshot with reserved_stock computed via
// lazy expiration (data-model.md §3.4). Pool-backed; no transaction.
func (r *ItemRepository) List(ctx context.Context) ([]*domain.Item, error) {
	rows, err := r.pool.Query(ctx, itemListSQL)
	if err != nil {
		return nil, fmt.Errorf("postgres: list items: %w", err)
	}
	defer rows.Close()

	var items []*domain.Item
	for rows.Next() {
		var it domain.Item
		if err := rows.Scan(
			&it.ID,
			&it.Name,
			&it.TotalStock,
			&it.ReservedStock,
			&it.CreatedAt,
			&it.UpdatedAt,
		); err != nil {
			return nil, fmt.Errorf("postgres: scan item: %w", err)
		}
		items = append(items, &it)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate items: %w", err)
	}
	return items, nil
}

// LockForUpdate runs SELECT ... FOR UPDATE inside tx and returns the
// row with its PERSISTED reserved_stock. Returns domain.ErrItemNotFound
// when no row matches.
func (r *ItemRepository) LockForUpdate(ctx context.Context, tx ports.Tx, id uuid.UUID) (*domain.Item, error) {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return nil, err
	}

	var it domain.Item
	err = pgTx.QueryRow(ctx, itemLockForUpdateSQL, id).Scan(
		&it.ID,
		&it.Name,
		&it.TotalStock,
		&it.ReservedStock,
		&it.CreatedAt,
		&it.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrItemNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("postgres: lock item for update: %w", err)
	}
	return &it, nil
}

// UpdateReservedStock persists the new reserved_stock inside tx. The
// column CHECK is the oversell safety net.
func (r *ItemRepository) UpdateReservedStock(ctx context.Context, tx ports.Tx, id uuid.UUID, reserved int) error {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return err
	}

	tag, err := pgTx.Exec(ctx, itemUpdateReservedSQL, id, reserved)
	if err != nil {
		return fmt.Errorf("postgres: update reserved_stock: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrItemNotFound
	}
	return nil
}
