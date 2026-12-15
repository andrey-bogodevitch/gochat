package chat_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gochat/internal/chat"
)

func TestLocalFileStoreValidation(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	fs, err := chat.NewLocalFileStore(root, 64)
	if err != nil {
		t.Fatal(err)
	}
	png := append([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}, make([]byte, 16)...)
	a, err := fs.Save(ctx, 1, "../../evil\x00.png", bytes.NewReader(png))
	if err != nil {
		t.Fatal(err)
	}
	if !a.Inline || a.MIME != "image/png" || a.Name != "evil.png" || a.Size != int64(len(png)) || a.StorageKey == "" || a.SHA256 == "" {
		t.Fatalf("saved = %+v", a)
	}
	if strings.ContainsAny(a.StorageKey, `/\.`) {
		t.Fatalf("unsafe key = %q", a.StorageKey)
	}
	reader, err := fs.Open(ctx, a.StorageKey)
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	if err := fs.Delete(ctx, a.StorageKey); err != nil {
		t.Fatal(err)
	}
	if _, err := fs.Open(ctx, a.StorageKey); !os.IsNotExist(err) {
		t.Fatalf("deleted open err = %v", err)
	}

	svg := []byte(`<svg><script>x</script></svg>`)
	b, err := fs.Save(ctx, 1, "logo.svg", bytes.NewReader(svg))
	if err != nil {
		t.Fatal(err)
	}
	if b.Inline || b.MIME == "image/svg+xml" && b.Inline {
		t.Fatalf("svg saved inline: %+v", b)
	}
	if _, err := fs.Save(ctx, 1, "huge.bin", bytes.NewReader(make([]byte, 65))); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("oversize err = %v", err)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".upload-") {
			t.Fatalf("temp file left behind: %s", entry.Name())
		}
	}
}

func TestAttachmentAuthorizationAndQuota(t *testing.T) {
	ctx := context.Background()
	svc0, repo, pub, admin, bob, carol := testService(t)
	_ = svc0
	root := t.TempDir()
	fs, err := chat.NewLocalFileStore(root, 1024)
	if err != nil {
		t.Fatal(err)
	}
	svc := chat.NewService(repo, pub, fs, chat.Limits{
		PageSize: 50, MaxMessageBytes: 4096, MaxFilesPerMessage: 5,
		MaxFileSize: 1024, UserQuota: 16, TypingTimeout: 5 * time.Second,
	})
	payload := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 1, 2, 3, 4}
	att, err := fs.Save(ctx, admin.ID, "pic.png", bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	msg, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Attachments: []chat.Attachment{att}})
	if err != nil {
		t.Fatal(err)
	}
	if len(msg.Attachments) != 1 || !msg.Attachments[0].Inline {
		t.Fatalf("message attachments = %+v", msg.Attachments)
	}
	got, reader, err := svc.OpenAttachment(ctx, bob.ID, msg.Attachments[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	reader.Close()
	if got.ID != msg.Attachments[0].ID {
		t.Fatalf("attachment = %+v", got)
	}

	direct, err := repo.DirectConversation(ctx, bob.ID, carol.ID)
	if err != nil {
		t.Fatal(err)
	}
	att2, _ := fs.Save(ctx, bob.ID, "private.png", bytes.NewReader(payload))
	directMsg, err := svc.CreateMessage(ctx, bob.ID, direct.ID, chat.MessageInput{Attachments: []chat.Attachment{att2}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.OpenAttachment(ctx, admin.ID, directMsg.Attachments[0].ID); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("foreign attachment err = %v", err)
	}
	if _, err := svc.DeleteMessage(ctx, bob.ID, direct.ID, directMsg.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.OpenAttachment(ctx, carol.ID, directMsg.Attachments[0].ID); !errors.Is(err, chat.ErrNotFound) {
		t.Fatalf("deleted attachment err = %v", err)
	}
	if _, err := fs.Open(ctx, att2.StorageKey); !os.IsNotExist(err) {
		t.Fatalf("deleted attachment file still exists: %v", err)
	}

	att3, _ := fs.Save(ctx, admin.ID, "second.png", bytes.NewReader(payload))
	if _, err := svc.CreateMessage(ctx, admin.ID, 1, chat.MessageInput{Attachments: []chat.Attachment{att3}}); !errors.Is(err, chat.ErrValidation) {
		t.Fatalf("quota err = %v", err)
	}
	if _, err := fs.Open(ctx, att3.StorageKey); !os.IsNotExist(err) {
		t.Fatalf("rejected upload left on disk: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "..")); err != nil {
		t.Fatal(err)
	}
}
