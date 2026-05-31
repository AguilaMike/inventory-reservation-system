package domain_test

import (
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// failingReader makes uuid.NewRandom fail so we can exercise the RNG
// error branch of NewReservation. uuid reads from this via uuid.SetRand.
type failingReader struct{}

func (failingReader) Read([]byte) (int, error) { return 0, errors.New("rng failure") }

func TestNewReservation_HappyPath(t *testing.T) {
	itemID := uuid.New()
	now := time.Date(2026, 5, 31, 12, 0, 0, 0, time.UTC)

	r, err := domain.NewReservation(itemID, 3, now)
	require.NoError(t, err)
	require.NotNil(t, r)

	require.Equal(t, itemID, r.ItemID)
	require.Equal(t, 3, r.Quantity)
	require.Equal(t, domain.StatusActive, r.Status)
	require.Equal(t, now, r.CreatedAt)

	// ExpiresAt is exactly created_at + 60s (FR-008).
	require.Equal(t, now.Add(60*time.Second), r.ExpiresAt)
	require.Equal(t, 60*time.Second, r.ExpiresAt.Sub(r.CreatedAt))

	// reservation_code is DB-issued (T031); the constructor leaves it zero.
	require.Zero(t, r.ReservationCode)
	// released_at is only set on the active -> released transition (T055).
	require.Nil(t, r.ReleasedAt)
}

func TestNewReservation_GeneratesUUIDv4(t *testing.T) {
	r, err := domain.NewReservation(uuid.New(), 1, time.Now())
	require.NoError(t, err)

	require.NotEqual(t, uuid.Nil, r.ID)
	// FR-019: the ID is a v4 (random) UUID — the crypto/rand path.
	require.Equal(t, uuid.Version(4), r.ID.Version())
	require.Equal(t, uuid.RFC4122, r.ID.Variant())
}

func TestNewReservation_IDsAreUnique(t *testing.T) {
	itemID := uuid.New()
	now := time.Now()

	seen := make(map[uuid.UUID]struct{}, 100)
	for i := 0; i < 100; i++ {
		r, err := domain.NewReservation(itemID, 1, now)
		require.NoError(t, err)
		_, dup := seen[r.ID]
		require.Falsef(t, dup, "duplicate reservation ID generated: %s", r.ID)
		seen[r.ID] = struct{}{}
	}
}

// TestNewReservation_RNGFailurePropagates covers FR-019's "an RNG failure
// is propagated, never swallowed" clause: when the UUID source errors,
// NewReservation must return (nil, err), not a zero-value reservation.
func TestNewReservation_RNGFailurePropagates(t *testing.T) {
	itemID := uuid.New() // generated before the RNG is sabotaged

	uuid.SetRand(failingReader{})
	t.Cleanup(func() { uuid.SetRand(nil) }) // restore the default crypto/rand source

	r, err := domain.NewReservation(itemID, 1, time.Now())
	require.Error(t, err)
	require.Nil(t, r)
}

// TestStatus_ClosedEnum pins the three valid status values. The enum is
// "closed": the reservations.status CHECK constraint and this set are the
// single source of truth, so a drift here (or a typo'd constant) fails the
// build's intent before it reaches the database.
func TestStatus_ClosedEnum(t *testing.T) {
	require.Equal(t, domain.Status("active"), domain.StatusActive)
	require.Equal(t, domain.Status("released"), domain.StatusReleased)
	require.Equal(t, domain.Status("expired"), domain.StatusExpired)
}
