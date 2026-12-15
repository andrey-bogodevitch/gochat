package chat

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"strconv"
	"strings"
	"time"
)

type Service struct {
	repo      Repository
	publisher Publisher
	files     AttachmentStore
	limits    Limits
	now       func() time.Time
}

func NewService(repo Repository, publisher Publisher, files AttachmentStore, limits Limits) *Service {
	if limits.PageSize <= 0 {
		limits.PageSize = 50
	}
	if limits.MaxMessageBytes <= 0 {
		limits.MaxMessageBytes = 4096
	}
	if limits.MaxFilesPerMessage <= 0 {
		limits.MaxFilesPerMessage = 5
	}
	if limits.MaxFileSize <= 0 {
		limits.MaxFileSize = 10 << 20
	}
	if limits.TypingTimeout <= 0 {
		limits.TypingTimeout = 5 * time.Second
	}
	return &Service{repo: repo, publisher: publisher, files: files, limits: limits, now: time.Now}
}

func (s *Service) Conversations(ctx context.Context, userID int64) ([]Conversation, error) {
	return s.repo.Conversations(ctx, userID)
}

func (s *Service) DirectConversation(ctx context.Context, userID, otherID int64) (Conversation, error) {
	return s.repo.DirectConversation(ctx, userID, otherID)
}

func (s *Service) Conversation(ctx context.Context, userID, conversationID int64) (Conversation, error) {
	return s.repo.Conversation(ctx, userID, conversationID)
}

func (s *Service) History(ctx context.Context, userID, conversationID int64, before *int64, limit int) (MessagePage, error) {
	if limit <= 0 {
		limit = s.limits.PageSize
	}
	if limit > 100 {
		limit = 100
	}
	return s.repo.History(ctx, userID, conversationID, before, limit)
}

func (s *Service) validateMessageBody(body string) error {
	if len(body) > s.limits.MaxMessageBytes {
		return ErrValidation
	}
	return nil
}

func (s *Service) requestHash(conversationID int64, input MessageInput) string {
	h := sha256.New()
	h.Write([]byte(strconv.FormatInt(conversationID, 10)))
	h.Write([]byte{0})
	h.Write([]byte(input.Body))
	h.Write([]byte{0})
	if input.ReplyToID != nil {
		h.Write([]byte(strconv.FormatInt(*input.ReplyToID, 10)))
	}
	h.Write([]byte{0})
	for _, a := range input.Attachments {
		h.Write([]byte(a.Name))
		h.Write([]byte{0})
		h.Write([]byte(a.MIME))
		h.Write([]byte{0})
		h.Write([]byte(strconv.FormatInt(a.Size, 10)))
		h.Write([]byte{0})
		h.Write([]byte(a.SHA256))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

func (s *Service) cleanupKeys(ctx context.Context, attachments []Attachment) {
	if s.files == nil {
		return
	}
	for _, a := range attachments {
		if a.StorageKey != "" {
			_ = s.files.Delete(ctx, a.StorageKey)
		}
	}
}

func (s *Service) CreateMessage(ctx context.Context, actorID, conversationID int64, input MessageInput) (Message, error) {
	if err := s.validateMessageBody(input.Body); err != nil {
		return Message{}, err
	}
	if strings.TrimSpace(input.Body) == "" && len(input.Attachments) == 0 {
		return Message{}, ErrValidation
	}
	if len(input.Attachments) > s.limits.MaxFilesPerMessage {
		return Message{}, ErrValidation
	}
	for _, a := range input.Attachments {
		if a.Size < 0 || a.Size > s.limits.MaxFileSize || a.StorageKey == "" {
			return Message{}, ErrValidation
		}
	}
	msg, recipients, created, err := s.repo.CreateMessage(ctx, actorID, conversationID, input, s.requestHash(conversationID, input), s.limits.UserQuota, s.now().UTC())
	if err != nil {
		s.cleanupKeys(ctx, input.Attachments)
		return Message{}, err
	}
	if !created {
		// The upload was saved before discovering an idempotent replay; drop the duplicate files.
		s.cleanupKeys(ctx, input.Attachments)
		return msg, nil
	}
	s.emit(ctx, EventMessageCreated, conversationID, map[string]any{"message": msg}, recipients)
	return msg, nil
}

func (s *Service) UpdateMessage(ctx context.Context, actorID, conversationID, messageID int64, body string) (Message, error) {
	if err := s.validateMessageBody(body); err != nil {
		return Message{}, err
	}
	msg, recipients, err := s.repo.UpdateMessage(ctx, actorID, conversationID, messageID, body, s.now().UTC())
	if err != nil {
		return Message{}, err
	}
	s.emit(ctx, EventMessageUpdated, conversationID, map[string]any{"message": msg}, recipients)
	return msg, nil
}

func (s *Service) DeleteMessage(ctx context.Context, actorID, conversationID, messageID int64) (Message, error) {
	msg, recipients, err := s.repo.DeleteMessage(ctx, actorID, conversationID, messageID, s.now().UTC())
	if err != nil {
		return Message{}, err
	}
	detached := context.WithoutCancel(ctx)
	if s.files != nil {
		for _, a := range msg.Attachments {
			if err := s.files.Delete(detached, a.StorageKey); err == nil || os.IsNotExist(err) {
				_ = s.repo.DeleteAttachmentRow(detached, a.ID)
			}
		}
	}
	msg.Attachments = []Attachment{}
	s.emit(ctx, EventMessageDeleted, conversationID, map[string]any{"message": msg}, recipients)
	return msg, nil
}

func (s *Service) AddReaction(ctx context.Context, actorID, conversationID, messageID int64, emoji string) (Message, error) {
	msg, recipients, err := s.repo.AddReaction(ctx, actorID, conversationID, messageID, emoji, s.now().UTC())
	if err != nil {
		return Message{}, err
	}
	s.emit(ctx, EventReactionAdded, conversationID, map[string]any{"message": msg}, recipients)
	return msg, nil
}

func (s *Service) RemoveReaction(ctx context.Context, actorID, conversationID, messageID int64, emoji string) (Message, error) {
	msg, recipients, err := s.repo.RemoveReaction(ctx, actorID, conversationID, messageID, emoji, s.now().UTC())
	if err != nil {
		return Message{}, err
	}
	s.emit(ctx, EventReactionRemoved, conversationID, map[string]any{"message": msg}, recipients)
	return msg, nil
}

func (s *Service) MarkRead(ctx context.Context, userID, conversationID, messageID int64) (ReadMarker, error) {
	marker, err := s.repo.MarkRead(ctx, userID, conversationID, messageID)
	if err != nil {
		return ReadMarker{}, err
	}
	recipients, err := s.repo.Members(ctx, conversationID)
	if err != nil {
		return ReadMarker{}, err
	}
	s.emit(ctx, EventReadUpdated, conversationID, map[string]any{"marker": marker}, recipients)
	return marker, nil
}

func (s *Service) Typing(ctx context.Context, userID, conversationID int64) error {
	if _, err := s.repo.Conversation(ctx, userID, conversationID); err != nil {
		return err
	}
	recipients, err := s.repo.Members(ctx, conversationID)
	if err != nil {
		return err
	}
	expires := s.now().UTC().Add(s.limits.TypingTimeout)
	s.emit(ctx, EventTyping, conversationID, map[string]any{
		"conversation_id": conversationID, "user_id": userID, "expires_at": expires,
	}, recipients)
	return nil
}

func (s *Service) OpenAttachment(ctx context.Context, actorID, attachmentID int64) (Attachment, io.ReadCloser, error) {
	if s.files == nil {
		return Attachment{}, nil, ErrNotFound
	}
	attachment, err := s.repo.AttachmentForUser(ctx, actorID, attachmentID)
	if err != nil {
		return Attachment{}, nil, err
	}
	reader, err := s.files.Open(ctx, attachment.StorageKey)
	if err != nil {
		if os.IsNotExist(err) {
			return Attachment{}, nil, ErrNotFound
		}
		return Attachment{}, nil, err
	}
	return attachment, reader, nil
}

func (s *Service) CleanupAttachments(ctx context.Context) error {
	if s.files == nil {
		return nil
	}
	attachments, err := s.repo.DeletedAttachments(ctx)
	if err != nil {
		return err
	}
	var firstErr error
	for _, a := range attachments {
		if err := s.files.Delete(ctx, a.StorageKey); err != nil && !os.IsNotExist(err) {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		_ = s.repo.DeleteAttachmentRow(ctx, a.ID)
	}
	if firstErr != nil {
		return firstErr
	}
	return s.files.Cleanup(ctx)
}

func (s *Service) Limits() Limits {
	return s.limits
}
