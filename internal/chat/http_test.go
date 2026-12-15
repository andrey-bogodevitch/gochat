package chat_test

import (
	"bytes"
	"context"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"gochat/internal/auth"
	"gochat/internal/chat"
	"gochat/internal/store"
)

type testHTTPEnv struct {
	handler     http.Handler
	authService *auth.Service
	authHandler *auth.Handler
	db          *store.DB
	users       map[string]auth.User
}

func newTestHTTPEnv(t *testing.T) *testHTTPEnv {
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
	authSvc := auth.NewService(store.NewAuthRepo(db), nil, auth.ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})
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
	fs, err := chat.NewLocalFileStore(t.TempDir(), 10<<20)
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewChatRepo(db)
	pub := &capturePublisher{}
	svc := chat.NewService(repo, pub, fs, chat.Limits{
		PageSize: 50, MaxMessageBytes: 4096, MaxFilesPerMessage: 5,
		MaxFileSize: 10 << 20, UserQuota: 1 << 30, TypingTimeout: 5 * time.Second,
	})
	authHandler := auth.NewHandler(authSvc, "http://example.com", false)
	mux := http.NewServeMux()
	authRoutes := authHandler.Routes()
	chat.NewHandler(svc, fs, 1<<20, "https://chat.example.com").Register(mux, authHandler.RequireUser)
	root := http.NewServeMux()
	root.Handle("/api/auth/", authRoutes)
	root.Handle("/api/admin/", authRoutes)
	root.Handle("/api/", mux)
	return &testHTTPEnv{handler: root, authService: authSvc, authHandler: authHandler, db: db, users: users}
}

func loginCookie(t *testing.T, h http.Handler, login string) *http.Cookie {
	t.Helper()
	body := bytes.NewBufferString(`{"login":"` + login + `","password":"correct horse battery"}`)
	req := httptest.NewRequest("POST", "http://example.com/api/auth/login", body)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s = %d %s", login, rec.Code, rec.Body.String())
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == "gochat_session" {
			return c
		}
	}
	t.Fatal("no cookie")
	return nil
}

func requestJSON(t *testing.T, h http.Handler, method, path string, cookie *http.Cookie, payload any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if payload != nil {
		if err := json.NewEncoder(&buf).Encode(payload); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, "http://example.com"+path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestChatHTTPConversationsAndMessages(t *testing.T) {
	env := newTestHTTPEnv(t)
	adminCookie := loginCookie(t, env.handler, "admin")
	bobCookie := loginCookie(t, env.handler, "bob")

	rec := requestJSON(t, env.handler, "GET", "/api/conversations", adminCookie, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("conversations = %d %s", rec.Code, rec.Body.String())
	}
	var convs struct {
		Conversations []chat.Conversation `json:"conversations"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &convs); err != nil || len(convs.Conversations) != 1 || len(convs.Conversations[0].Members) != 3 {
		t.Fatalf("conversations = %s err=%v", rec.Body.String(), err)
	}

	direct := requestJSON(t, env.handler, "POST", "/api/conversations/direct", bobCookie, map[string]int64{"user_id": env.users["carol"].ID})
	if direct.Code != http.StatusOK {
		t.Fatalf("direct = %d %s", direct.Code, direct.Body.String())
	}
	var directBody struct {
		Conversation chat.Conversation `json:"conversation"`
	}
	if err := json.Unmarshal(direct.Body.Bytes(), &directBody); err != nil || directBody.Conversation.Type != chat.ConversationDirect {
		t.Fatalf("direct body = %s", direct.Body.String())
	}
	if code := requestJSON(t, env.handler, "GET", "/api/conversations/"+strconv.FormatInt(directBody.Conversation.ID, 10)+"/messages", adminCookie, nil).Code; code != http.StatusNotFound {
		t.Fatalf("foreign history = %d", code)
	}

	reqBody := map[string]any{"body": "hello *world*", "client_key": "k-http-1"}
	rec = requestJSON(t, env.handler, "POST", "/api/conversations/1/messages", adminCookie, reqBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("send = %d %s", rec.Code, rec.Body.String())
	}
	var msgBody struct {
		Message chat.Message `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &msgBody); err != nil || msgBody.Message.ID == 0 {
		t.Fatalf("message = %s", rec.Body.String())
	}
	msgID := msgBody.Message.ID
	rec2 := requestJSON(t, env.handler, "POST", "/api/conversations/1/messages", adminCookie, reqBody)
	if rec2.Code != http.StatusOK {
		t.Fatalf("retry = %d %s", rec2.Code, rec2.Body.String())
	}
	var msgBody2 struct {
		Message chat.Message `json:"message"`
	}
	_ = json.Unmarshal(rec2.Body.Bytes(), &msgBody2)
	if msgBody2.Message.ID != msgID {
		t.Fatalf("duplicate = %d vs %d", msgBody2.Message.ID, msgID)
	}

	path := "/api/messages/" + strconv.FormatInt(msgID, 10)
	if code := requestJSON(t, env.handler, "PATCH", path, adminCookie, map[string]any{"conversation_id": 1, "body": "edited"}).Code; code != http.StatusOK {
		t.Fatalf("edit = %d", code)
	}
	if code := requestJSON(t, env.handler, "POST", path+"/reactions", bobCookie, map[string]any{"conversation_id": 1, "emoji": "👍"}).Code; code != http.StatusOK {
		t.Fatalf("reaction = %d", code)
	}
	read := requestJSON(t, env.handler, "POST", "/api/conversations/1/read", bobCookie, map[string]int64{"message_id": msgID})
	if read.Code != http.StatusOK {
		t.Fatalf("read = %d %s", read.Code, read.Body.String())
	}
	history := requestJSON(t, env.handler, "GET", "/api/conversations/1/messages?limit=1", bobCookie, nil)
	if history.Code != http.StatusOK {
		t.Fatalf("history = %d %s", history.Code, history.Body.String())
	}
	if code := requestJSON(t, env.handler, "DELETE", path+"?conversation_id=1", adminCookie, nil).Code; code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
}

func TestChatHTTPMultipartAndAuthorization(t *testing.T) {
	env := newTestHTTPEnv(t)
	adminCookie := loginCookie(t, env.handler, "admin")
	bobCookie := loginCookie(t, env.handler, "bob")
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 20)...)
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_ = writer.WriteField("body", "see image")
	_ = writer.WriteField("client_key", "multipart-1")
	part, err := writer.CreateFormFile("files", "photo.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(png); err != nil {
		t.Fatal(err)
	}
	writer.Close()
	req := httptest.NewRequest("POST", "http://example.com/api/conversations/1/messages", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("multipart send = %d %s", rec.Code, rec.Body.String())
	}
	var msgBody struct {
		Message chat.Message `json:"message"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &msgBody); err != nil || len(msgBody.Message.Attachments) != 1 || !msgBody.Message.Attachments[0].Inline {
		t.Fatalf("attachment message = %s", rec.Body.String())
	}
	att := msgBody.Message.Attachments[0]
	req = httptest.NewRequest("GET", "http://example.com/api/attachments/"+strconv.FormatInt(att.ID, 10), nil)
	req.AddCookie(bobCookie)
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Header().Get("X-Content-Type-Options") != "nosniff" || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("download = %d headers=%v", rec.Code, rec.Header())
	}
	if !bytes.Equal(rec.Body.Bytes(), png) {
		t.Fatal("downloaded bytes differ")
	}

	// Bob opens a private conversation with Carol and uploads; admin must get 404.
	direct := requestJSON(t, env.handler, "POST", "/api/conversations/direct", bobCookie, map[string]int64{"user_id": env.users["carol"].ID})
	var db struct {
		Conversation chat.Conversation `json:"conversation"`
	}
	_ = json.Unmarshal(direct.Body.Bytes(), &db)
	body.Reset()
	writer = multipart.NewWriter(&body)
	_ = writer.WriteField("body", "private")
	part, _ = writer.CreateFormFile("files", "secret.png")
	_, _ = part.Write(png)
	writer.Close()
	req = httptest.NewRequest("POST", "http://example.com/api/conversations/"+strconv.FormatInt(db.Conversation.ID, 10)+"/messages", &body)
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.AddCookie(bobCookie)
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("direct upload = %d %s", rec.Code, rec.Body.String())
	}
	var privateMsg struct {
		Message chat.Message `json:"message"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &privateMsg)
	req = httptest.NewRequest("GET", "http://example.com/api/attachments/"+strconv.FormatInt(privateMsg.Message.Attachments[0].ID, 10), nil)
	req.AddCookie(adminCookie)
	rec = httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("foreign download = %d", rec.Code)
	}
}

func TestChatHTTPOriginAndValidation(t *testing.T) {
	env := newTestHTTPEnv(t)
	adminCookie := loginCookie(t, env.handler, "admin")
	req := httptest.NewRequest("POST", "http://example.com/api/conversations/1/messages", bytes.NewBufferString(`{"body":"x"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.test")
	req.AddCookie(adminCookie)
	rec := httptest.NewRecorder()
	env.handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("origin = %d", rec.Code)
	}
	// Behind a TLS-terminating proxy r.TLS is nil, but the configured public URL
	// must still be accepted as same-origin.
	proxyReq := httptest.NewRequest("POST", "http://example.com/api/conversations/1/messages", bytes.NewBufferString(`{"body":"through proxy"}`))
	proxyReq.Header.Set("Content-Type", "application/json")
	proxyReq.Header.Set("Origin", "https://chat.example.com")
	proxyReq.AddCookie(adminCookie)
	proxyRec := httptest.NewRecorder()
	env.handler.ServeHTTP(proxyRec, proxyReq)
	if proxyRec.Code != http.StatusOK {
		t.Fatalf("proxy origin = %d %s", proxyRec.Code, proxyRec.Body.String())
	}
	if code := requestJSON(t, env.handler, "GET", "/api/conversations/notint/messages", adminCookie, nil).Code; code != http.StatusBadRequest {
		t.Fatalf("bad id = %d", code)
	}
	if code := requestJSON(t, env.handler, "GET", "/api/conversations/1/messages", nil, nil).Code; code != http.StatusUnauthorized {
		t.Fatalf("unauth = %d", code)
	}
}
