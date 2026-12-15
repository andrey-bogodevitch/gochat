package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"gochat/internal/chat"
)

func checkActiveMemberTx(ctx context.Context, tx *sql.Tx, userID, conversationID int64) error {
	var active int
	err := tx.QueryRowContext(ctx, `SELECT u.active FROM conversation_members cm
		JOIN users u ON u.id = cm.user_id
		WHERE cm.conversation_id = ? AND cm.user_id = ?`, conversationID, userID).Scan(&active)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.ErrNotFound
	}
	if err != nil {
		return err
	}
	if active != 1 {
		return chat.ErrForbidden
	}
	return nil
}

func membersTx(ctx context.Context, tx *sql.Tx, conversationID int64) ([]int64, error) {
	rows, err := tx.QueryContext(ctx, `SELECT user_id FROM conversation_members WHERE conversation_id = ? ORDER BY user_id`, conversationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (r *ChatRepo) CreateMessage(ctx context.Context, actorID, conversationID int64, input chat.MessageInput, requestHash string, maxQuota int64, now time.Time) (chat.Message, []int64, bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Message{}, nil, false, err
	}
	defer tx.Rollback()
	if err := checkActiveMemberTx(ctx, tx, actorID, conversationID); err != nil {
		return chat.Message{}, nil, false, err
	}
	var conversationType string
	if err := tx.QueryRowContext(ctx, `SELECT type FROM conversations WHERE id = ?`, conversationID).Scan(&conversationType); err != nil {
		return chat.Message{}, nil, false, chat.ErrNotFound
	}
	if conversationType == string(chat.ConversationDirect) {
		var activePeers int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_members cm
			JOIN users u ON u.id = cm.user_id
			WHERE cm.conversation_id = ? AND cm.user_id != ? AND u.active = 1`, conversationID, actorID).Scan(&activePeers); err != nil {
			return chat.Message{}, nil, false, err
		}
		if activePeers != 1 {
			return chat.Message{}, nil, false, chat.ErrForbidden
		}
	}
	if input.ClientKey != "" {
		var existingHash string
		var messageID sql.NullInt64
		err := tx.QueryRowContext(ctx, `SELECT request_hash, message_id FROM idempotency_keys
			WHERE user_id = ? AND operation = 'create_message' AND client_key = ?`, actorID, input.ClientKey).
			Scan(&existingHash, &messageID)
		if err == nil {
			if existingHash != requestHash {
				return chat.Message{}, nil, false, chat.ErrConflict
			}
			if !messageID.Valid {
				return chat.Message{}, nil, false, chat.ErrNotFound
			}
			_ = tx.Rollback()
			replayCtx := context.WithoutCancel(ctx)
			msg, err := r.messageByID(replayCtx, messageID.Int64)
			if err != nil {
				return chat.Message{}, nil, false, err
			}
			if msg.ConversationID != conversationID {
				return chat.Message{}, nil, false, chat.ErrConflict
			}
			recipients, err := r.Members(replayCtx, conversationID)
			return msg, recipients, false, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return chat.Message{}, nil, false, err
		}
	}
	if input.ReplyToID != nil {
		var count int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE id = ? AND conversation_id = ?`, *input.ReplyToID, conversationID).Scan(&count); err != nil {
			return chat.Message{}, nil, false, err
		}
		if count == 0 {
			return chat.Message{}, nil, false, chat.ErrValidation
		}
	}
	if maxQuota > 0 && len(input.Attachments) > 0 {
		var used int64
		if err := tx.QueryRowContext(ctx, `SELECT COALESCE(SUM(a.size), 0) FROM attachments a
			WHERE a.owner_id = ?`, actorID).Scan(&used); err != nil {
			return chat.Message{}, nil, false, err
		}
		var incoming int64
		for _, a := range input.Attachments {
			incoming += a.Size
		}
		if used+incoming > maxQuota {
			return chat.Message{}, nil, false, chat.ErrValidation
		}
	}
	var reply any
	if input.ReplyToID != nil {
		reply = *input.ReplyToID
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO messages(conversation_id, author_id, reply_to_id, body, created_at)
		VALUES (?, ?, ?, ?, ?)`, conversationID, actorID, reply, input.Body, formatTime(now))
	if err != nil {
		return chat.Message{}, nil, false, err
	}
	messageID, err := res.LastInsertId()
	if err != nil {
		return chat.Message{}, nil, false, err
	}
	for _, a := range input.Attachments {
		if _, err := tx.ExecContext(ctx, `INSERT INTO attachments(message_id, owner_id, storage_key, original_name, mime, size, sha256, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, messageID, actorID, a.StorageKey, a.Name, a.MIME, a.Size, a.SHA256, formatTime(now)); err != nil {
			if isUniqueErr(err) {
				return chat.Message{}, nil, false, chat.ErrConflict
			}
			return chat.Message{}, nil, false, err
		}
	}
	if input.ClientKey != "" {
		if _, err := tx.ExecContext(ctx, `INSERT INTO idempotency_keys(user_id, operation, client_key, request_hash, message_id, created_at)
			VALUES (?, 'create_message', ?, ?, ?, ?)`, actorID, input.ClientKey, requestHash, messageID, formatTime(now)); err != nil {
			if isUniqueErr(err) {
				return chat.Message{}, nil, false, chat.ErrConflict
			}
			return chat.Message{}, nil, false, err
		}
	}
	recipients, err := membersTx(ctx, tx, conversationID)
	if err != nil {
		return chat.Message{}, nil, false, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Message{}, nil, false, err
	}
	msg, err := r.messageByID(context.WithoutCancel(ctx), messageID)
	if err != nil {
		return chat.Message{}, nil, false, err
	}
	return msg, recipients, true, nil
}

func (r *ChatRepo) UpdateMessage(ctx context.Context, actorID, conversationID, messageID int64, body string, now time.Time) (chat.Message, []int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Message{}, nil, err
	}
	defer tx.Rollback()
	if err := checkActiveMemberTx(ctx, tx, actorID, conversationID); err != nil {
		return chat.Message{}, nil, err
	}
	var authorID int64
	var deletedAt sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT author_id, deleted_at FROM messages WHERE id = ? AND conversation_id = ?`, messageID, conversationID).Scan(&authorID, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Message{}, nil, chat.ErrNotFound
	}
	if err != nil {
		return chat.Message{}, nil, err
	}
	if authorID != actorID {
		return chat.Message{}, nil, chat.ErrForbidden
	}
	if deletedAt.Valid {
		return chat.Message{}, nil, chat.ErrConflict
	}
	if strings.TrimSpace(body) == "" {
		var attachments int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM attachments WHERE message_id = ?`, messageID).Scan(&attachments); err != nil {
			return chat.Message{}, nil, err
		}
		if attachments == 0 {
			return chat.Message{}, nil, chat.ErrValidation
		}
	}
	if _, err := tx.ExecContext(ctx, `UPDATE messages SET body = ?, edited_at = ? WHERE id = ?`, body, formatTime(now), messageID); err != nil {
		return chat.Message{}, nil, err
	}
	recipients, err := membersTx(ctx, tx, conversationID)
	if err != nil {
		return chat.Message{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Message{}, nil, err
	}
	msg, err := r.messageByID(context.WithoutCancel(ctx), messageID)
	return msg, recipients, err
}

func (r *ChatRepo) DeleteMessage(ctx context.Context, actorID, conversationID, messageID int64, now time.Time) (chat.Message, []int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Message{}, nil, err
	}
	defer tx.Rollback()
	if err := checkActiveMemberTx(ctx, tx, actorID, conversationID); err != nil {
		return chat.Message{}, nil, err
	}
	var authorID int64
	var deletedAt sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT author_id, deleted_at FROM messages WHERE id = ? AND conversation_id = ?`, messageID, conversationID).Scan(&authorID, &deletedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Message{}, nil, chat.ErrNotFound
	}
	if err != nil {
		return chat.Message{}, nil, err
	}
	if authorID != actorID {
		return chat.Message{}, nil, chat.ErrForbidden
	}
	if !deletedAt.Valid {
		if _, err := tx.ExecContext(ctx, `UPDATE messages SET deleted_at = ? WHERE id = ?`, formatTime(now), messageID); err != nil {
			return chat.Message{}, nil, err
		}
	}
	recipients, err := membersTx(ctx, tx, conversationID)
	if err != nil {
		return chat.Message{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Message{}, nil, err
	}
	detached := context.WithoutCancel(ctx)
	msg, err := r.messageByID(detached, messageID)
	if err != nil {
		return chat.Message{}, nil, err
	}
	if msg.DeletedAt != nil {
		attachments, err := r.messageAttachments(detached, messageID)
		if err != nil {
			return chat.Message{}, nil, err
		}
		msg.Attachments = attachments
	}
	return msg, recipients, nil
}

func validateEmoji(emoji string) error {
	if strings.TrimSpace(emoji) == "" || len(emoji) > 32 {
		return chat.ErrValidation
	}
	return nil
}

func (r *ChatRepo) AddReaction(ctx context.Context, actorID, conversationID, messageID int64, emoji string, now time.Time) (chat.Message, []int64, error) {
	if err := validateEmoji(emoji); err != nil {
		return chat.Message{}, nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Message{}, nil, err
	}
	defer tx.Rollback()
	if err := checkActiveMemberTx(ctx, tx, actorID, conversationID); err != nil {
		return chat.Message{}, nil, err
	}
	var deleted sql.NullString
	err = tx.QueryRowContext(ctx, `SELECT deleted_at FROM messages WHERE id = ? AND conversation_id = ?`, messageID, conversationID).Scan(&deleted)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Message{}, nil, chat.ErrNotFound
	}
	if err != nil {
		return chat.Message{}, nil, err
	}
	if deleted.Valid {
		return chat.Message{}, nil, chat.ErrConflict
	}
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO reactions(message_id, user_id, emoji, created_at) VALUES (?, ?, ?, ?)`, messageID, actorID, emoji, formatTime(now)); err != nil {
		return chat.Message{}, nil, err
	}
	recipients, err := membersTx(ctx, tx, conversationID)
	if err != nil {
		return chat.Message{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Message{}, nil, err
	}
	msg, err := r.messageByID(context.WithoutCancel(ctx), messageID)
	return msg, recipients, err
}

func (r *ChatRepo) RemoveReaction(ctx context.Context, actorID, conversationID, messageID int64, emoji string, now time.Time) (chat.Message, []int64, error) {
	if err := validateEmoji(emoji); err != nil {
		return chat.Message{}, nil, err
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Message{}, nil, err
	}
	defer tx.Rollback()
	if err := checkActiveMemberTx(ctx, tx, actorID, conversationID); err != nil {
		return chat.Message{}, nil, err
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE id = ? AND conversation_id = ?`, messageID, conversationID).Scan(&exists); err != nil {
		return chat.Message{}, nil, err
	}
	if exists == 0 {
		return chat.Message{}, nil, chat.ErrNotFound
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM reactions WHERE message_id = ? AND user_id = ? AND emoji = ?`, messageID, actorID, emoji); err != nil {
		return chat.Message{}, nil, err
	}
	recipients, err := membersTx(ctx, tx, conversationID)
	if err != nil {
		return chat.Message{}, nil, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Message{}, nil, err
	}
	msg, err := r.messageByID(context.WithoutCancel(ctx), messageID)
	return msg, recipients, err
}

func (r *ChatRepo) AttachmentForUser(ctx context.Context, actorID, attachmentID int64) (chat.Attachment, error) {
	var a chat.Attachment
	var created string
	err := r.db.QueryRowContext(ctx, `SELECT a.id, a.message_id, a.owner_id, a.storage_key, a.original_name, a.mime, a.size, a.sha256, a.created_at
		FROM attachments a
		JOIN messages m ON m.id = a.message_id
		JOIN conversation_members cm ON cm.conversation_id = m.conversation_id AND cm.user_id = ?
		WHERE a.id = ? AND m.deleted_at IS NULL`, actorID, attachmentID).
		Scan(&a.ID, &a.MessageID, &a.OwnerID, &a.StorageKey, &a.Name, &a.MIME, &a.Size, &a.SHA256, &created)
	if errors.Is(err, sql.ErrNoRows) {
		return chat.Attachment{}, chat.ErrNotFound
	}
	if err != nil {
		return chat.Attachment{}, err
	}
	a.CreatedAt = parseTime(created)
	a.Inline = inlineMIME(a.MIME)
	return a, nil
}

func (r *ChatRepo) messageAttachments(ctx context.Context, messageID int64) ([]chat.Attachment, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT id, message_id, owner_id, storage_key, original_name, mime, size, sha256, created_at
		FROM attachments WHERE message_id = ? ORDER BY id`, messageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Attachment
	for rows.Next() {
		var a chat.Attachment
		var created string
		if err := rows.Scan(&a.ID, &a.MessageID, &a.OwnerID, &a.StorageKey, &a.Name, &a.MIME, &a.Size, &a.SHA256, &created); err != nil {
			return nil, err
		}
		a.Inline = inlineMIME(a.MIME)
		a.CreatedAt = parseTime(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *ChatRepo) DeletedAttachments(ctx context.Context) ([]chat.Attachment, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT a.id, a.message_id, a.owner_id, a.storage_key, a.original_name, a.mime, a.size, a.sha256, a.created_at
		FROM attachments a JOIN messages m ON m.id = a.message_id WHERE m.deleted_at IS NOT NULL ORDER BY a.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.Attachment
	for rows.Next() {
		var a chat.Attachment
		var created string
		if err := rows.Scan(&a.ID, &a.MessageID, &a.OwnerID, &a.StorageKey, &a.Name, &a.MIME, &a.Size, &a.SHA256, &created); err != nil {
			return nil, err
		}
		a.Inline = inlineMIME(a.MIME)
		a.CreatedAt = parseTime(created)
		out = append(out, a)
	}
	return out, rows.Err()
}

func (r *ChatRepo) DeleteAttachmentRow(ctx context.Context, attachmentID int64) error {
	_, err := r.db.ExecContext(ctx, `DELETE FROM attachments WHERE id = ?`, attachmentID)
	return err
}
