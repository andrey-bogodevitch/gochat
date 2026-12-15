package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"gochat/internal/auth"
	"gochat/internal/chat"
)

type ChatRepo struct {
	db *DB
}

func NewChatRepo(db *DB) *ChatRepo {
	return &ChatRepo{db: db}
}

var _ chat.Repository = (*ChatRepo)(nil)

type querier interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func joinGeneralTx(ctx context.Context, tx *sql.Tx, userID int64, joinedAt time.Time) error {
	stamp := formatTime(joinedAt)
	if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO conversation_members(conversation_id, user_id, joined_at) VALUES (1, ?, ?)`, userID, stamp); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO read_markers(conversation_id, user_id, last_read_message_id, read_at)
		SELECT 1, ?, COALESCE(MAX(id), 0), NULL FROM messages WHERE conversation_id = 1`, userID)
	return err
}

func inlineMIME(mime string) bool {
	switch mime {
	case "image/jpeg", "image/png", "image/gif", "image/webp":
		return true
	}
	return false
}

func (r *ChatRepo) Conversations(ctx context.Context, userID int64) ([]chat.Conversation, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT c.id FROM conversations c
		JOIN conversation_members cm ON cm.conversation_id = c.id
		WHERE cm.user_id = ? ORDER BY c.id`, userID)
	if err != nil {
		return nil, err
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, err
	}
	rows.Close()
	out := make([]chat.Conversation, 0, len(ids))
	for _, id := range ids {
		conv, err := r.Conversation(ctx, userID, id)
		if err != nil {
			return nil, err
		}
		out = append(out, conv)
	}
	return out, nil
}

func (r *ChatRepo) DirectConversation(ctx context.Context, userID, otherID int64) (chat.Conversation, error) {
	if userID == otherID || otherID <= 0 {
		return chat.Conversation{}, chat.ErrValidation
	}
	low, high := userID, otherID
	if low > high {
		low, high = high, low
	}
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.Conversation{}, err
	}
	defer tx.Rollback()

	var convID int64
	err = tx.QueryRowContext(ctx, `SELECT conversation_id FROM direct_pairs WHERE low_user_id = ? AND high_user_id = ?`, low, high).Scan(&convID)
	if errors.Is(err, sql.ErrNoRows) {
		var activeCount int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM users WHERE id IN (?, ?) AND active = 1`, low, high).Scan(&activeCount); err != nil {
			return chat.Conversation{}, err
		}
		if activeCount != 2 {
			return chat.Conversation{}, chat.ErrValidation
		}
		now := time.Now().UTC()
		res, err := tx.ExecContext(ctx, `INSERT INTO conversations(type, created_at) VALUES ('direct', ?)`, formatTime(now))
		if err != nil {
			return chat.Conversation{}, err
		}
		convID, err = res.LastInsertId()
		if err != nil {
			return chat.Conversation{}, err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO direct_pairs(low_user_id, high_user_id, conversation_id) VALUES (?, ?, ?)`, low, high, convID); err != nil {
			return chat.Conversation{}, err
		}
		for _, memberID := range []int64{low, high} {
			if _, err := tx.ExecContext(ctx, `INSERT INTO conversation_members(conversation_id, user_id, joined_at) VALUES (?, ?, ?)`, convID, memberID, formatTime(now)); err != nil {
				return chat.Conversation{}, err
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO read_markers(conversation_id, user_id, last_read_message_id) VALUES (?, ?, 0)`, convID, memberID); err != nil {
				return chat.Conversation{}, err
			}
		}
	} else if err != nil {
		return chat.Conversation{}, err
	}
	if err := tx.Commit(); err != nil {
		return chat.Conversation{}, err
	}
	return r.Conversation(ctx, userID, convID)
}

func scanConversationBase(scanner interface{ Scan(...any) error }) (chat.Conversation, error) {
	var c chat.Conversation
	var kind, created string
	if err := scanner.Scan(&c.ID, &kind, &created); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return chat.Conversation{}, chat.ErrNotFound
		}
		return chat.Conversation{}, err
	}
	c.Type = chat.ConversationType(kind)
	c.CreatedAt = parseTime(created)
	return c, nil
}

func (r *ChatRepo) loadMembersAndMarkers(ctx context.Context, convID int64) ([]chat.Member, []chat.ReadMarker, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT u.id, u.login, u.display_name, u.role, u.active
		FROM conversation_members cm JOIN users u ON u.id = cm.user_id
		WHERE cm.conversation_id = ? ORDER BY u.id`, convID)
	if err != nil {
		return nil, nil, err
	}
	members := make([]chat.Member, 0)
	for rows.Next() {
		var m chat.Member
		var role string
		var active int
		if err := rows.Scan(&m.ID, &m.Login, &m.DisplayName, &role, &active); err != nil {
			rows.Close()
			return nil, nil, err
		}
		m.Role = auth.Role(role)
		m.Active = active == 1
		members = append(members, m)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()

	rows, err = r.db.QueryContext(ctx, `SELECT conversation_id, user_id, last_read_message_id, read_at
		FROM read_markers WHERE conversation_id = ? ORDER BY user_id`, convID)
	if err != nil {
		return nil, nil, err
	}
	markers := make([]chat.ReadMarker, 0)
	for rows.Next() {
		var rm chat.ReadMarker
		var readAt sql.NullString
		if err := rows.Scan(&rm.ConversationID, &rm.UserID, &rm.LastReadMessageID, &readAt); err != nil {
			rows.Close()
			return nil, nil, err
		}
		rm.ReadAt = parseNullableTime(readAt)
		markers = append(markers, rm)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, nil, err
	}
	rows.Close()
	return members, markers, nil
}

func (r *ChatRepo) Conversation(ctx context.Context, userID, conversationID int64) (chat.Conversation, error) {
	conv, err := scanConversationBase(r.db.QueryRowContext(ctx, `SELECT c.id, c.type, c.created_at
		FROM conversations c JOIN conversation_members cm ON cm.conversation_id = c.id
		WHERE c.id = ? AND cm.user_id = ?`, conversationID, userID))
	if err != nil {
		return chat.Conversation{}, err
	}
	members, markers, err := r.loadMembersAndMarkers(ctx, conversationID)
	if err != nil {
		return chat.Conversation{}, err
	}
	conv.Members = members
	conv.ReadMarkers = markers

	var lastID int64
	err = r.db.QueryRowContext(ctx, `SELECT id FROM messages WHERE conversation_id = ? ORDER BY id DESC LIMIT 1`, conversationID).Scan(&lastID)
	if err == nil {
		msg, err := r.messageByID(ctx, lastID)
		if err != nil {
			return chat.Conversation{}, err
		}
		conv.LastMessage = &msg
	} else if !errors.Is(err, sql.ErrNoRows) {
		return chat.Conversation{}, err
	}

	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages m
		WHERE m.conversation_id = ? AND m.author_id != ? AND m.deleted_at IS NULL
		AND m.id > COALESCE((SELECT last_read_message_id FROM read_markers WHERE conversation_id = ? AND user_id = ?), 0)`,
		conversationID, userID, conversationID, userID).Scan(&conv.UnreadCount); err != nil {
		return chat.Conversation{}, err
	}
	return conv, nil
}

type messageRow struct {
	Message    chat.Message
	ReplyToID  sql.NullInt64
	DeletedRaw sql.NullString
}

func scanMessageBase(scanner interface{ Scan(...any) error }) (chat.Message, sql.NullInt64, error) {
	var m chat.Message
	var replyTo sql.NullInt64
	var body string
	var created, edited, deleted sql.NullString
	if err := scanner.Scan(&m.ID, &m.ConversationID, &m.AuthorID, &m.AuthorName, &body, &replyTo, &created, &edited, &deleted); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return chat.Message{}, replyTo, chat.ErrNotFound
		}
		return chat.Message{}, replyTo, err
	}
	m.Body = body
	if created.Valid {
		m.CreatedAt = parseTime(created.String)
	}
	m.EditedAt = parseNullableTime(edited)
	m.DeletedAt = parseNullableTime(deleted)
	if m.DeletedAt != nil {
		m.Body = ""
	}
	return m, replyTo, nil
}

const messageSelect = `SELECT m.id, m.conversation_id, m.author_id, u.display_name, m.body, m.reply_to_id, m.created_at, m.edited_at, m.deleted_at
	FROM messages m JOIN users u ON u.id = m.author_id`

func (r *ChatRepo) enrichMessage(ctx context.Context, msg chat.Message, replyTo sql.NullInt64) (chat.Message, error) {
	if msg.Reactions == nil {
		msg.Reactions = []chat.Reaction{}
	}
	if msg.Attachments == nil {
		msg.Attachments = []chat.Attachment{}
	}
	if replyTo.Valid {
		var rp chat.ReplyPreview
		var body string
		var deleted sql.NullString
		err := r.db.QueryRowContext(ctx, `SELECT m.id, m.author_id, u.display_name, m.body, m.deleted_at
			FROM messages m JOIN users u ON u.id = m.author_id WHERE m.id = ?`, replyTo.Int64).
			Scan(&rp.ID, &rp.AuthorID, &rp.AuthorName, &body, &deleted)
		if err == nil {
			rp.Body = body
			rp.Deleted = deleted.Valid && deleted.String != ""
			if rp.Deleted {
				rp.Body = ""
			}
			msg.ReplyTo = &rp
		} else if !errors.Is(err, sql.ErrNoRows) {
			return chat.Message{}, err
		}
	}
	if msg.DeletedAt != nil {
		return msg, nil
	}
	rows, err := r.db.QueryContext(ctx, `SELECT id, message_id, owner_id, storage_key, original_name, mime, size, sha256, created_at
		FROM attachments WHERE message_id = ? ORDER BY id`, msg.ID)
	if err != nil {
		return chat.Message{}, err
	}
	for rows.Next() {
		var a chat.Attachment
		var created string
		if err := rows.Scan(&a.ID, &a.MessageID, &a.OwnerID, &a.StorageKey, &a.Name, &a.MIME, &a.Size, &a.SHA256, &created); err != nil {
			rows.Close()
			return chat.Message{}, err
		}
		a.Inline = inlineMIME(a.MIME)
		a.CreatedAt = parseTime(created)
		msg.Attachments = append(msg.Attachments, a)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return chat.Message{}, err
	}
	rows.Close()

	rows, err = r.db.QueryContext(ctx, `SELECT emoji, user_id, created_at FROM reactions WHERE message_id = ? ORDER BY created_at, emoji, user_id`, msg.ID)
	if err != nil {
		return chat.Message{}, err
	}
	for rows.Next() {
		var rx chat.Reaction
		var created string
		if err := rows.Scan(&rx.Emoji, &rx.UserID, &created); err != nil {
			rows.Close()
			return chat.Message{}, err
		}
		rx.CreatedAt = parseTime(created)
		msg.Reactions = append(msg.Reactions, rx)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return chat.Message{}, err
	}
	rows.Close()
	return msg, nil
}

func (r *ChatRepo) messageByID(ctx context.Context, id int64) (chat.Message, error) {
	msg, replyTo, err := scanMessageBase(r.db.QueryRowContext(ctx, messageSelect+` WHERE m.id = ?`, id))
	if err != nil {
		return chat.Message{}, err
	}
	return r.enrichMessage(ctx, msg, replyTo)
}

func (r *ChatRepo) History(ctx context.Context, userID, conversationID int64, before *int64, limit int) (chat.MessagePage, error) {
	if limit <= 0 {
		return chat.MessagePage{}, chat.ErrValidation
	}
	var member int
	if err := r.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_members WHERE conversation_id = ? AND user_id = ?`, conversationID, userID).Scan(&member); err != nil {
		return chat.MessagePage{}, err
	}
	if member == 0 {
		return chat.MessagePage{}, chat.ErrNotFound
	}
	query := messageSelect + ` WHERE m.conversation_id = ?`
	args := []any{conversationID}
	if before != nil {
		query += ` AND m.id < ?`
		args = append(args, *before)
	}
	query += ` ORDER BY m.id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return chat.MessagePage{}, err
	}
	type row struct {
		msg     chat.Message
		replyTo sql.NullInt64
	}
	var collected []row
	for rows.Next() {
		msg, replyTo, err := scanMessageBase(rows)
		if err != nil {
			rows.Close()
			return chat.MessagePage{}, err
		}
		collected = append(collected, row{msg: msg, replyTo: replyTo})
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return chat.MessagePage{}, err
	}
	rows.Close()
	var next *int64
	if len(collected) > limit {
		collected = collected[:limit]
		nextID := collected[limit-1].msg.ID
		next = &nextID
	}
	page := chat.MessagePage{Messages: make([]chat.Message, 0, len(collected)), NextBefore: next}
	for _, item := range collected {
		msg, err := r.enrichMessage(ctx, item.msg, item.replyTo)
		if err != nil {
			return chat.MessagePage{}, err
		}
		page.Messages = append(page.Messages, msg)
	}
	return page, nil
}

func (r *ChatRepo) Members(ctx context.Context, conversationID int64) ([]int64, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT user_id FROM conversation_members WHERE conversation_id = ? ORDER BY user_id`, conversationID)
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

func (r *ChatRepo) MarkRead(ctx context.Context, userID, conversationID, messageID int64) (chat.ReadMarker, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return chat.ReadMarker{}, err
	}
	defer tx.Rollback()
	var member int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM conversation_members WHERE conversation_id = ? AND user_id = ?`, conversationID, userID).Scan(&member); err != nil {
		return chat.ReadMarker{}, err
	}
	if member == 0 {
		return chat.ReadMarker{}, chat.ErrNotFound
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages WHERE id = ? AND conversation_id = ?`, messageID, conversationID).Scan(&exists); err != nil {
		return chat.ReadMarker{}, err
	}
	if exists == 0 {
		return chat.ReadMarker{}, chat.ErrNotFound
	}
	now := formatTime(time.Now().UTC())
	if _, err := tx.ExecContext(ctx, `INSERT INTO read_markers(conversation_id, user_id, last_read_message_id, read_at)
		VALUES (?, ?, ?, ?)
		ON CONFLICT(conversation_id, user_id) DO UPDATE SET
			last_read_message_id = excluded.last_read_message_id,
			read_at = excluded.read_at
		WHERE excluded.last_read_message_id > read_markers.last_read_message_id`,
		conversationID, userID, messageID, now); err != nil {
		return chat.ReadMarker{}, err
	}
	var marker chat.ReadMarker
	var readAt sql.NullString
	if err := tx.QueryRowContext(ctx, `SELECT conversation_id, user_id, last_read_message_id, read_at
		FROM read_markers WHERE conversation_id = ? AND user_id = ?`, conversationID, userID).
		Scan(&marker.ConversationID, &marker.UserID, &marker.LastReadMessageID, &readAt); err != nil {
		return chat.ReadMarker{}, err
	}
	marker.ReadAt = parseNullableTime(readAt)
	if err := tx.Commit(); err != nil {
		return chat.ReadMarker{}, err
	}
	return marker, nil
}

func (r *ChatRepo) ReadMarkers(ctx context.Context, userID int64) ([]chat.ReadMarker, error) {
	rows, err := r.db.QueryContext(ctx, `SELECT rm.conversation_id, rm.user_id, rm.last_read_message_id, rm.read_at
		FROM read_markers rm
		JOIN conversation_members viewer ON viewer.conversation_id = rm.conversation_id AND viewer.user_id = ?
		ORDER BY rm.conversation_id, rm.user_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chat.ReadMarker
	for rows.Next() {
		var m chat.ReadMarker
		var readAt sql.NullString
		if err := rows.Scan(&m.ConversationID, &m.UserID, &m.LastReadMessageID, &readAt); err != nil {
			return nil, err
		}
		m.ReadAt = parseNullableTime(readAt)
		out = append(out, m)
	}
	return out, rows.Err()
}

func isUniqueErr(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
