package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

var loginPattern = regexp.MustCompile(`^[a-zA-Z0-9_.-]{3,32}$`)

type Service struct {
	repo     Repository
	notifier RevocationNotifier
	cfg      ServiceConfig
	now      func() time.Time
}

func NewService(repo Repository, notifier RevocationNotifier, cfg ServiceConfig) *Service {
	return &Service{repo: repo, notifier: notifier, cfg: cfg, now: time.Now}
}

func normalizeLogin(login string) string {
	return strings.ToLower(strings.TrimSpace(login))
}

func validateLogin(login string) error {
	if !loginPattern.MatchString(login) {
		return ErrValidation
	}
	return nil
}

func validateDisplayName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 80 {
		return "", ErrValidation
	}
	return name, nil
}

func validatePassword(password string) error {
	n := utf8.RuneCountInString(password)
	if n < 12 || len(password) > 72 {
		return ErrValidation
	}
	return nil
}

func newToken() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func hashToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return append([]byte(nil), sum[:]...)
}

func (s *Service) InviteState(inv Invite) InviteState {
	if inv.RevokedAt != nil {
		return InviteRevoked
	}
	if inv.UsedAt != nil {
		return InviteUsed
	}
	if !s.now().UTC().Before(inv.ExpiresAt) {
		return InviteExpired
	}
	return InviteActive
}

func (s *Service) newSession(ctx context.Context, userID int64) (string, User, time.Time, error) {
	raw, err := newToken()
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	now := s.now().UTC()
	expires := now.Add(s.cfg.SessionTTL)
	if err := s.repo.CreateSession(ctx, Session{
		TokenHash: hashToken(raw), UserID: userID, CreatedAt: now, ExpiresAt: expires,
	}); err != nil {
		return "", User{}, time.Time{}, err
	}
	user, err := s.repo.UserByID(ctx, userID)
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	return raw, user, expires, nil
}

func (s *Service) Register(ctx context.Context, inviteToken, login, displayName, password string) (string, User, time.Time, error) {
	if strings.TrimSpace(inviteToken) == "" {
		return "", User{}, time.Time{}, ErrInvalidInvite
	}
	login = normalizeLogin(login)
	if err := validateLogin(login); err != nil {
		return "", User{}, time.Time{}, err
	}
	name, err := validateDisplayName(displayName)
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	if err := validatePassword(password); err != nil {
		return "", User{}, time.Time{}, err
	}
	passwordHash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	user, err := s.repo.RegisterWithInvite(ctx, hashToken(inviteToken), passwordHash, login, name, s.now().UTC())
	if err != nil {
		return "", User{}, time.Time{}, err
	}
	return s.newSession(ctx, user.ID)
}

func (s *Service) Login(ctx context.Context, login, password string) (string, User, time.Time, error) {
	login = normalizeLogin(login)
	if validateLogin(login) != nil || password == "" {
		return "", User{}, time.Time{}, ErrInvalidCredentials
	}
	user, passwordHash, err := s.repo.UserByLogin(ctx, login)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", User{}, time.Time{}, ErrInvalidCredentials
		}
		return "", User{}, time.Time{}, err
	}
	if !user.Active || bcrypt.CompareHashAndPassword(passwordHash, []byte(password)) != nil {
		return "", User{}, time.Time{}, ErrInvalidCredentials
	}
	return s.newSession(ctx, user.ID)
}

func (s *Service) Authenticate(ctx context.Context, rawSessionToken string) (User, error) {
	user, _, err := s.AuthenticateSession(ctx, rawSessionToken)
	return user, err
}

func (s *Service) AuthenticateSession(ctx context.Context, rawSessionToken string) (User, Session, error) {
	if strings.TrimSpace(rawSessionToken) == "" {
		return User{}, Session{}, ErrInvalidCredentials
	}
	session, user, err := s.repo.SessionUser(ctx, hashToken(rawSessionToken), s.now().UTC())
	if err != nil {
		if errors.Is(err, ErrNotFound) || errors.Is(err, ErrValidation) || errors.Is(err, ErrInvalidCredentials) {
			return User{}, Session{}, ErrInvalidCredentials
		}
		return User{}, Session{}, err
	}
	if !user.Active {
		return User{}, Session{}, ErrInvalidCredentials
	}
	return user, session, nil
}

func (s *Service) Logout(ctx context.Context, rawSessionToken string) error {
	if strings.TrimSpace(rawSessionToken) == "" {
		return nil
	}
	hash := hashToken(rawSessionToken)
	err := s.repo.RevokeSession(ctx, hash)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if notifier, ok := s.notifier.(interface{ DisconnectSession(tokenHash []byte) }); ok {
		notifier.DisconnectSession(hash)
	}
	return nil
}

func (s *Service) ChangePassword(ctx context.Context, userID int64, currentRawToken, oldPassword, newPassword string) error {
	current, err := s.Authenticate(ctx, currentRawToken)
	if err != nil || current.ID != userID {
		return ErrInvalidCredentials
	}
	if err := validatePassword(newPassword); err != nil {
		return err
	}
	_, oldHash, err := s.repo.UserByLogin(ctx, current.Login)
	if err != nil {
		return ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword(oldHash, []byte(oldPassword)) != nil {
		return ErrInvalidCredentials
	}
	newHash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if err := s.repo.UpdatePasswordAndRevokeSessions(ctx, userID, newHash, hashToken(currentRawToken)); err != nil {
		return err
	}
	// Other sessions are revoked; closing all sockets also forces the current tab
	// to reconnect using its still-valid session cookie.
	if s.notifier != nil {
		s.notifier.DisconnectUser(userID)
	}
	return nil
}

func (s *Service) requireAdmin(ctx context.Context, adminID int64) (User, error) {
	user, err := s.repo.UserByID(ctx, adminID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return User{}, ErrForbidden
		}
		return User{}, err
	}
	if !user.Active || user.Role != RoleAdmin {
		return User{}, ErrForbidden
	}
	return user, nil
}

func (s *Service) CreateInvite(ctx context.Context, adminID int64) (Invite, string, error) {
	if _, err := s.requireAdmin(ctx, adminID); err != nil {
		return Invite{}, "", err
	}
	raw, err := newToken()
	if err != nil {
		return Invite{}, "", err
	}
	now := s.now().UTC()
	inv := Invite{
		TokenHash: hashToken(raw), CreatedBy: adminID, CreatedAt: now,
		ExpiresAt: now.Add(s.cfg.InviteTTL), State: InviteActive,
	}
	if err := s.repo.CreateInvite(ctx, inv); err != nil {
		return Invite{}, "", err
	}
	// Repository assigns the generated ID; list to retrieve canonical metadata when available.
	list, listErr := s.repo.ListInvites(ctx)
	if listErr == nil {
		for _, candidate := range list {
			if string(candidate.TokenHash) == string(inv.TokenHash) {
				candidate.State = s.InviteState(candidate)
				inv = candidate
				break
			}
		}
	}
	return inv, raw, nil
}

func (s *Service) ListInvites(ctx context.Context, adminID int64) ([]Invite, error) {
	if _, err := s.requireAdmin(ctx, adminID); err != nil {
		return nil, err
	}
	items, err := s.repo.ListInvites(ctx)
	if err != nil {
		return nil, err
	}
	for i := range items {
		items[i].State = s.InviteState(items[i])
	}
	return items, nil
}

func (s *Service) RevokeInvite(ctx context.Context, adminID, inviteID int64) error {
	if _, err := s.requireAdmin(ctx, adminID); err != nil {
		return err
	}
	return s.repo.RevokeInvite(ctx, inviteID, s.now().UTC())
}

func (s *Service) ListUsers(ctx context.Context, adminID int64) ([]User, error) {
	if _, err := s.requireAdmin(ctx, adminID); err != nil {
		return nil, err
	}
	return s.repo.ListUsers(ctx)
}

func (s *Service) DeactivateUser(ctx context.Context, adminID, targetID int64) error {
	if adminID == targetID {
		return ErrForbidden
	}
	if _, err := s.requireAdmin(ctx, adminID); err != nil {
		return err
	}
	if err := s.repo.DeactivateUser(ctx, adminID, targetID, s.now().UTC()); err != nil {
		return err
	}
	if s.notifier != nil {
		s.notifier.DisconnectUser(targetID)
	}
	return nil
}

func (s *Service) BootstrapAdmin(ctx context.Context, login, displayName, password string) (User, error) {
	login = normalizeLogin(login)
	if err := validateLogin(login); err != nil {
		return User{}, err
	}
	name, err := validateDisplayName(displayName)
	if err != nil {
		return User{}, err
	}
	if err := validatePassword(password); err != nil {
		return User{}, err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, err
	}
	return s.repo.CreateInitialAdmin(ctx, login, name, hash)
}
