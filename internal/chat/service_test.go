package chat_test

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"gochat/internal/auth"
	"gochat/internal/chat"
	"gochat/internal/store"
)

type capturePublisher struct {
	mu     sync.Mutex
	events []chat.Event
}

func (p *capturePublisher) Publish(ctx context.Context, event chat.Event, recipients []int64) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.events = append(p.events, event)
	return nil
}

func (p *capturePublisher) count(kind chat.EventType) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	n := 0
	for _, e := range p.events {
		if e.Type == kind {
			n++
		}
	}
	return n
}

func testService(t *testing.T) (*chat.Service, *store.ChatRepo, *capturePublisher, auth.User, auth.User, auth.User) {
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
	_, raw, _ := authSvc.CreateInvite(ctx, admin.ID)
	_, bob, _, err := authSvc.Register(ctx, raw, "bob", "Bob", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	_, raw2, _ := authSvc.CreateInvite(ctx, admin.ID)
	_, carol, _, err := authSvc.Register(ctx, raw2, "carol", "Carol", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	repo := store.NewChatRepo(db)
	pub := &capturePublisher{}
	svc := chat.NewService(repo, pub, nil, chat.Limits{
		PageSize: 50, MaxMessageBytes: 4096, MaxFilesPerMessage: 5,
		MaxFileSize: 10 << 20, UserQuota: 1 << 30, TypingTimeout: 5 * time.Second,
	})
	return svc, repo, pub, admin, bob, carol
}

func TestMessageServiceCommands(t *testing.T) {
	ctx := context.Background()
	svc, repo, pub, admin, bob, carol := testService(t)

	msg, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if msg.ID == 0 || msg.Body != "hello" || pub.count(chat.EventMessageCreated) != 1 {
		t.Fatalf("created = %+v events=%d", msg, pub.count(chat.EventMessageCreated))
	}
	if _, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "  "}); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("blank body err = %v", err)
	}
	big := make([]byte, 4097)
	for i := range big {
		big[i] = 'a'
	}
	if _, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: string(big)}); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("oversize body err = %v", err)
	}

	direct, err := repo.DirectConversation(ctx, bob.ID, carol.ID)
	if err != nil {
		t.Fatal(err)
	}
	directMsg, err := svc.CreateMessage(ctx, bob.ID, direct.ID, chat.MessageInput{Body: "private"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "bad reply", ReplyToID: &directMsg.ID}); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("cross-conversation reply err = %v", err)
	}
	if _, err := svc.CreateMessage(ctx, admin.ID, direct.ID, chat.MessageInput{Body: "intrude"}); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("foreign conversation err = %v", err)
	}

	if _, err := svc.UpdateMessage(ctx, bob.ID, 1, msg.ID, "hijack"); !errors.Is(err, chat.ErrForbidden) {
		t.Fatalf("foreign edit err = %v", err)
	}
	edited, err := svc.UpdateMessage(ctx, admin.ID, 1, msg.ID, "edited")
	if err != nil {
		t.Fatal(err)
	}
	if edited.EditedAt == nil || edited.Body != "edited" || pub.count(chat.EventMessageUpdated) != 1 {
		t.Fatalf("edited = %+v events=%d", edited, pub.count(chat.EventMessageUpdated))
	}

	reacted, err := svc.AddReaction(ctx, bob.ID, 1, msg.ID, "👍")
	if err != nil {
		t.Fatal(err)
	}
	if len(reacted.Reactions) != 1 || reacted.Reactions[0].UserID != bob.ID {
		t.Fatalf("reacted = %+v", reacted)
	}
	if _, err := svc.AddReaction(ctx, bob.ID, 1, msg.ID, "👍"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.AddReaction(ctx, bob.ID, 1, msg.ID, ""); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("empty reaction err = %v", err)
	}
	removed, err := svc.RemoveReaction(ctx, bob.ID, 1, msg.ID, "👍")
	if err != nil || len(removed.Reactions) != 0 || pub.count(chat.EventReactionRemoved) != 1 {
		t.Fatalf("removed = %+v err=%v", removed, err)
	}

	deleted, err := svc.DeleteMessage(ctx, admin.ID, 1, msg.ID)
	if err != nil {
		t.Fatal(err)
	}
	if deleted.DeletedAt == nil || deleted.Body != "" || pub.count(chat.EventMessageDeleted) != 1 {
		t.Fatalf("deleted = %+v events=%d", deleted, pub.count(chat.EventMessageDeleted))
	}
	if _, err := svc.UpdateMessage(ctx, admin.ID, 1, msg.ID, "resurrect"); !errors.Is(err, chat.ErrConflict) {
		t.Fatalf("edit deleted err = %v", err)
	}
	if _, err := svc.AddReaction(ctx, bob.ID, 1, msg.ID, "x"); !errors.Is(err, chat.ErrConflict) {
		t.Fatalf("react deleted err = %v", err)
	}
	if _, err := svc.AddReaction(ctx, admin.ID, direct.ID, directMsg.ID, "x"); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("foreign reaction err = %v", err)
	}
}

func TestMessageIdempotency(t *testing.T) {
	ctx := context.Background()
	svc, _, pub, admin, bob, _ := testService(t)
	before := pub.count(chat.EventMessageCreated)
	first, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "same", ClientKey: "key-1"})
	if err != nil {
		t.Fatal(err)
	}
	second, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "same", ClientKey: "key-1"})
	if err != nil {
		t.Fatal(err)
	}
	if first.ID != second.ID || pub.count(chat.EventMessageCreated) != before+1 {
		t.Fatalf("first=%+v second=%+v events=%d", first, second, pub.count(chat.EventMessageCreated))
	}
	if _, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "changed", ClientKey: "key-1"}); !errors.Is(err, chat.ErrConflict) {
		t.Fatalf("conflicting replay err = %v", err)
	}
	direct, err := svc.DirectConversation(ctx, admin.ID, bob.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateMessage(ctx, admin.ID, direct.ID, chat.MessageInput{Body: "same", ClientKey: "key-1"}); !errors.Is(err, chat.ErrConflict) {
		t.Fatalf("cross-conversation replay err = %v", err)
	}
	if pub.count(chat.EventMessageCreated) != before+1 {
		t.Fatalf("replay published an event")
	}
}

func TestConcurrentIdempotency(t *testing.T) {
	ctx := context.Background()
	svc, _, pub, admin, _, _ := testService(t)
	var wg sync.WaitGroup
	results := make(chan chat.Message, 2)
	errs := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			msg, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "once", ClientKey: "concurrent-key"})
			results <- msg
			errs <- err
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var ids []int64
	for msg := range results {
		ids = append(ids, msg.ID)
	}
	if len(ids) != 2 || ids[0] != ids[1] {
		t.Fatalf("ids = %v", ids)
	}
	if pub.count(chat.EventMessageCreated) != 1 {
		t.Fatalf("events = %d", pub.count(chat.EventMessageCreated))
	}
}

func TestMarkReadPublishesAndNoRollbackEvent(t *testing.T) {
	ctx := context.Background()
	svc, _, pub, admin, bob, _ := testService(t)
	msg, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "read me"})
	if err != nil {
		t.Fatal(err)
	}
	createdEvents := pub.count(chat.EventMessageCreated)
	if _, err := svc.MarkRead(ctx, bob.ID, 1, 999999); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("bad mark err = %v", err)
	}
	if pub.count(chat.EventReadUpdated) != 0 {
		t.Fatal("rollback published read event")
	}
	marker, err := svc.MarkRead(ctx, bob.ID, 1, msg.ID)
	if err != nil || marker.LastReadMessageID != msg.ID || pub.count(chat.EventReadUpdated) != 1 {
		t.Fatalf("marker = %+v err=%v events=%d", marker, err, pub.count(chat.EventReadUpdated))
	}
	if pub.count(chat.EventMessageCreated) != createdEvents {
		t.Fatal("read published unrelated message event")
	}
}

func TestPaginationUsesConfiguredPageSize(t *testing.T) {
	ctx := context.Background()
	svc, _, _, admin, bob, _ := testService(t)
	for i := 0; i < 3; i++ {
		if _, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Body: "m"}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := svc.History(ctx, bob.ID, 1, nil, 0)
	if err != nil || len(page.Messages) != 3 || page.NextBefore != nil {
		t.Fatalf("page = %+v err=%v", page, err)
	}
}
