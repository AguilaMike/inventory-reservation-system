package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/require"

	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/ports"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/application/usecases"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/postgres"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/infrastructure/ws"
	httpiface "github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/dto"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/handlers"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/interfaces/http/middleware"
	"github.com/davidmiguelh/inventory-reservation-system/backend/internal/testutil"
)

// TestWebSocket_RoundTrip is the T071 end-to-end real-time test: it stands
// up the full stack (testcontainers Postgres + router + real hub), connects
// a real gorilla/websocket client to /ws, fires a POST /reservations over
// HTTP, and asserts the client receives inventory.updated within 1 second
// (SC-007) carrying the updated Item DTO.
func TestWebSocket_RoundTrip(t *testing.T) {
	pool := testutil.StartPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	// Real hub with the production payload mapper, driven by a Run loop
	// cancelled at cleanup.
	hub := ws.NewHub(logger, time.Now, dto.WSEventPayload)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go hub.Run(ctx)

	// Wire the same routes main.go does for the reserve + ws paths.
	uow := postgres.NewUnitOfWork(pool)
	itemRepo := postgres.NewItemRepository(pool)
	reservationRepo := postgres.NewReservationRepository()
	idempotencyRepo := postgres.NewIdempotencyRepository()
	reserveItem := usecases.NewReserveItem(
		uow, itemRepo, reservationRepo, idempotencyRepo,
		ports.RealClock{}, hub, dto.MarshalReservation, logger,
	)

	router := httpiface.NewRouter(logger)
	router.With(middleware.IdempotencyKey).
		Post("/reservations", handlers.CreateReservation(reserveItem, logger))
	router.Get("/ws", handlers.WebSocket(hub, logger))

	srv := httptest.NewServer(router)
	t.Cleanup(srv.Close)

	// Connect the WebSocket client.
	wsURL := "ws" + strings.TrimPrefix(srv.URL, "http") + "/ws"
	conn, _, err := websocket.DefaultDialer.Dial(wsURL, nil)
	require.NoError(t, err)
	t.Cleanup(func() { _ = conn.Close() })

	// Let the hub register the client before we publish.
	require.Eventually(t, func() bool { return hub.ClientCountForTest() == 1 },
		time.Second, 10*time.Millisecond)

	// Fire a reservation over HTTP for a seeded item.
	const guitarID = "33333333-3333-4333-8333-333333333333" // Acoustic Guitar, total 5
	body := `{"item_id":"` + guitarID + `","quantity":2}`
	req, err := http.NewRequest(http.MethodPost, srv.URL+"/reservations", bytes.NewReader([]byte(body)))
	require.NoError(t, err)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "roundtrip-key")

	postedAt := time.Now()
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	require.Equal(t, http.StatusCreated, resp.StatusCode)
	_ = resp.Body.Close()

	// The client must receive inventory.updated within 1 second (SC-007).
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(time.Second)))
	_, msg, err := conn.ReadMessage()
	require.NoError(t, err, "client must receive an event within 1s")
	require.Less(t, time.Since(postedAt), time.Second, "SC-007: update within 1s")

	// Decode the envelope and assert the payload is the updated Item DTO.
	var env struct {
		Type string   `json:"type"`
		TS   string   `json:"ts"`
		Data dto.Item `json:"data"`
	}
	require.NoError(t, json.Unmarshal(msg, &env))
	require.Equal(t, "inventory.updated", env.Type)
	require.NotEmpty(t, env.TS)
	require.Equal(t, guitarID, env.Data.ID.String())
	require.Equal(t, 5, env.Data.TotalStock)
	require.Equal(t, 2, env.Data.ReservedStock)
	require.Equal(t, 3, env.Data.AvailableStock)
	require.False(t, env.Data.OutOfStock)
}
