package auth

import (
	"context"
	"errors"
	"time"
)

type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

type InviteState string

const (
	InviteActive  InviteState = "active"
	InviteUsed    InviteState = "used"
	InviteRevoked InviteState = "revoked"
	InviteExpired InviteState = "expired"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidInvite      = errors.New("invalid invite")
	ErrValidation         = errors.New("validation failed")
	ErrForbidden          = errors.New("forbidden")
	ErrNotFound           = errors.New("not found")
	ErrAlreadyInitialized = errors.New("already initialized")
)

type User struct {
	ID          int64     `json:"id"`
	Login       string    `json:"login"`
	DisplayName string    `json:"display_name"`
	Role        Role      `json:"role"`
	Active      bool      `json:"active"`
	CreatedAt   time.Time `json:"created_at"`
}

type Invite struct {
	ID        int64       `json:"id"`
	TokenHash []byte      `json:"-"`
	CreatedBy int64       `json:"created_by"`
	CreatedAt time.Time   `json:"created_at"`
	ExpiresAt time.Time   `json:"expires_at"`
	UsedBy    *int64      `json:"used_by,omitempty"`
	UsedAt    *time.Time  `json:"used_at,omitempty"`
	RevokedAt *time.Time  `json:"revoked_at,omitempty"`
	State     InviteState `json:"state"`
}

type Session struct {
	TokenHash []byte     `json:"-"`
	UserID    int64      `json:"user_id"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	RevokedAt *time.Time `json:"-"`
}

// SessionContext ties a request or live WebSocket to its authenticated session.
type SessionContext struct {
	RawToken  string
	TokenHash []byte
	ExpiresAt time.Time
}

type ServiceConfig struct {
	SessionTTL time.Duration
	InviteTTL  time.Duration
}

type RevocationNotifier interface {
	DisconnectUser(userID int64)
}

type Repository interface {
	RegisterWithInvite(ctx context.Context, inviteHash, passwordHash []byte, login, displayName string, now time.Time) (User, error)
	CreateInitialAdmin(ctx context.Context, login, displayName string, passwordHash []byte) (User, error)
	CreateSession(ctx context.Context, session Session) error
	SessionUser(ctx context.Context, tokenHash []byte, now time.Time) (Session, User, error)
	RevokeSession(ctx context.Context, tokenHash []byte) error
	RevokeOtherSessions(ctx context.Context, userID int64, exceptTokenHash []byte) error
	UpdatePasswordAndRevokeSessions(ctx context.Context, userID int64, passwordHash, exceptTokenHash []byte) error
	CreateInvite(ctx context.Context, invite Invite) error
	ListInvites(ctx context.Context) ([]Invite, error)
	RevokeInvite(ctx context.Context, inviteID int64, now time.Time) error
	ListUsers(ctx context.Context) ([]User, error)
	UserByID(ctx context.Context, userID int64) (User, error)
	UserByLogin(ctx context.Context, normalizedLogin string) (User, []byte, error)
	DeactivateUser(ctx context.Context, actorID, targetID int64, now time.Time) error
}
