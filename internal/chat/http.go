package chat

import (
	"encoding/json"
	"errors"
	"io"
	"mime"
	"net/http"
	"os"
	"strconv"
	"strings"

	"gochat/internal/auth"
)

type Handler struct {
	service            *Service
	files              AttachmentStore
	maxMultipartMemory int64
	publicURL          string
}

func NewHandler(service *Service, files AttachmentStore, maxMultipartMemory int64, publicURL ...string) *Handler {
	if maxMultipartMemory <= 0 {
		maxMultipartMemory = 1 << 20
	}
	h := &Handler{service: service, files: files, maxMultipartMemory: maxMultipartMemory}
	if len(publicURL) > 0 {
		h.publicURL = strings.TrimRight(publicURL[0], "/")
	}
	return h
}

func (h *Handler) SetPublicURL(publicURL string) {
	h.publicURL = strings.TrimRight(publicURL, "/")
}

func writeChatJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if value != nil {
		_ = json.NewEncoder(w).Encode(value)
	}
}

func writeChatError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, ErrValidation):
		status, code = http.StatusBadRequest, "validation_error"
	case errors.Is(err, ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, ErrConflict):
		status, code = http.StatusConflict, "conflict"
	}
	writeChatJSON(w, status, map[string]string{"error": code})
}

func decodeChatJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return ErrValidation
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return ErrValidation
	}
	return nil
}

func parsePositiveID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrValidation
	}
	return id, nil
}

func (h *Handler) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && !originAllowed(r, origin, h.publicURL) {
			writeChatJSON(w, http.StatusForbidden, map[string]string{"error": "bad_origin"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) Register(mux *http.ServeMux, requireUser func(http.Handler) http.Handler) {
	mux.Handle("GET /api/conversations", requireUser(http.HandlerFunc(h.listConversations)))
	mux.Handle("POST /api/conversations/direct", requireUser(h.sameOrigin(http.HandlerFunc(h.openDirect))))
	mux.Handle("GET /api/conversations/{id}/messages", requireUser(http.HandlerFunc(h.history)))
	mux.Handle("POST /api/conversations/{id}/messages", requireUser(h.sameOrigin(http.HandlerFunc(h.createMessage))))
	mux.Handle("POST /api/conversations/{id}/read", requireUser(h.sameOrigin(http.HandlerFunc(h.markRead))))
	mux.Handle("PATCH /api/messages/{id}", requireUser(h.sameOrigin(http.HandlerFunc(h.updateMessage))))
	mux.Handle("DELETE /api/messages/{id}", requireUser(h.sameOrigin(http.HandlerFunc(h.deleteMessage))))
	mux.Handle("POST /api/messages/{id}/reactions", requireUser(h.sameOrigin(http.HandlerFunc(h.addReaction))))
	mux.Handle("DELETE /api/messages/{id}/reactions", requireUser(h.sameOrigin(http.HandlerFunc(h.removeReaction))))
	mux.Handle("GET /api/attachments/{id}", requireUser(http.HandlerFunc(h.downloadAttachment)))
}

func actorFromRequest(w http.ResponseWriter, r *http.Request) (int64, bool) {
	user, ok := auth.UserFromContext(r.Context())
	if !ok {
		writeChatJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return 0, false
	}
	return user.ID, true
}

func (h *Handler) listConversations(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	convs, err := h.service.Conversations(r.Context(), actorID)
	if err != nil {
		writeChatError(w, err)
		return
	}
	if convs == nil {
		convs = []Conversation{}
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"conversations": convs})
}

func (h *Handler) openDirect(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	var body struct {
		UserID int64 `json:"user_id"`
	}
	if err := decodeChatJSON(w, r, &body); err != nil {
		writeChatError(w, err)
		return
	}
	conv, err := h.service.DirectConversation(r.Context(), actorID, body.UserID)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"conversation": conv})
}

func (h *Handler) history(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	convID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	var before *int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		id, err := parsePositiveID(raw)
		if err != nil {
			writeChatError(w, err)
			return
		}
		before = &id
	}
	limit := 0
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 {
			writeChatError(w, ErrValidation)
			return
		}
		limit = n
	}
	page, err := h.service.History(r.Context(), actorID, convID, before, limit)
	if err != nil {
		writeChatError(w, err)
		return
	}
	if page.Messages == nil {
		page.Messages = []Message{}
	}
	writeChatJSON(w, http.StatusOK, page)
}

func (h *Handler) createMessage(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	convID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	clientKey := r.Header.Get("Idempotency-Key")
	contentType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	var input MessageInput
	var saved []Attachment
	if contentType == "multipart/form-data" {
		limits := h.service.Limits()
		maxBody := int64(limits.MaxFilesPerMessage)*limits.MaxFileSize + (1 << 20)
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		if err := r.ParseMultipartForm(h.maxMultipartMemory); err != nil {
			writeChatError(w, ErrValidation)
			return
		}
		defer func() {
			if r.MultipartForm != nil {
				_ = r.MultipartForm.RemoveAll()
			}
		}()
		input.Body = r.FormValue("body")
		if raw := r.FormValue("reply_to_id"); raw != "" {
			id, err := parsePositiveID(raw)
			if err != nil {
				writeChatError(w, err)
				return
			}
			input.ReplyToID = &id
		}
		if clientKey == "" {
			clientKey = r.FormValue("client_key")
		}
		headers := r.MultipartForm.File["files"]
		if len(headers) > limits.MaxFilesPerMessage {
			writeChatError(w, ErrValidation)
			return
		}
		cleanup := func() {
			if h.files == nil {
				return
			}
			for _, a := range saved {
				_ = h.files.Delete(r.Context(), a.StorageKey)
			}
		}
		for _, header := range headers {
			if h.files == nil {
				cleanup()
				writeChatError(w, ErrValidation)
				return
			}
			file, err := header.Open()
			if err != nil {
				cleanup()
				writeChatError(w, ErrValidation)
				return
			}
			att, err := h.files.Save(r.Context(), actorID, header.Filename, file)
			file.Close()
			if err != nil {
				cleanup()
				writeChatError(w, err)
				return
			}
			saved = append(saved, att)
		}
		input.Attachments = saved
	} else {
		if err := decodeChatJSON(w, r, &input); err != nil {
			writeChatError(w, err)
			return
		}
		if clientKey == "" {
			clientKey = input.ClientKey
		}
	}
	input.ClientKey = clientKey
	msg, err := h.service.CreateMessage(r.Context(), actorID, convID, input)
	if err != nil {
		if h.files != nil {
			for _, a := range saved {
				_ = h.files.Delete(r.Context(), a.StorageKey)
			}
		}
		writeChatError(w, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (h *Handler) markRead(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	convID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	var body struct {
		MessageID int64 `json:"message_id"`
	}
	if err := decodeChatJSON(w, r, &body); err != nil {
		writeChatError(w, err)
		return
	}
	marker, err := h.service.MarkRead(r.Context(), actorID, convID, body.MessageID)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"marker": marker})
}

func (h *Handler) updateMessage(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	messageID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	var body struct {
		ConversationID int64  `json:"conversation_id"`
		Body           string `json:"body"`
	}
	if err := decodeChatJSON(w, r, &body); err != nil {
		writeChatError(w, err)
		return
	}
	msg, err := h.service.UpdateMessage(r.Context(), actorID, body.ConversationID, messageID, body.Body)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (h *Handler) deleteMessage(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	messageID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	convID, err := parsePositiveID(r.URL.Query().Get("conversation_id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	if _, err := h.service.DeleteMessage(r.Context(), actorID, convID, messageID); err != nil {
		writeChatError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) addReaction(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	messageID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	var body struct {
		ConversationID int64  `json:"conversation_id"`
		Emoji          string `json:"emoji"`
	}
	if err := decodeChatJSON(w, r, &body); err != nil {
		writeChatError(w, err)
		return
	}
	msg, err := h.service.AddReaction(r.Context(), actorID, body.ConversationID, messageID, body.Emoji)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (h *Handler) removeReaction(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	messageID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	var body struct {
		ConversationID int64  `json:"conversation_id"`
		Emoji          string `json:"emoji"`
	}
	if err := decodeChatJSON(w, r, &body); err != nil {
		writeChatError(w, err)
		return
	}
	msg, err := h.service.RemoveReaction(r.Context(), actorID, body.ConversationID, messageID, body.Emoji)
	if err != nil {
		writeChatError(w, err)
		return
	}
	writeChatJSON(w, http.StatusOK, map[string]any{"message": msg})
}

func (h *Handler) downloadAttachment(w http.ResponseWriter, r *http.Request) {
	actorID, ok := actorFromRequest(w, r)
	if !ok {
		return
	}
	attachmentID, err := parsePositiveID(r.PathValue("id"))
	if err != nil {
		writeChatError(w, err)
		return
	}
	attachment, reader, err := h.service.OpenAttachment(r.Context(), actorID, attachmentID)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			writeChatError(w, ErrNotFound)
			return
		}
		writeChatError(w, err)
		return
	}
	defer reader.Close()
	contentType := attachment.MIME
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	disposition := "attachment"
	if attachment.Inline {
		disposition = "inline"
	}
	value := mime.FormatMediaType(disposition, map[string]string{"filename": attachment.Name})
	if value == "" {
		value = "attachment"
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Content-Disposition", value)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = io.Copy(w, reader)
}
