package store

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"gochat/internal/auth"
)

func openAuthTest(t *testing.T) (*DB, *AuthRepo) {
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
	return db, NewAuthRepo(db)
}

func TestSQLiteAuthRepository(t *testing.T) {
	ctx := context.Background()
	_, repo := openAuthTest(t)
	svc := auth.NewService(repo, nil, auth.ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})

	admin, err := svc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.BootstrapAdmin(ctx, "second", "Second", "correct horse battery"); !errors.Is(err, auth.ErrAlreadyInitialized) {
		t.Fatalf("second bootstrap = %v", err)
	}

	inv, raw, err := svc.CreateInvite(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if inv.ID == 0 || inv.State != auth.InviteActive {
		t.Fatalf("invite = %+v", inv)
	}
	invites, err := svc.ListInvites(ctx, admin.ID)
	if err != nil || len(invites) != 1 || len(invites[0].TokenHash) == 0 || string(invites[0].TokenHash) == raw {
		t.Fatalf("invites = %+v err=%v", invites, err)
	}

	sess, user, _, err := svc.Register(ctx, raw, "bob", "Bob", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if user.Login != "bob" || user.Role != auth.RoleUser {
		t.Fatalf("user = %+v", user)
	}
	if _, _, _, err := svc.Register(ctx, raw, "carol", "Carol", "correct horse battery"); !errors.Is(err, auth.ErrInvalidInvite) {
		t.Fatalf("reused invite = %v", err)
	}
	if _, _, _, err := svc.Login(ctx, "bob", "wrong password!"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong login = %v", err)
	}
	secondSession, _, _, err := svc.Login(ctx, "boB", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, sess); err != nil {
		t.Fatalf("first session: %v", err)
	}
	if err := svc.ChangePassword(ctx, user.ID, sess, "correct horse battery", "another long password"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, sess); err != nil {
		t.Fatalf("current session after password change: %v", err)
	}
	if _, err := svc.Authenticate(ctx, secondSession); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("other session after password change: %v", err)
	}

	inv2, raw2, err := svc.CreateInvite(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.RevokeInvite(ctx, admin.ID, inv2.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.Register(ctx, raw2, "carol", "Carol", "correct horse battery"); !errors.Is(err, auth.ErrInvalidInvite) {
		t.Fatalf("revoked invite = %v", err)
	}
	if err := svc.DeactivateUser(ctx, admin.ID, admin.ID); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("self deactivate = %v", err)
	}
	if err := svc.DeactivateUser(ctx, admin.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeactivateUser(ctx, admin.ID, admin.ID); !errors.Is(err, auth.ErrForbidden) {
		t.Fatalf("last admin deactivate = %v", err)
	}
}

func TestSQLiteSessionExpiry(t *testing.T) {
	ctx := context.Background()
	_, repo := openAuthTest(t)
	now := time.Now().UTC()
	admin, err := repo.CreateInitialAdmin(ctx, "admin", "Admin", []byte("hash"))
	if err != nil {
		t.Fatal(err)
	}
	tokenHash := []byte("expired-hash")
	if err := repo.CreateSession(ctx, auth.Session{TokenHash: tokenHash, UserID: admin.ID, CreatedAt: now.Add(-2 * time.Hour), ExpiresAt: now.Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := repo.SessionUser(ctx, tokenHash, now); err == nil {
		t.Fatal("expired session accepted")
	}
}
