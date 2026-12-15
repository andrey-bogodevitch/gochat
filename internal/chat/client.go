package chat

import (
	"encoding/json"
	"log"

	"github.com/gorilla/websocket"
)

type client struct {
	userID  int
	socket  *websocket.Conn
	receive chan LegacyMessage
	room    *Room
}

func (c *client) read() {
	defer c.socket.Close()
	for {
		_, data, err := c.socket.ReadMessage()
		if err != nil {
			return
		}
		var incoming struct {
			Text string `json:"text"`
		}
		if err := json.Unmarshal(data, &incoming); err != nil {
			log.Println(err)
			continue
		}
		c.room.forward <- LegacyMessage{Text: incoming.Text, UserID: c.userID}
	}
}

func (c *client) write() {
	defer c.socket.Close()
	for msg := range c.receive {
		err := c.socket.WriteMessage(websocket.TextMessage, msg.Bytes())
		if err != nil {
			return
		}
	}
}
