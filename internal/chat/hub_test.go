package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"gochat/internal/auth"
	"gochat/internal/chat"
	"gochat/internal/store"
)

type hubTestEnv struct {
	server      *httptest.Server
	hub         *chat.Hub
	chatService *chat.Service
	authService *auth.Service
	authHandler *auth.Handler
	users       map[string]auth.User
}

func newHubTestEnv(t *testing.T) *hubTestEnv {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	authRepo := store.NewAuthRepo(db)
	chatRepo := store.NewChatRepo(db)
	chatSvc := chat.NewService(chatRepo, nil, nil, chat.Limits{
		PageSize: 50, MaxMessageBytes: 4096, MaxFilesPerMessage: 5,
		MaxFileSize: 10 << 20, UserQuota: 1 << 30, TypingTimeout: 5 * time.Second,
	})
	hub := chat.NewHub(chatSvc, 8, 4096, "https://example.com")
	authSvc := auth.NewService(authRepo, hub, auth.ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})
	hub.SetSessionValidator(func(ctx context.Context, rawToken string) error {
		_, err := authSvc.Authenticate(ctx, rawToken)
		return err
	})
	admin, err := authSvc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	users := map[string]auth.User{"admin": admin}
	for _, login := range []string{"bob", "carol"} {
		_, raw, _ := authSvc.CreateInvite(ctx, admin.ID)
		_, u, _, err := authSvc.Register(ctx, raw, login, login, "correct horse battery")
		if err != nil {
			t.Fatal(err)
		}
		users[login] = u
	}
	authHandler := auth.NewHandler(authSvc, "http://example.com", false)
	mux := http.NewServeMux()
	authRoutes := authHandler.Routes()
	mux.Handle("/api/", authRoutes)
	mux.Handle("/ws", authHandler.RequireUser(http.HandlerFunc(hub.ServeWS)))
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return &hubTestEnv{server: srv, hub: hub, chatService: chatSvc, authService: authSvc, authHandler: authHandler, users: users}
}

func hubLoginCookie(t *testing.T, env *hubTestEnv, login string) *http.Cookie {
	t.Helper()
	body := bytes.NewBufferString(`{"login":"` + login + `","password":"correct horse battery"}`)
	req, _ := http.NewRequest("POST", env.server.URL+"/api/auth/login", body)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("login = %d", resp.StatusCode)
	}
	for _, c := range resp.Cookies() {
		if c.Name == "gochat_session" {
			return c
		}
	}
	t.Fatal("no cookie")
	return nil
}

func dialHub(t *testing.T, env *hubTestEnv, cookie *http.Cookie) *websocket.Conn {
	t.Helper()
	header := http.Header{}
	header.Set("Cookie", cookie.String())
	wsURL := "ws" + strings.TrimPrefix(env.server.URL, "http") + "/ws"
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
		}
		t.Fatalf("dial = %v status=%d", err, status)
	}
	t.Cleanup(func() { conn.Close() })
	// Consume the initial presence snapshot.
	ev := readEvent(t, conn, 2*time.Second)
	if ev.Type != chat.EventPresenceSnapshot {
		t.Fatalf("first event = %+v", ev)
	}
	return conn
}

type wireEvent struct {
	ID             string          `json:"id"`
	Type           chat.EventType  `json:"type"`
	ConversationID int64           `json:"conversation_id"`
	Timestamp      time.Time       `json:"timestamp"`
	Payload        json.RawMessage `json:"payload"`
}

func readEvent(t *testing.T, conn *websocket.Conn, timeout time.Duration) wireEvent {
	t.Helper()
	if err := conn.SetReadDeadline(time.Now().Add(timeout)); err != nil {
		t.Fatal(err)
	}
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read event: %v", err)
	}
	var ev wireEvent
	if err := json.Unmarshal(data, &ev); err != nil {
		t.Fatalf("event json: %v (%s)", err, data)
	}
	return ev
}

func readEventType(t *testing.T, conn *websocket.Conn, want chat.EventType, timeout time.Duration) wireEvent {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("timed out waiting for %s", want)
		}
		ev := readEvent(t, conn, remaining)
		if ev.Type == want {
			return ev
		}
		if ev.Type != chat.EventPresenceChanged && ev.Type != chat.EventPresenceSnapshot {
			t.Fatalf("unexpected event while waiting for %s: %+v", want, ev)
		}
	}
}

func TestHubTargetedDeliveryAndTabs(t *testing.T) {
	ctx := context.Background()
	env := newHubTestEnv(t)
	adminCookie := hubLoginCookie(t, env, "admin")
	bobCookie := hubLoginCookie(t, env, "bob")
	adminTab1 := dialHub(t, env, adminCookie)
	adminTab2 := dialHub(t, env, adminCookie)
	bobConn := dialHub(t, env, bobCookie)

	msg, err := env.chatService.CreateMessage(ctx, env.users["admin"].ID, 1, chat.MessageInput{Body: "hello all"})
	if err != nil {
		t.Fatal(err)
	}
	for _, conn := range []*websocket.Conn{adminTab1, adminTab2, bobConn} {
		ev := readEventType(t, conn, chat.EventMessageCreated, 2*time.Second)
		if ev.ConversationID != 1 {
			t.Fatalf("event = %+v", ev)
		}
		var payload struct {
			Message chat.Message `json:"message"`
		}
		if err := json.Unmarshal(ev.Payload, &payload); err != nil || payload.Message.ID != msg.ID {
			t.Fatalf("payload = %s err=%v", ev.Payload, err)
		}
	}

	_ = adminTab1
}

func TestHubPresenceTypingAndDisconnect(t *testing.T) {
	env := newHubTestEnv(t)
	adminCookie := hubLoginCookie(t, env, "admin")
	bobCookie := hubLoginCookie(t, env, "bob")
	adminConn := dialHub(t, env, adminCookie)
	bobConn := dialHub(t, env, bobCookie)

	if err := bobConn.WriteJSON(map[string]any{"type": "typing", "conversation_id": 1}); err != nil {
		t.Fatal(err)
	}
	ev := readEventType(t, adminConn, chat.EventTyping, 2*time.Second)
	if ev.ConversationID != 1 {
		t.Fatalf("typing event = %+v", ev)
	}
	var typing struct {
		UserID int64 `json:"user_id"`
	}
	_ = json.Unmarshal(ev.Payload, &typing)
	if typing.UserID != env.users["bob"].ID {
		t.Fatalf("typing user = %+v", typing)
	}

	env.hub.DisconnectUser(env.users["bob"].ID)
	ev = readEvent(t, adminConn, 2*time.Second)
	if ev.Type != chat.EventPresenceChanged {
		t.Fatalf("presence event = %+v", ev)
	}
	if err := bobConn.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	for {
		if _, _, err := bobConn.ReadMessage(); err != nil {
			break
		}
	}

	// Logout revokes the live websocket for that session only.
	adminCookie2 := hubLoginCookie(t, env, "admin")
	adminConn2 := dialHub(t, env, adminCookie2)
	if err := env.authService.Logout(context.Background(), adminCookie2.Value); err != nil {
		t.Fatal(err)
	}
	if err := adminConn2.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	closed := false
	for {
		if _, _, err := adminConn2.ReadMessage(); err != nil {
			closed = true
			break
		}
	}
	if !closed {
		t.Fatal("logged-out websocket stayed open")
	}

	// Unauthenticated and cross-origin websocket requests are refused.
	wsURL := "ws" + strings.TrimPrefix(env.server.URL, "http") + "/ws"
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL, nil); err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauth dial err=%v resp=%v", err, resp)
	}
	header := http.Header{}
	header.Set("Cookie", adminCookie.String())
	header.Set("Origin", "http://evil.test")
	if _, resp, err := websocket.DefaultDialer.Dial(wsURL, header); err == nil || resp == nil || resp.StatusCode != http.StatusForbidden {
		t.Fatalf("bad origin dial err=%v resp=%v", err, resp)
	}
	proxyHeader := http.Header{}
	proxyHeader.Set("Cookie", adminCookie.String())
	proxyHeader.Set("Origin", "https://example.com")
	proxyConn, _, err := websocket.DefaultDialer.Dial(wsURL, proxyHeader)
	if err != nil {
		t.Fatalf("proxy origin websocket failed: %v", err)
	}
	proxyConn.Close()
}
