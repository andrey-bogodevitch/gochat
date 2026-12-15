package chat

import (
	"context"
	"encoding/json"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type wsConn struct {
	hub         *Hub
	userID      int64
	socket      *websocket.Conn
	send        chan []byte
	done        chan struct{}
	closeOnce   sync.Once
	tokenHash   string
	expiresAt   time.Time
	expiryTimer *time.Timer
}

func newWSConn(hub *Hub, userID int64, socket *websocket.Conn, buffer int) *wsConn {
	return &wsConn{
		hub: hub, userID: userID, socket: socket,
		send: make(chan []byte, buffer), done: make(chan struct{}),
	}
}

func (c *wsConn) close() {
	c.closeOnce.Do(func() {
		if c.expiryTimer != nil {
			c.expiryTimer.Stop()
		}
		close(c.done)
		_ = c.socket.Close()
		c.hub.unregister(c)
	})
}

func (c *wsConn) writeLoop() {
	for {
		select {
		case data := <-c.send:
			_ = c.socket.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := c.socket.WriteMessage(websocket.TextMessage, data); err != nil {
				c.close()
				return
			}
		case <-c.done:
			return
		}
	}
}

func (c *wsConn) readLoop(ctx context.Context) {
	for {
		_, data, err := c.socket.ReadMessage()
		if err != nil {
			return
		}
		var frame struct {
			Type           string `json:"type"`
			ConversationID int64  `json:"conversation_id"`
		}
		if err := json.Unmarshal(data, &frame); err != nil {
			continue
		}
		if frame.Type == "typing" && frame.ConversationID > 0 && c.hub.service != nil {
			_ = c.hub.service.Typing(ctx, c.userID, frame.ConversationID)
		}
	}
}
