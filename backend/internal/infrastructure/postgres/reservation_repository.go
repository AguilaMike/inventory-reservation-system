package postgres

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

var (
	//go:embed queries/reservation_insert.sql
	reservationInsertSQL string
	//go:embed queries/reservation_get_by_id.sql
	reservationGetByIDSQL string
	//go:embed queries/reservation_update_status.sql
	reservationUpdateStatusSQL string
	//go:embed queries/reservation_list_expired.sql
	reservationListExpiredSQL string
)

// ReservationRepository is the PostgreSQL adapter for
// ports.ReservationRepository. Every method runs inside the UnitOfWork
// transaction (recovered via toPgxTx); there is no pool-backed read
// path here — reservations are only ever touched within a business
// transaction (data-model.md §3.1, §3.2, §3.3).
type ReservationRepository struct{}

// NewReservationRepository constructs the adapter. It is stateless: the
// transaction carries the connection, so nothing is injected.
func NewReservationRepository() *ReservationRepository {
	return &ReservationRepository{}
}

var _ ports.ReservationRepository = (*ReservationRepository)(nil)

// Insert persists r and populates r.ReservationCode from the DB-issued
// GENERATED ALWAYS AS IDENTITY column (FR-020).
func (r *ReservationRepository) Insert(ctx context.Context, tx ports.Tx, res *domain.Reservation) error {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return err
	}

	err = pgTx.QueryRow(ctx, reservationInsertSQL,
		res.ID,
		res.ItemID,
		res.Quantity,
		string(res.Status),
		res.ExpiresAt,
		res.CreatedAt,
	).Scan(&res.ReservationCode)
	if err != nil {
		return fmt.Errorf("postgres: insert reservation: %w", err)
	}
	return nil
}

// GetByID fetches by primary key inside tx. Returns
// domain.ErrReservationNotFound when no row matches.
func (r *ReservationRepository) GetByID(ctx context.Context, tx ports.Tx, id uuid.UUID) (*domain.Reservation, error) {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return nil, err
	}

	res, err := scanReservation(pgTx.QueryRow(ctx, reservationGetByIDSQL, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, domain.ErrReservationNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("postgres: get reservation by id: %w", err)
	}
	return res, nil
}

// UpdateStatus transitions the reservation to status inside tx.
// releasedAt is non-nil only on active -> released; pass nil for
// active -> expired.
func (r *ReservationRepository) UpdateStatus(ctx context.Context, tx ports.Tx, id uuid.UUID, status string, releasedAt *time.Time) error {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return err
	}

	tag, err := pgTx.Exec(ctx, reservationUpdateStatusSQL, id, status, releasedAt)
	if err != nil {
		return fmt.Errorf("postgres: update reservation status: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return domain.ErrReservationNotFound
	}
	return nil
}

// ListExpired returns active reservations whose deadline has passed,
// inside tx (data-model.md §3.3).
func (r *ReservationRepository) ListExpired(ctx context.Context, tx ports.Tx) ([]*domain.Reservation, error) {
	pgTx, err := toPgxTx(tx)
	if err != nil {
		return nil, err
	}

	rows, err := pgTx.Query(ctx, reservationListExpiredSQL)
	if err != nil {
		return nil, fmt.Errorf("postgres: list expired reservations: %w", err)
	}
	defer rows.Close()

	var out []*domain.Reservation
	for rows.Next() {
		res, err := scanReservation(rows)
		if err != nil {
			return nil, fmt.Errorf("postgres: scan reservation: %w", err)
		}
		out = append(out, res)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("postgres: iterate reservations: %w", err)
	}
	return out, nil
}

// rowScanner is satisfied by both pgx.Row (single-row QueryRow) and
// pgx.Rows (multi-row Query), letting scanReservation serve GetByID and
// ListExpired from one column list.
type rowScanner interface {
	Scan(dest ...any) error
}

// scanReservation maps one row to a domain.Reservation. The column order
// is fixed by the SELECT lists in reservation_get_by_id.sql and
// reservation_list_expired.sql — both share this exact shape.
func scanReservation(row rowScanner) (*domain.Reservation, error) {
	var res domain.Reservation
	var status string
	if err := row.Scan(
		&res.ID,
		&res.ReservationCode,
		&res.ItemID,
		&res.Quantity,
		&status,
		&res.ExpiresAt,
		&res.CreatedAt,
		&res.ReleasedAt,
	); err != nil {
		return nil, err
	}
	res.Status = domain.Status(status)
	return &res, nil
}
