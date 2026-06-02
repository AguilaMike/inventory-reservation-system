package ws

import (
	"time"

	"github.com/gorilla/websocket"
)

// Connection timing (gorilla canonical values). writeWait bounds a single
// socket write; pongWait is how long we tolerate silence before declaring
// the peer dead; pingPeriod must be < pongWait so a ping always precedes
// the deadline. The client is a passive subscriber (R-12) — it never sends
// app data — so these pings are the only liveness signal.
const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512 // inbound is only control frames; keep it tiny
)

// newClient builds a Client bound to hub and conn with a buffered send
// queue. The upgrade handler (T064) calls this, registers it, and starts
// the two pumps.
func newClient(hub *Hub, conn *websocket.Conn) *Client {
	return &Client{
		hub:  hub,
		conn: conn,
		send: make(chan []byte, clientSendBuffer),
	}
}

// readPump exists only to drive connection liveness and detect close. The
// client is a passive subscriber (R-12): any inbound message is discarded.
// It runs in its own goroutine and, on any read error (including a clean
// close or a missed pong), unregisters the client and closes the socket —
// which also makes writePump exit when the hub closes the send channel.
func (c *Client) readPump() {
	defer func() {
		c.hub.unregisterClient(c)
		_ = c.conn.Close()
	}()

	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		// Each pong slides the deadline forward; silence past pongWait
		// trips the read error below and tears the connection down.
		return c.conn.SetReadDeadline(time.Now().Add(pongWait))
	})

	for {
		if _, _, err := c.conn.ReadMessage(); err != nil {
			return
		}
		// Inbound payloads are intentionally ignored (passive subscriber).
	}
}

// writePump drains the send channel to the socket and emits periodic pings.
// It owns all writes to the connection (gorilla requires a single writer).
// It exits when the hub closes send (eviction or shutdown) — sending a
// close frame — or on any write error.
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				// Hub closed the channel: tell the peer and stop.
				_ = c.conn.WriteMessage(websocket.CloseMessage, websocket.FormatCloseMessage(
					websocket.CloseNormalClosure, ""))
				return
			}
			if err := c.conn.WriteMessage(websocket.TextMessage, msg); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
