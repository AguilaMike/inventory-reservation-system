package usecases

// ServiceError is the homologated error wrapper every use case returns
// when a failure must carry extra detail to the HTTP layer beyond the bare
// domain sentinel. It wraps the sentinel so errors.Is(err, domain.ErrX)
// keeps working through Unwrap — the WriteError mapper (interfaces/http/
// errors.go) needs no change — while exposing the optional fields the API
// contract attaches to specific errors.
//
// Design intent (homologation): a future error that needs to surface more
// context is purely additive — add a field here and a matching With…
// builder. Existing call-sites, the mapper, and the handlers' bridge
// (handlers/errors.go) are untouched. No per-error bespoke type, no
// refactor: one wrapper, enriched on demand.
//
// Current fields map 1:1 to the contract's optional Error properties:
//   - AvailableStock — FR-007, present on insufficient_stock (409).
//   - Field          — FR-006, present on invalid_quantity / invalid_payload.
type ServiceError struct {
	sentinel       error
	AvailableStock *int
	Field          string
}

// NewServiceError wraps a domain sentinel. Chain the With… builders to
// attach the extra fields the contract requires for that error.
func NewServiceError(sentinel error) *ServiceError {
	return &ServiceError{sentinel: sentinel}
}

// Error returns the wrapped sentinel's message (the client never sees it;
// the mapper substitutes the contract message).
func (e *ServiceError) Error() string { return e.sentinel.Error() }

// Unwrap exposes the sentinel so errors.Is / errors.As traverse the chain
// — this is what keeps the WriteError mapping unchanged.
func (e *ServiceError) Unwrap() error { return e.sentinel }

// WithAvailableStock attaches the current available stock (FR-007).
func (e *ServiceError) WithAvailableStock(n int) *ServiceError {
	e.AvailableStock = &n
	return e
}

// WithField attaches the offending request field name (FR-006).
func (e *ServiceError) WithField(field string) *ServiceError {
	e.Field = field
	return e
}
