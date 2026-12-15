package chat

import (
	"encoding/json"
	"log"
	"math/rand"
	"net/http"

	"github.com/gorilla/websocket"

	"gochat/internal/config"
)

type LegacyMessage struct {
	Text   string `json:"text"`
	UserID int    `json:"user_id"`
}

func (m LegacyMessage) Bytes() []byte {
	b, _ := json.Marshal(m)
	return b
}

type Room struct {
	// clients holds all current clients in this room.
	clients map[*client]bool

	// join is a channel for clients wishing to join the room.
	join chan *client

	// leave is a channel for clients wishing to leave the room.
	leave chan *client

	// forward is a channel that holds incoming messages that should be forwarded to the other clients.
	forward chan LegacyMessage

	// history is replayed to every client that joins.
	history []LegacyMessage

	upgrader          websocket.Upgrader
	messageBufferSize int
	historyLimit      int
	maxMessageSize    int64
}

// NewRoom creates a new chat room.
func NewRoom(cfg config.Chat) *Room {
	return &Room{
		forward: make(chan LegacyMessage),
		join:    make(chan *client),
		leave:   make(chan *client),
		clients: make(map[*client]bool),
		upgrader: websocket.Upgrader{
			ReadBufferSize:  cfg.SocketBufferSize,
			WriteBufferSize: cfg.SocketBufferSize,
		},
		messageBufferSize: cfg.MessageBufferSize,
		historyLimit:      cfg.HistoryLimit,
		maxMessageSize:    cfg.MaxMessageSize,
	}
}

func (r *Room) Run() {
	for {
		select {
		case client := <-r.join:
			r.clients[client] = true
			for _, message := range r.history {
				deliver(client, message)
			}
			for c := range r.clients {
				deliver(c, LegacyMessage{Text: "join", UserID: client.userID})
			}

		case client := <-r.leave:
			delete(r.clients, client)
			for c := range r.clients {
				deliver(c, LegacyMessage{Text: "left the chat", UserID: client.userID})
			}
			close(client.receive)
		case msg := <-r.forward:
			for c := range r.clients {
				deliver(c, msg)
			}
			r.history = append(r.history, msg)
			if len(r.history) > r.historyLimit {
				r.history = r.history[1:]
			}
		}
	}
}

// deliver drops the message instead of blocking the room when a client is not reading fast enough.
func deliver(c *client, msg LegacyMessage) {
	select {
	case c.receive <- msg:
	default:
	}
}

func (r *Room) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	socket, err := r.upgrader.Upgrade(w, req, nil)
	if err != nil {
		log.Println("upgrade:", err)
		return
	}
	socket.SetReadLimit(r.maxMessageSize)
	client := &client{
		socket:  socket,
		receive: make(chan LegacyMessage, r.messageBufferSize),
		room:    r,
		userID:  rand.Intn(10000) + 1,
	}
	go client.write()
	r.join <- client
	defer func() { r.leave <- client }()
	client.read()
}
