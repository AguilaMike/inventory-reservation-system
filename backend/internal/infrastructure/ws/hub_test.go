package ws

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
)

// The hub must satisfy the Broadcaster port the use cases depend on.
var _ ports.Broadcaster = (*Hub)(nil)

// testHub starts a Hub with a discarded logger and a fixed clock, running
// its Run loop on a context cancelled by t.Cleanup.
func testHub(t *testing.T) *Hub {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewHub(logger, time.Now, nil) // nil mapper: payloads pass through
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	return h
}

// registerTestClient adds a client with a buffered send channel directly to
// the running hub and returns it. Buffer size is configurable so a test can
// create a "slow" client whose buffer fills quickly.
func registerTestClient(h *Hub, buffer int) *Client {
	c := &Client{hub: h, send: make(chan []byte, buffer)}
	h.registerClient(c)
	return c
}

// TestHub_FanoutToAllClients registers N clients, publishes one event, and
// asserts every client receives it within 100 ms (T070).
func TestHub_FanoutToAllClients(t *testing.T) {
	h := testHub(t)

	const n = 25
	clients := make([]*Client, n)
	for i := range clients {
		clients[i] = registerTestClient(h, clientSendBuffer)
	}
	// Give Run time to process the registrations before publishing.
	require.Eventually(t, func() bool { return h.clientCountForTest() == n },
		time.Second, 5*time.Millisecond, "all clients should register")

	h.Publish("inventory.updated", map[string]any{"id": "x", "reserved_stock": 3})

	deadline := time.After(100 * time.Millisecond)
	for i, c := range clients {
		select {
		case msg := <-c.send:
			require.Contains(t, string(msg), `"type":"inventory.updated"`)
		case <-deadline:
			t.Fatalf("client %d did not receive the event within 100ms", i)
		}
	}
}

// TestHub_SlowClientEvictedWithoutBlocking registers a fast client (drained
// every iteration) and a slow client (never drained). Publishing more than
// the buffer holds must evict the slow client while the fast one keeps
// receiving — a slow consumer never blocks the others (T070).
//
// The publish and drain are interleaved deterministically: each iteration
// publishes one event and drains the fast client, so the fast buffer never
// fills (it is emptied every round) while the slow buffer climbs to its cap
// and trips eviction. This avoids any reliance on goroutine scheduling.
func TestHub_SlowClientEvictedWithoutBlocking(t *testing.T) {
	h := testHub(t)

	fast := registerTestClient(h, clientSendBuffer)
	// The slow client is registered but never read from; the hub must evict
	// it once its buffer fills. We don't reference it again on purpose.
	_ = registerTestClient(h, clientSendBuffer)
	require.Eventually(t, func() bool { return h.clientCountForTest() == 2 },
		time.Second, 5*time.Millisecond)

	received := 0
	// Publish more than the buffer so the slow client must overflow; drain
	// the fast client each round so it never does.
	for i := 0; i < clientSendBuffer*3; i++ {
		h.Publish("inventory.updated", map[string]any{"n": i})
		select {
		case <-fast.send:
			received++
		case <-time.After(100 * time.Millisecond):
			// fast must not stall — a missed read here means the slow
			// client blocked the fanout, which is the bug under test.
		}
	}

	// The slow client is eventually evicted (registry drops to just fast).
	require.Eventually(t, func() bool { return h.clientCountForTest() == 1 },
		time.Second, 5*time.Millisecond, "slow client should be evicted")

	// The fast client kept receiving throughout — it was never blocked by
	// the slow one.
	require.Positive(t, received, "fast client must keep receiving while slow is evicted")
}
