package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gochat/internal/auth"
	"gochat/internal/chat"
)

func openChatTest(t *testing.T) (*DB, *AuthRepo, *ChatRepo) {
	t.Helper()
	ctx := context.Background()
	db, err := Open(ctx, filepath.Join(t.TempDir(), "chat.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	return db, NewAuthRepo(db), NewChatRepo(db)
}

func seedUsers(t *testing.T, authRepo *AuthRepo) (auth.User, auth.User, auth.User) {
	t.Helper()
	ctx := context.Background()
	authSvc := auth.NewService(authRepo, nil, auth.ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})
	admin, err := authSvc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	_, raw, err := authSvc.CreateInvite(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, bob, _, err := authSvc.Register(ctx, raw, "bob", "Bob", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	_, raw2, err := authSvc.CreateInvite(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, carol, _, err := authSvc.Register(ctx, raw2, "carol", "Carol", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	return admin, bob, carol
}

func TestSQLiteConversations(t *testing.T) {
	ctx := context.Background()
	_, authRepo, chatRepo := openChatTest(t)
	admin, bob, carol := seedUsers(t, authRepo)

	convs, err := chatRepo.Conversations(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(convs) != 1 || convs[0].Type != chat.ConversationGeneral || len(convs[0].Members) != 3 {
		t.Fatalf("general conversations = %+v", convs)
	}
	general := convs[0]

	direct, err := chatRepo.DirectConversation(ctx, bob.ID, carol.ID)
	if err != nil {
		t.Fatal(err)
	}
	again, err := chatRepo.DirectConversation(ctx, carol.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if direct.ID != again.ID || direct.Type != chat.ConversationDirect {
		t.Fatalf("direct = %+v again = %+v", direct, again)
	}
	if _, err := chatRepo.DirectConversation(ctx, bob.ID, bob.ID); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("self direct err = %v", err)
	}
	if _, err := chatRepo.Conversation(ctx, admin.ID, direct.ID); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("private conversation visible: %v", err)
	}
	if _, err := chatRepo.Conversation(ctx, bob.ID, direct.ID); err != nil {
		t.Fatalf("member conversation: %v", err)
	}
	if _, err := chatRepo.Conversation(ctx, bob.ID, general.ID); err != nil {
		t.Fatal(err)
	}
	if err := authRepo.DeactivateUser(ctx, admin.ID, bob.ID, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := chatRepo.CreateMessage(ctx, carol.ID, direct.ID, chat.MessageInput{Body: "blocked"}, "", 0, time.Now().UTC()); !errors.Is(err, chat.ErrForbidden) {
		t.Fatalf("message to deactivated direct peer err = %v", err)
	}
}

func TestSQLiteHistoryPagination(t *testing.T) {
	ctx := context.Background()
	_, authRepo, chatRepo := openChatTest(t)
	admin, bob, _ := seedUsers(t, authRepo)
	general := chat.Conversation{ID: 1}
	now := time.Now().UTC()
	for i := 0; i < 5; i++ {
		msg, _, _, err := chatRepo.CreateMessage(ctx, admin.ID, general.ID, chat.MessageInput{Body: "m" + string(rune('0'+i))}, "", 0, now.Add(time.Duration(i)*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		if msg.ID == 0 {
			t.Fatal("missing message id")
		}
	}
	page1, err := chatRepo.History(ctx, bob.ID, general.ID, nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page1.Messages) != 2 || page1.Messages[0].Body != "m4" || page1.Messages[1].Body != "m3" || page1.NextBefore == nil {
		t.Fatalf("page1 = %+v", page1)
	}
	page2, err := chatRepo.History(ctx, bob.ID, general.ID, page1.NextBefore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page2.Messages) != 2 || page2.Messages[0].Body != "m2" || page2.Messages[1].Body != "m1" {
		t.Fatalf("page2 = %+v", page2)
	}
	page3, err := chatRepo.History(ctx, bob.ID, general.ID, page2.NextBefore, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(page3.Messages) != 1 || page3.Messages[0].Body != "m0" || page3.NextBefore != nil {
		t.Fatalf("page3 = %+v", page3)
	}
	if _, err := chatRepo.History(ctx, admin.ID, 9999, nil, 50); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("foreign history = %v", err)
	}
}

func TestSQLiteReadMarkers(t *testing.T) {
	ctx := context.Background()
	_, authRepo, chatRepo := openChatTest(t)
	admin, bob, _ := seedUsers(t, authRepo)
	now := time.Now().UTC()
	msg, _, _, err := chatRepo.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "hello"}, "", 0, now)
	if err != nil {
		t.Fatal(err)
	}
	msg2, _, _, err := chatRepo.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "world"}, "", 0, now.Add(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	convs, err := chatRepo.Conversations(ctx, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if convs[0].UnreadCount != 2 {
		t.Fatalf("unread = %+v", convs[0])
	}
	marker, err := chatRepo.MarkRead(ctx, bob.ID, 1, msg2.ID)
	if err != nil {
		t.Fatal(err)
	}
	if marker.LastReadMessageID != msg2.ID {
		t.Fatalf("marker = %+v", marker)
	}
	marker, err = chatRepo.MarkRead(ctx, bob.ID, 1, msg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if marker.LastReadMessageID != msg2.ID {
		t.Fatalf("marker regressed = %+v", marker)
	}
	convs, _ = chatRepo.Conversations(ctx, bob.ID)
	if convs[0].UnreadCount != 0 {
		t.Fatalf("unread after read = %+v", convs[0])
	}
	if _, err := chatRepo.MarkRead(ctx, bob.ID, 1, 99999); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("unknown message read = %v", err)
	}
	markers, err := chatRepo.ReadMarkers(ctx, admin.ID)
	if err != nil || len(markers) < 3 {
		t.Fatalf("markers = %+v err=%v", markers, err)
	}
}
