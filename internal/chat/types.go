package chat

import (
	"context"
	"errors"
	"io"
	"time"

	"gochat/internal/auth"
)

type ConversationType string

const (
	ConversationGeneral ConversationType = "general"
	ConversationDirect  ConversationType = "direct"
)

var (
	ErrNotFound   = errors.New("not found")
	ErrValidation = errors.New("validation failed")
	ErrForbidden  = errors.New("forbidden")
	ErrConflict   = errors.New("conflict")
)

type Member struct {
	ID          int64     `json:"id"`
	Login       string    `json:"login"`
	DisplayName string    `json:"display_name"`
	Role        auth.Role `json:"role"`
	Active      bool      `json:"active"`
}

type Conversation struct {
	ID          int64            `json:"id"`
	Type        ConversationType `json:"type"`
	CreatedAt   time.Time        `json:"created_at"`
	Members     []Member         `json:"members"`
	ReadMarkers []ReadMarker     `json:"read_markers"`
	LastMessage *Message         `json:"last_message,omitempty"`
	UnreadCount int              `json:"unread_count"`
}

type ReplyPreview struct {
	ID         int64  `json:"id"`
	AuthorID   int64  `json:"author_id"`
	AuthorName string `json:"author_name"`
	Body       string `json:"body"`
	Deleted    bool   `json:"deleted"`
}

type Attachment struct {
	ID         int64     `json:"id"`
	MessageID  int64     `json:"message_id,omitempty"`
	OwnerID    int64     `json:"owner_id,omitempty"`
	StorageKey string    `json:"-"`
	Name       string    `json:"name"`
	MIME       string    `json:"mime"`
	Size       int64     `json:"size"`
	SHA256     string    `json:"sha256,omitempty"`
	Inline     bool      `json:"inline"`
	CreatedAt  time.Time `json:"created_at"`
}

type Reaction struct {
	Emoji     string    `json:"emoji"`
	UserID    int64     `json:"user_id"`
	CreatedAt time.Time `json:"created_at"`
}

type Message struct {
	ID             int64         `json:"id"`
	ConversationID int64         `json:"conversation_id"`
	AuthorID       int64         `json:"author_id"`
	AuthorName     string        `json:"author_name"`
	Body           string        `json:"body"`
	ReplyTo        *ReplyPreview `json:"reply_to,omitempty"`
	CreatedAt      time.Time     `json:"created_at"`
	EditedAt       *time.Time    `json:"edited_at,omitempty"`
	DeletedAt      *time.Time    `json:"deleted_at,omitempty"`
	Attachments    []Attachment  `json:"attachments"`
	Reactions      []Reaction    `json:"reactions"`
}

type MessagePage struct {
	Messages   []Message `json:"messages"`
	NextBefore *int64    `json:"next_before,omitempty"`
}

type ReadMarker struct {
	ConversationID    int64      `json:"conversation_id"`
	UserID            int64      `json:"user_id"`
	LastReadMessageID int64      `json:"last_read_message_id"`
	ReadAt            *time.Time `json:"read_at,omitempty"`
}

type MessageInput struct {
	Body        string       `json:"body"`
	ReplyToID   *int64       `json:"reply_to_id,omitempty"`
	ClientKey   string       `json:"client_key,omitempty"`
	Attachments []Attachment `json:"-"`
}

type Limits struct {
	PageSize           int
	MaxMessageBytes    int
	MaxFilesPerMessage int
	MaxFileSize        int64
	UserQuota          int64
	TypingTimeout      time.Duration
}

type EventType string

const (
	EventMessageCreated   EventType = "message.created"
	EventMessageUpdated   EventType = "message.updated"
	EventMessageDeleted   EventType = "message.deleted"
	EventReactionAdded    EventType = "reaction.added"
	EventReactionRemoved  EventType = "reaction.removed"
	EventReadUpdated      EventType = "read.updated"
	EventPresenceSnapshot EventType = "presence.snapshot"
	EventPresenceChanged  EventType = "presence.changed"
	EventTyping           EventType = "typing"
	EventSessionRevoked   EventType = "session.revoked"
)

type Event struct {
	ID             string    `json:"id"`
	Type           EventType `json:"type"`
	ConversationID int64     `json:"conversation_id,omitempty"`
	Timestamp      time.Time `json:"timestamp"`
	Payload        any       `json:"payload"`
}

type Publisher interface {
	Publish(ctx context.Context, event Event, recipientIDs []int64) error
}

type AttachmentStore interface {
	Save(ctx context.Context, ownerID int64, filename string, input io.Reader) (Attachment, error)
	Open(ctx context.Context, storageKey string) (io.ReadCloser, error)
	Delete(ctx context.Context, storageKey string) error
	Cleanup(ctx context.Context) error
}

type Repository interface {
	Conversations(ctx context.Context, userID int64) ([]Conversation, error)
	DirectConversation(ctx context.Context, userID, otherID int64) (Conversation, error)
	Conversation(ctx context.Context, userID, conversationID int64) (Conversation, error)
	History(ctx context.Context, userID, conversationID int64, before *int64, limit int) (MessagePage, error)
	Members(ctx context.Context, conversationID int64) ([]int64, error)
	MarkRead(ctx context.Context, userID, conversationID, messageID int64) (ReadMarker, error)
	ReadMarkers(ctx context.Context, userID int64) ([]ReadMarker, error)
	CreateMessage(ctx context.Context, actorID, conversationID int64, input MessageInput, requestHash string, maxQuota int64, now time.Time) (Message, []int64, bool, error)
	UpdateMessage(ctx context.Context, actorID, conversationID, messageID int64, body string, now time.Time) (Message, []int64, error)
	DeleteMessage(ctx context.Context, actorID, conversationID, messageID int64, now time.Time) (Message, []int64, error)
	AddReaction(ctx context.Context, actorID, conversationID, messageID int64, emoji string, now time.Time) (Message, []int64, error)
	RemoveReaction(ctx context.Context, actorID, conversationID, messageID int64, emoji string, now time.Time) (Message, []int64, error)
	AttachmentForUser(ctx context.Context, actorID, attachmentID int64) (Attachment, error)
	DeletedAttachments(ctx context.Context) ([]Attachment, error)
	DeleteAttachmentRow(ctx context.Context, attachmentID int64) error
}
