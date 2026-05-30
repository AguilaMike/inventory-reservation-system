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
// methods that mutate state. The concrete type is private to the
// infrastructure adapter that produces it (infrastructure/postgres/
// passes a pgx.Tx); callers MUST only forward the value they receive
// from UnitOfWork.Do, never construct or inspect it.
//
// Why `any` and not a sealed interface: Go's unexported-method
// sealing is package-scoped — a marker like `isTx()` cannot be
// satisfied by a type in a different package, so the moment the
// adapter ships from infrastructure/postgres/ the build breaks.
// The pragmatic Go answer is an opaque alias plus a runtime type
// assertion in the adapter (see toPgxTx in infrastructure/postgres/
// unit_of_work.go). See spec-kit-notes.md "Refinements / Pivots"
// 2026-05-30 for the discovery during T017.
type Tx = any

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
