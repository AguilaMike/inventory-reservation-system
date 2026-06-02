// Package ws implements the WebSocket fanout for real-time dashboard
// updates (US3). The Hub is the in-process broadcaster: it keeps a
// registry of connected clients and pushes every domain event to all of
// them. It satisfies ports.Broadcaster, so the use cases (T034, T055) and
// the reclaim ticker (T036) publish through the same instance the
// composition root wires in T065.
//
// Design: a single Run goroutine owns the client registry and processes
// register / unregister / broadcast on three internal channels (the
// canonical gorilla actor pattern). Because only Run touches the map, the
// hub is race-free by construction — no mutex — which is what the -race
// fanout test (T070) validates. Fanout is non-blocking: a client whose
// buffered send channel is full is evicted rather than allowed to stall
// the broadcast (ports.Broadcaster's contract).
package ws

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
)

// broadcastBuffer bounds the Publish -> Run hop. Post-commit publishes are
// bursty but Run drains them fast (each is just N non-blocking sends), so a
// modest buffer absorbs spikes without making Publish block.
const broadcastBuffer = 256

// clientSendBuffer is each client's outbound queue depth. A client that
// falls this far behind is treated as dead and evicted (R-12: slow
// consumers are dropped, not backpressured).
const clientSendBuffer = 16

// Client is one connected WebSocket subscriber. The struct lives here
// because the Hub's registry is typed on it; the readPump / writePump
// methods that drive the connection are added in client.go (T063).
type Client struct {
	hub  *Hub
	conn *websocket.Conn
	// send is the buffered outbound queue. The Hub writes envelopes here;
	// writePump (T063) drains it to the socket. A full send means the
	// client is too slow and gets evicted.
	send chan []byte
}

// envelope is the R-12 wire format shared by all three event types.
type envelope struct {
	Type string `json:"type"`
	TS   string `json:"ts"`
	Data any    `json:"data"`
}

// PayloadMapper converts a published domain value into the wire-format
// payload the envelope carries. It is injected (dto.WSEventPayload in
// production) so the JSON shape lives in the interfaces layer — the ws
// package never imports interfaces/http/dto (Onion). A nil mapper passes
// payloads through unchanged.
type PayloadMapper func(any) any

// Hub is the WebSocket broadcaster. Construct with NewHub and drive with
// Run; publish via Publish (the ports.Broadcaster method).
type Hub struct {
	clients    map[*Client]struct{}
	register   chan *Client
	unregister chan *Client
	broadcast  chan []byte
	logger     *slog.Logger
	now        func() time.Time
	mapPayload PayloadMapper
	// countReq lets a test ask Run for the current client count without
	// racing on the map (Run is the sole map owner). nil in production.
	countReq chan chan int
}

// NewHub builds an empty hub. now is injected (RealClock-style) so the
// envelope timestamp is testable; pass time.Now in production. mapPayload
// converts domain values to their wire DTOs before serialization; pass
// dto.WSEventPayload in production, or nil to send payloads as-is.
func NewHub(logger *slog.Logger, now func() time.Time, mapPayload PayloadMapper) *Hub {
	return &Hub{
		clients:    make(map[*Client]struct{}),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan []byte, broadcastBuffer),
		logger:     logger,
		now:        now,
		mapPayload: mapPayload,
		countReq:   make(chan chan int),
	}
}

// Run owns the registry until ctx is cancelled. It is the ONLY goroutine
// that touches the clients map. On ctx.Done it closes every client's send
// channel so the write pumps exit, then returns. Meant to run in its own
// goroutine (wired in T065).
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			for c := range h.clients {
				close(c.send)
				delete(h.clients, c)
			}
			h.logger.Info("ws.hub.stopped")
			return
		case c := <-h.register:
			h.clients[c] = struct{}{}
			h.logger.Info("ws.client.registered", "clients", len(h.clients))
		case c := <-h.unregister:
			if _, ok := h.clients[c]; ok {
				delete(h.clients, c)
				close(c.send)
				h.logger.Info("ws.client.unregistered", "clients", len(h.clients))
			}
		case msg := <-h.broadcast:
			h.fanout(msg)
		case reply := <-h.countReq:
			reply <- len(h.clients)
		}
	}
}

// fanout pushes msg to every client with a non-blocking send. A client
// whose buffer is full is dropped from the registry and its send channel
// closed, so a stalled consumer can never block the others (R-12).
func (h *Hub) fanout(msg []byte) {
	for c := range h.clients {
		select {
		case c.send <- msg:
		default:
			delete(h.clients, c)
			close(c.send)
			h.logger.Warn("ws.client.evicted", "reason", "slow consumer", "clients", len(h.clients))
		}
	}
}

// Publish marshals payload into the R-12 envelope and queues it for
// fanout. It satisfies ports.Broadcaster. Non-blocking: if the broadcast
// queue is full (extreme backpressure) the event is dropped with a log
// rather than stalling the caller — which may be a use case running inside
// a transaction's post-commit path.
func (h *Hub) Publish(eventType string, payload any) {
	data := payload
	if h.mapPayload != nil {
		data = h.mapPayload(payload)
	}
	env := envelope{
		Type: eventType,
		TS:   h.now().UTC().Format(time.RFC3339Nano),
		Data: data,
	}
	msg, err := json.Marshal(env)
	if err != nil {
		h.logger.Error("ws.publish.marshal", "event_type", eventType, "error", err.Error())
		return
	}
	select {
	case h.broadcast <- msg:
	default:
		h.logger.Warn("ws.publish.dropped", "event_type", eventType, "reason", "broadcast buffer full")
	}
}

// registerClient and unregisterClient are the hub's side of the client
// lifecycle, used by Serve below and the read pump (T063). They funnel
// through the channels so Run remains the sole map owner.
func (h *Hub) registerClient(c *Client)   { h.register <- c }
func (h *Hub) unregisterClient(c *Client) { h.unregister <- c }

// ClientCountForTest returns the current registry size by asking Run, so
// the read never races the map. Exported as a test-only helper (the
// round-trip test in the handlers package needs it across the package
// boundary); not part of the production API.
func (h *Hub) ClientCountForTest() int {
	reply := make(chan int)
	h.countReq <- reply
	return <-reply
}

// upgrader turns a GET /ws request into a WebSocket connection. CheckOrigin
// returns true (any origin) because the dashboard is anonymous and the
// frontend runs on a different dev origin; the same permissive stance as
// the CORS middleware (T018). Tightening this is a deployment concern, not
// a challenge requirement.
var upgrader = websocket.Upgrader{
	CheckOrigin: func(*http.Request) bool { return true },
}

// Serve upgrades an HTTP request to a WebSocket, registers the new client
// with the hub, and starts its read/write pumps. It is the exported seam
// the GET /ws handler (T064) delegates to, so the pumps and client
// internals stay private to this package. The upgrade itself writes the
// error response on failure, so the caller does nothing on a non-nil
// error beyond logging.
func (h *Hub) Serve(w http.ResponseWriter, r *http.Request) error {
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return err
	}
	client := newClient(h, conn)
	h.registerClient(client)
	go client.writePump()
	go client.readPump()
	return nil
}
