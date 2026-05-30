// Package ports declares the interfaces the application layer depends
// on. Concrete implementations live in internal/infrastructure/ and
// are wired by the composition root in cmd/api/main.go (T023).
//
// Per Constitution Principle V, the domain depends on nothing and the
// application depends only on the domain; ports are the contract the
// outer layers must satisfy to plug in.
package ports

import "context"

// Tx is the opaque transactional handle threaded through repository
// methods that mutate state. The marker method `isTx` is unexported
// so only adapters living in this module's infrastructure/postgres/
// (T017) can satisfy the interface — preventing accidental
// satisfaction by zero-value types from outside the module.
//
// Use cases never construct or unwrap a Tx; they only forward the
// one their UnitOfWork.Do callback receives. The adapter type-asserts
// to extract the underlying pgx.Tx when issuing queries.
type Tx interface {
	isTx()
}

// UnitOfWork wraps a single business operation in one PostgreSQL
// transaction. Use-case constructors receive a UnitOfWork via
// dependency injection; they call Do(ctx, fn) which:
//
//   - opens a pgx.Tx with READ COMMITTED isolation,
//   - runs fn with the Tx exposed as a ports.Tx,
//   - commits if fn returns nil,
//   - rolls back if fn returns any non-nil error.
//
// This envelope is mandatory for ReserveItem (T034), ReleaseReservation
// (T055), and ReclaimExpired (T035) — all three flows must span one
// transaction so the idempotency check + SELECT ... FOR UPDATE lock +
// stock update + reservation insert/update commit atomically
// (Constitution Principle V; data-model.md §3.1).
//
// Use cases never call Commit or Rollback directly. They return error
// to signal rollback; they return nil to signal commit. The adapter
// (T017) owns the lifecycle.
type UnitOfWork interface {
	Do(ctx context.Context, fn func(tx Tx) error) error
}
