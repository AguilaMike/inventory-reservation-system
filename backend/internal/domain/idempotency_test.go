package domain_test

import (
	"regexp"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/domain"
)

// hexSHA256 matches a lowercase 64-char hex digest — the shape the
// idempotency_keys.request_hash CHECK constraint enforces.
var hexSHA256 = regexp.MustCompile(`^[0-9a-f]{64}$`)

func TestCanonicalSHA256_OutputShape(t *testing.T) {
	h := domain.CanonicalSHA256([]byte(`{"item_id":"x","quantity":2}`))
	require.Regexp(t, hexSHA256, h)
}

func TestCanonicalSHA256_KeyOrderIndependent(t *testing.T) {
	a := domain.CanonicalSHA256([]byte(`{"item_id":"abc","quantity":2}`))
	b := domain.CanonicalSHA256([]byte(`{"quantity":2,"item_id":"abc"}`))
	require.Equal(t, a, b, "reordered top-level keys must hash equally")
}

func TestCanonicalSHA256_NestedKeyOrderIndependent(t *testing.T) {
	a := domain.CanonicalSHA256([]byte(`{"outer":{"a":1,"b":2},"z":3}`))
	b := domain.CanonicalSHA256([]byte(`{"z":3,"outer":{"b":2,"a":1}}`))
	require.Equal(t, a, b, "reordered nested keys must hash equally")
}

func TestCanonicalSHA256_WhitespaceInsensitive(t *testing.T) {
	compact := domain.CanonicalSHA256([]byte(`{"item_id":"abc","quantity":2}`))
	spaced := domain.CanonicalSHA256([]byte("{\n  \"item_id\" : \"abc\" ,\n  \"quantity\" : 2\n}"))
	require.Equal(t, compact, spaced, "insignificant whitespace must not affect the hash")
}

func TestCanonicalSHA256_DifferentPayloadsDiffer(t *testing.T) {
	base := domain.CanonicalSHA256([]byte(`{"item_id":"abc","quantity":2}`))

	otherQty := domain.CanonicalSHA256([]byte(`{"item_id":"abc","quantity":3}`))
	require.NotEqual(t, base, otherQty, "different quantity must hash differently")

	otherItem := domain.CanonicalSHA256([]byte(`{"item_id":"xyz","quantity":2}`))
	require.NotEqual(t, base, otherItem, "different item_id must hash differently")
}

// TestCanonicalSHA256_NonJSONFallback documents the fallback path: when the
// payload is not valid JSON the raw bytes are hashed as-is, still yielding a
// stable, comparable digest (the handler rejects malformed bodies with
// ErrInvalidPayload on the happy path, so this only guards a non-JSON probe).
func TestCanonicalSHA256_NonJSONFallback(t *testing.T) {
	raw := []byte("not json at all")
	first := domain.CanonicalSHA256(raw)
	second := domain.CanonicalSHA256(raw)

	require.Regexp(t, hexSHA256, first)
	require.Equal(t, first, second, "non-JSON input must hash deterministically")
	require.NotEqual(t, first, domain.CanonicalSHA256([]byte("different garbage")))
}

func TestIdempotencyRecord_Matches(t *testing.T) {
	hash := domain.CanonicalSHA256([]byte(`{"item_id":"abc","quantity":2}`))
	rec := &domain.IdempotencyRecord{RequestHash: hash}

	require.True(t, rec.Matches(hash), "same hash must match")
	require.False(t, rec.Matches("0000000000000000000000000000000000000000000000000000000000000000"),
		"different hash must not match")
}
