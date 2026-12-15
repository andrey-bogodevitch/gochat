package chat

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"gochat/internal/config"
)

const (
	testSocketBuffer  = 1024
	testMessageBuffer = 256
	testHistoryLimit  = 100
	testMaxMessage    = 4096
)

func testRoom() *Room {
	return NewRoom(config.Chat{
		SocketBufferSize:  testSocketBuffer,
		MessageBufferSize: testMessageBuffer,
		HistoryLimit:      testHistoryLimit,
		MaxMessageSize:    testMaxMessage,
	})
}

func TestRoomReplaysLatestHistory(t *testing.T) {
	r := testRoom()
	go r.Run()

	for i := 0; i < testHistoryLimit+5; i++ {
		r.forward <- LegacyMessage{Text: fmt.Sprintf("m%d", i), UserID: 1}
	}

	c := &client{receive: make(chan LegacyMessage, testMessageBuffer), userID: 2, room: r}
	r.join <- c
	defer func() { r.leave <- c }()

	for i := 5; i < testHistoryLimit+5; i++ {
		got := <-c.receive
		want := fmt.Sprintf("m%d", i)
		if got.Text != want || got.UserID != 1 {
			t.Fatalf("history[%d] = %+v, want %q from user 1", i-5, got, want)
		}
	}
	if got := <-c.receive; got.Text != "join" || got.UserID != 2 {
		t.Fatalf("join notice = %+v, want join from user 2", got)
	}
}

func TestRoomDoesNotBlockOnSlowClient(t *testing.T) {
	r := testRoom()
	go r.Run()

	slow := &client{receive: make(chan LegacyMessage, 1), userID: 1, room: r}
	r.join <- slow
	defer func() { r.leave <- slow }()

	done := make(chan struct{})
	go func() {
		r.forward <- LegacyMessage{Text: "while slow"}
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("forwarding blocked on a slow client")
	}
}

func TestReadIgnoresClientUserID(t *testing.T) {
	r := testRoom()
	go r.Run()

	srv := httptest.NewServer(r)
	defer srv.Close()

	socket, _, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer socket.Close()

	if err := socket.WriteMessage(websocket.TextMessage, []byte(`{"text":"hi","user_id":20000}`)); err != nil {
		t.Fatal(err)
	}
	if err := socket.SetReadDeadline(time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}

	for {
		_, data, err := socket.ReadMessage()
		if err != nil {
			t.Fatal(err)
		}
		var msg LegacyMessage
		if err := json.Unmarshal(data, &msg); err != nil {
			t.Fatal(err)
		}
		if msg.Text != "hi" {
			continue // skip the join notice
		}
		if msg.UserID == 20000 || msg.UserID < 1 || msg.UserID > 10000 {
			t.Fatalf("message user ID = %d, want server-assigned ID", msg.UserID)
		}
		return
	}
}
