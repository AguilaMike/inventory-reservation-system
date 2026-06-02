package domain_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// newItem is a tiny constructor for tests; the production struct has no
// constructor because items are loaded from the DB, never built in code.
func newItem(total, reserved int) *domain.Item {
	return &domain.Item{TotalStock: total, ReservedStock: reserved}
}

func TestItem_AvailableStock(t *testing.T) {
	require.Equal(t, 10, newItem(10, 0).AvailableStock())
	require.Equal(t, 3, newItem(10, 7).AvailableStock())
	require.Equal(t, 0, newItem(10, 10).AvailableStock())
}

func TestItem_OutOfStock(t *testing.T) {
	require.False(t, newItem(10, 0).OutOfStock())
	require.False(t, newItem(10, 9).OutOfStock())
	require.True(t, newItem(10, 10).OutOfStock())
}

func TestItem_Reserve(t *testing.T) {
	tests := []struct {
		name         string
		total        int
		reserved     int
		qty          int
		wantErr      error
		wantReserved int // expected ReservedStock after the call
	}{
		{
			name:         "happy path leaves room",
			total:        10,
			reserved:     0,
			qty:          3,
			wantErr:      nil,
			wantReserved: 3,
		},
		{
			name:         "happy path takes the last unit",
			total:        10,
			reserved:     9,
			qty:          1,
			wantErr:      nil,
			wantReserved: 10,
		},
		{
			name:         "zero quantity is invalid",
			total:        10,
			reserved:     0,
			qty:          0,
			wantErr:      domain.ErrInvalidQuantity,
			wantReserved: 0,
		},
		{
			name:         "negative quantity is invalid",
			total:        10,
			reserved:     0,
			qty:          -1,
			wantErr:      domain.ErrInvalidQuantity,
			wantReserved: 0,
		},
		{
			name:         "insufficient stock when nothing is available",
			total:        10,
			reserved:     10, // available == 0
			qty:          1,
			wantErr:      domain.ErrInsufficientStock,
			wantReserved: 10,
		},
		{
			name:         "insufficient stock at the boundary available == qty-1",
			total:        10,
			reserved:     8, // available == 2, request 3 -> qty == available+1
			qty:          3,
			wantErr:      domain.ErrInsufficientStock,
			wantReserved: 8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := newItem(tt.total, tt.reserved)
			err := item.Reserve(tt.qty)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			// ReservedStock must change only on success.
			require.Equal(t, tt.wantReserved, item.ReservedStock)
		})
	}
}

func TestItem_Release(t *testing.T) {
	tests := []struct {
		name         string
		total        int
		reserved     int
		qty          int
		wantErr      error
		wantReserved int
	}{
		{
			name:         "happy path returns stock to the pool",
			total:        10,
			reserved:     5,
			qty:          3,
			wantErr:      nil,
			wantReserved: 2,
		},
		{
			name:         "releasing the exact reserved amount empties the hold",
			total:        10,
			reserved:     4,
			qty:          4,
			wantErr:      nil,
			wantReserved: 0,
		},
		{
			name:         "over-release is an invariant violation, not a user error",
			total:        10,
			reserved:     2,
			qty:          3, // qty > reserved
			wantErr:      domain.ErrInvariantViolation,
			wantReserved: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			item := newItem(tt.total, tt.reserved)
			err := item.Release(tt.qty)

			if tt.wantErr != nil {
				require.ErrorIs(t, err, tt.wantErr)
			} else {
				require.NoError(t, err)
			}
			require.Equal(t, tt.wantReserved, item.ReservedStock)
		})
	}
}
