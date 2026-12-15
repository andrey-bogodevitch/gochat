package auth

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type fakeRepo struct {
	mu       sync.Mutex
	nextID   int64
	users    map[int64]*User
	hashes   map[int64][]byte
	invites  map[int64]*Invite
	sessions map[string]*Session
}

func newFakeRepo() *fakeRepo {
	return &fakeRepo{
		nextID:   1,
		users:    map[int64]*User{},
		hashes:   map[int64][]byte{},
		invites:  map[int64]*Invite{},
		sessions: map[string]*Session{},
	}
}

func (f *fakeRepo) RegisterWithInvite(ctx context.Context, inviteHash, passwordHash []byte, login, displayName string, now time.Time) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var inv *Invite
	for _, candidate := range f.invites {
		if string(candidate.TokenHash) == string(inviteHash) {
			inv = candidate
		}
	}
	if inv == nil || inv.UsedAt != nil || inv.RevokedAt != nil || !now.Before(inv.ExpiresAt) {
		return User{}, ErrInvalidInvite
	}
	for _, u := range f.users {
		if u.Login == login {
			return User{}, ErrValidation
		}
	}
	id := f.nextID
	f.nextID++
	u := User{ID: id, Login: login, DisplayName: displayName, Role: RoleUser, Active: true, CreatedAt: now}
	f.users[id] = &u
	f.hashes[id] = append([]byte(nil), passwordHash...)
	inv.UsedBy = &id
	inv.UsedAt = &now
	return u, nil
}

func (f *fakeRepo) CreateInitialAdmin(ctx context.Context, login, displayName string, passwordHash []byte) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.users) > 0 {
		return User{}, ErrAlreadyInitialized
	}
	id := f.nextID
	f.nextID++
	now := time.Now().UTC()
	u := User{ID: id, Login: login, DisplayName: displayName, Role: RoleAdmin, Active: true, CreatedAt: now}
	f.users[id] = &u
	f.hashes[id] = append([]byte(nil), passwordHash...)
	return u, nil
}

func (f *fakeRepo) CreateSession(ctx context.Context, session Session) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	copySession := session
	f.sessions[string(session.TokenHash)] = &copySession
	return nil
}

func (f *fakeRepo) SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (Session, User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.sessions[string(tokenHash)]
	if s == nil || s.RevokedAt != nil || !now.Before(s.ExpiresAt) {
		return Session{}, User{}, ErrInvalidCredentials
	}
	u := f.users[s.UserID]
	if u == nil || !u.Active {
		return Session{}, User{}, ErrInvalidCredentials
	}
	return *s, *u, nil
}

func (f *fakeRepo) RevokeSession(ctx context.Context, tokenHash []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if s := f.sessions[string(tokenHash)]; s != nil {
		now := time.Now().UTC()
		s.RevokedAt = &now
	}
	return nil
}

func (f *fakeRepo) RevokeOtherSessions(ctx context.Context, userID int64, exceptTokenHash []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := time.Now().UTC()
	for key, s := range f.sessions {
		if s.UserID == userID && key != string(exceptTokenHash) {
			s.RevokedAt = &now
		}
	}
	return nil
}

func (f *fakeRepo) UpdatePasswordAndRevokeSessions(ctx context.Context, userID int64, passwordHash, exceptTokenHash []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.hashes[userID] = append([]byte(nil), passwordHash...)
	now := time.Now().UTC()
	for key, s := range f.sessions {
		if s.UserID == userID && key != string(exceptTokenHash) {
			s.RevokedAt = &now
		}
	}
	return nil
}

func (f *fakeRepo) CreateInvite(ctx context.Context, invite Invite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	id := f.nextID
	f.nextID++
	invite.ID = id
	copyInvite := invite
	f.invites[id] = &copyInvite
	return nil
}

func (f *fakeRepo) ListInvites(ctx context.Context) ([]Invite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]Invite, 0, len(f.invites))
	for _, inv := range f.invites {
		out = append(out, *inv)
	}
	return out, nil
}

func (f *fakeRepo) RevokeInvite(ctx context.Context, inviteID int64, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	inv := f.invites[inviteID]
	if inv == nil {
		return ErrNotFound
	}
	if inv.UsedAt != nil {
		return ErrValidation
	}
	inv.RevokedAt = &now
	return nil
}

func (f *fakeRepo) ListUsers(ctx context.Context) ([]User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]User, 0, len(f.users))
	for _, u := range f.users {
		out = append(out, *u)
	}
	return out, nil
}

func (f *fakeRepo) UserByID(ctx context.Context, userID int64) (User, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	u := f.users[userID]
	if u == nil {
		return User{}, ErrNotFound
	}
	return *u, nil
}

func (f *fakeRepo) UserByLogin(ctx context.Context, normalizedLogin string) (User, []byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for id, u := range f.users {
		if u.Login == normalizedLogin {
			return *u, append([]byte(nil), f.hashes[id]...), nil
		}
	}
	return User{}, nil, ErrNotFound
}

func (f *fakeRepo) DeactivateUser(ctx context.Context, actorID, targetID int64, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	actor := f.users[actorID]
	target := f.users[targetID]
	if actor == nil || actor.Role != RoleAdmin || !actor.Active {
		return ErrForbidden
	}
	if target == nil {
		return ErrNotFound
	}
	if actorID == targetID {
		return ErrForbidden
	}
	if target.Role == RoleAdmin && target.Active {
		activeAdmins := 0
		for _, u := range f.users {
			if u.Role == RoleAdmin && u.Active {
				activeAdmins++
			}
		}
		if activeAdmins <= 1 {
			return ErrForbidden
		}
	}
	target.Active = false
	for _, s := range f.sessions {
		if s.UserID == targetID {
			s.RevokedAt = &now
		}
	}
	return nil
}

func testService(repo Repository) *Service {
	return NewService(repo, nil, ServiceConfig{SessionTTL: 30 * 24 * time.Hour, InviteTTL: 7 * 24 * time.Hour})
}

func TestServiceRegistrationAndLogin(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := testService(repo)
	admin, err := svc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if admin.Role != RoleAdmin || !admin.Active {
		t.Fatalf("admin = %+v", admin)
	}
	if _, err := svc.BootstrapAdmin(ctx, "admin2", "Admin2", "correct horse battery"); !errors.Is(err, ErrAlreadyInitialized) {
		t.Fatalf("second bootstrap err = %v", err)
	}

	inv, rawInvite, err := svc.CreateInvite(ctx, admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	if rawInvite == "" || inv.ID == 0 || inv.State != InviteActive {
		t.Fatalf("invite = %+v raw=%q", inv, rawInvite)
	}
	if _, _, _, err := svc.Register(ctx, "wrong", "alice", "Alice", "very long password"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("bad invite err = %v", err)
	}
	token, alice, _, err := svc.Register(ctx, rawInvite, "Alice_1", "Alice", "very long password")
	if err != nil {
		t.Fatal(err)
	}
	if token == "" || alice.Login != "alice_1" || alice.Role != RoleUser {
		t.Fatalf("registered = %+v token=%q", alice, token)
	}
	if _, _, _, err := svc.Register(ctx, rawInvite, "bob", "Bob", "very long password"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("reused invite err = %v", err)
	}
	if _, _, err := svc.CreateInvite(ctx, alice.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin invite err = %v", err)
	}
	sessionToken, logged, _, err := svc.Login(ctx, "ALICE_1", "very long password")
	if err != nil || sessionToken == "" || logged.ID != alice.ID {
		t.Fatalf("login = %+v token=%q err=%v", logged, sessionToken, err)
	}
	if _, _, _, err := svc.Login(ctx, "alice_1", "wrong password"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password err = %v", err)
	}
	got, err := svc.Authenticate(ctx, token)
	if err != nil || got.ID != alice.ID {
		t.Fatalf("authenticate = %+v err=%v", got, err)
	}
}

func TestServiceSessionsAndPasswordChange(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	svc := testService(repo)
	admin, _ := svc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	s1, _, _, _ := svc.Login(ctx, "admin", "correct horse battery")
	s2, _, _, _ := svc.Login(ctx, "admin", "correct horse battery")
	if err := svc.ChangePassword(ctx, admin.ID, s1, "correct horse battery", "another long password"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, s1); err != nil {
		t.Fatalf("current session revoked: %v", err)
	}
	if _, err := svc.Authenticate(ctx, s2); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("other session alive: %v", err)
	}
	if _, _, _, err := svc.Login(ctx, "admin", "correct horse battery"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("old password still works")
	}
	if err := svc.Logout(ctx, s1); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, s1); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatal("logged out session alive")
	}
}

type noteRecorder struct {
	ids    []int64
	hashes []string
}

func (n *noteRecorder) DisconnectUser(userID int64) { n.ids = append(n.ids, userID) }
func (n *noteRecorder) DisconnectSession(hash []byte) {
	n.hashes = append(n.hashes, string(hash))
}

func TestServiceRevokesNotifiedSessions(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	notifier := &noteRecorder{}
	svc := NewService(repo, notifier, ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})
	admin, _ := svc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	s1, _, _, _ := svc.Login(ctx, "admin", "correct horse battery")
	s2, _, _, _ := svc.Login(ctx, "admin", "correct horse battery")
	if err := svc.Logout(ctx, s1); err != nil {
		t.Fatal(err)
	}
	if len(notifier.hashes) != 1 || notifier.hashes[0] == "" {
		t.Fatalf("logout notifications = %+v", notifier.hashes)
	}
	if err := svc.ChangePassword(ctx, admin.ID, s2, "correct horse battery", "another long password"); err != nil {
		t.Fatal(err)
	}
	if len(notifier.ids) != 1 || notifier.ids[0] != admin.ID {
		t.Fatalf("password change user notifications = %+v", notifier.ids)
	}
}

func TestServiceAdministration(t *testing.T) {
	ctx := context.Background()
	repo := newFakeRepo()
	notifier := &noteRecorder{}
	svc := NewService(repo, notifier, ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})
	admin, _ := svc.BootstrapAdmin(ctx, "admin", "Admin", "correct horse battery")
	_, raw, _ := svc.CreateInvite(ctx, admin.ID)
	_, user, _, _ := svc.Register(ctx, raw, "bob", "Bob", "correct horse battery")
	inv, revokedRaw, _ := svc.CreateInvite(ctx, admin.ID)
	if err := svc.DeactivateUser(ctx, admin.ID, admin.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("self deactivate err = %v", err)
	}
	if err := svc.DeactivateUser(ctx, user.ID, admin.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-admin deactivate err = %v", err)
	}
	if err := svc.DeactivateUser(ctx, admin.ID, user.ID); err != nil {
		t.Fatal(err)
	}
	if len(notifier.ids) != 1 || notifier.ids[0] != user.ID {
		t.Fatalf("notified = %v", notifier.ids)
	}
	if err := svc.RevokeInvite(ctx, admin.ID, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := svc.Register(ctx, revokedRaw, "carol", "Carol", "correct horse battery"); !errors.Is(err, ErrInvalidInvite) {
		t.Fatalf("revoked invite err = %v", err)
	}
	users, err := svc.ListUsers(ctx, admin.ID)
	if err != nil || len(users) != 2 {
		t.Fatalf("users = %+v err=%v", users, err)
	}
}
