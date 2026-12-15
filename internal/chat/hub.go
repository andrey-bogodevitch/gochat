package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"

	"gochat/internal/auth"
)

type Hub struct {
	mu              sync.Mutex
	conns           map[int64]map[*wsConn]struct{}
	service         *Service
	writeBuffer     int
	maxMessageSize  int64
	publicURL       string
	validateSession func(ctx context.Context, rawToken string) error
}

func NewHub(service *Service, writeBuffer int, maxMessageSize int64, publicURL ...string) *Hub {
	if writeBuffer <= 0 {
		writeBuffer = 16
	}
	if maxMessageSize <= 0 {
		maxMessageSize = 4096
	}
	h := &Hub{
		conns:           map[int64]map[*wsConn]struct{}{},
		service:         service,
		writeBuffer:     writeBuffer,
		maxMessageSize:  maxMessageSize,
		validateSession: nil,
	}
	if len(publicURL) > 0 {
		h.publicURL = strings.TrimRight(publicURL[0], "/")
	}
	if service != nil {
		service.publisher = h
	}
	return h
}

func (h *Hub) SetPublicURL(publicURL string) {
	h.mu.Lock()
	h.publicURL = strings.TrimRight(publicURL, "/")
	h.mu.Unlock()
}

func (h *Hub) SetSessionValidator(validate func(ctx context.Context, rawToken string) error) {
	h.mu.Lock()
	h.validateSession = validate
	h.mu.Unlock()
}

func (h *Hub) Run(ctx context.Context) error {
	if ctx == nil {
		return nil
	}
	<-ctx.Done()
	h.closeAll()
	return nil
}

func (h *Hub) onlineIDsLocked() []int64 {
	ids := make([]int64, 0, len(h.conns))
	for id := range h.conns {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	return ids
}

func (h *Hub) Snapshot() []int64 {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.onlineIDsLocked()
}

func (h *Hub) makeEvent(kind EventType, conversationID int64, payload any) Event {
	return Event{
		ID: newEventID(), Type: kind, ConversationID: conversationID,
		Timestamp: time.Now().UTC(), Payload: payload,
	}
}

func tryEnqueue(c *wsConn, data []byte) bool {
	select {
	case c.send <- data:
		return true
	default:
		return false
	}
}

func (h *Hub) Publish(ctx context.Context, event Event, recipientIDs []int64) error {
	if ctx != nil {
		if err := ctx.Err(); err != nil {
			return err
		}
	}
	data, err := json.Marshal(event)
	if err != nil {
		return err
	}
	var slow []*wsConn
	h.mu.Lock()
	for _, id := range recipientIDs {
		for c := range h.conns[id] {
			if !tryEnqueue(c, data) {
				slow = append(slow, c)
			}
		}
	}
	h.mu.Unlock()
	for _, c := range slow {
		c.close()
	}
	return nil
}

func (h *Hub) register(c *wsConn) {
	var slow []*wsConn
	h.mu.Lock()
	set := h.conns[c.userID]
	wasEmpty := len(set) == 0
	if set == nil {
		set = map[*wsConn]struct{}{}
		h.conns[c.userID] = set
	}
	set[c] = struct{}{}
	online := h.onlineIDsLocked()
	snapshot := h.makeEvent(EventPresenceSnapshot, 0, map[string]any{"user_ids": online})
	if data, err := json.Marshal(snapshot); err == nil {
		if !tryEnqueue(c, data) {
			slow = append(slow, c)
		}
	}
	if wasEmpty {
		event := h.makeEvent(EventPresenceChanged, 0, map[string]any{"user_id": c.userID, "online": true})
		if data, err := json.Marshal(event); err == nil {
			for _, id := range online {
				for other := range h.conns[id] {
					if !tryEnqueue(other, data) {
						slow = append(slow, other)
					}
				}
			}
		}
	}
	h.mu.Unlock()
	for _, other := range slow {
		other.close()
	}
}

func (h *Hub) unregister(c *wsConn) {
	var slow []*wsConn
	h.mu.Lock()
	set := h.conns[c.userID]
	if set == nil {
		h.mu.Unlock()
		return
	}
	if _, ok := set[c]; !ok {
		h.mu.Unlock()
		return
	}
	delete(set, c)
	if len(set) == 0 {
		delete(h.conns, c.userID)
		event := h.makeEvent(EventPresenceChanged, 0, map[string]any{"user_id": c.userID, "online": false})
		if data, err := json.Marshal(event); err == nil {
			for id := range h.conns {
				for other := range h.conns[id] {
					if !tryEnqueue(other, data) {
						slow = append(slow, other)
					}
				}
			}
		}
	}
	h.mu.Unlock()
	for _, other := range slow {
		other.close()
	}
}

func (h *Hub) Connect(ctx context.Context, userID int64, socket *websocket.Conn) error {
	session, hasSession := auth.SessionFromContext(ctx)
	h.mu.Lock()
	validate := h.validateSession
	h.mu.Unlock()
	if hasSession && validate != nil && session.RawToken != "" {
		if err := validate(ctx, session.RawToken); err != nil {
			_ = socket.Close()
			return err
		}
	}
	if hasSession && !session.ExpiresAt.IsZero() && !time.Now().UTC().Before(session.ExpiresAt) {
		_ = socket.Close()
		return auth.ErrInvalidCredentials
	}
	conn := newWSConn(h, userID, socket, h.writeBuffer)
	if hasSession {
		conn.tokenHash = string(session.TokenHash)
		conn.expiresAt = session.ExpiresAt
	}
	socket.SetReadLimit(h.maxMessageSize)
	h.register(conn)
	if hasSession && !session.ExpiresAt.IsZero() {
		conn.expiryTimer = time.AfterFunc(time.Until(session.ExpiresAt), conn.close)
	}
	go conn.writeLoop()
	// Re-check after registration to close a deactivation that raced the handshake.
	if hasSession && validate != nil && session.RawToken != "" {
		recheckCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		err := validate(recheckCtx, session.RawToken)
		cancel()
		if err != nil {
			conn.close()
		}
	}
	conn.readLoop(ctx)
	conn.close()
	return nil
}

func (h *Hub) DisconnectUser(userID int64) {
	h.mu.Lock()
	var conns []*wsConn
	for c := range h.conns[userID] {
		conns = append(conns, c)
	}
	h.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (h *Hub) DisconnectSession(tokenHash []byte) {
	key := string(tokenHash)
	h.mu.Lock()
	var conns []*wsConn
	for _, set := range h.conns {
		for c := range set {
			if c.tokenHash == key {
				conns = append(conns, c)
			}
		}
	}
	h.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func (h *Hub) closeAll() {
	h.mu.Lock()
	var conns []*wsConn
	for _, set := range h.conns {
		for c := range set {
			conns = append(conns, c)
		}
	}
	h.mu.Unlock()
	for _, c := range conns {
		c.close()
	}
}

func originAllowed(r *http.Request, origin, publicURL string) bool {
	if publicURL != "" && strings.EqualFold(strings.TrimRight(origin, "/"), strings.TrimRight(publicURL, "/")) {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return strings.EqualFold(parsed.Scheme+"://"+parsed.Host, scheme+"://"+r.Host)
}

func (h *Hub) ServeWS(w http.ResponseWriter, r *http.Request) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}
	if origin := r.Header.Get("Origin"); origin != "" {
		h.mu.Lock()
		publicURL := h.publicURL
		h.mu.Unlock()
		if !originAllowed(r, origin, publicURL) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
	}
	upgrader := websocket.Upgrader{
		ReadBufferSize: 1024, WriteBufferSize: 1024,
		CheckOrigin: func(*http.Request) bool { return true },
	}
	socket, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	_ = h.Connect(r.Context(), user.ID, socket)
}
