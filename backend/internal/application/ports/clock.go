package ports

import "time"

// Clock abstracts time.Now so use cases can be unit-tested
// deterministically (stub returns a fixed value, advances on demand)
// without monkey-patching the time package. Per data-model.md §4.
//
// Consumers in subsequent tasks:
//   - T034 ReserveItem: clock.Now() drives Reservation.CreatedAt and
//     ExpiresAt = Now + 60s.
//   - T035 ReclaimExpired: server-side "now" for the active -> expired
//     comparison.
//   - T055 ReleaseReservation: ReleasedAt stamp on the active ->
//     released transition.
type Clock interface {
	Now() time.Time
}

// RealClock returns time.Now().UTC(). UTC normalization is
// intentional: the database columns are timestamptz, and the slog
// envelope (research.md R-10) is ISO-8601 in UTC. Passing UTC values
// at the application boundary prevents off-by-N timezone bugs.
//
// Zero-value-safe: `ports.RealClock{}` works without a constructor.
// Stateless, so concurrent use is safe.
type RealClock struct{}

// Now satisfies Clock.
func (RealClock) Now() time.Time {
	return time.Now().UTC()
}
