package auth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const sessionCookieName = "gochat_session"

type contextKey string

const (
	userContextKey    contextKey = "auth.user"
	sessionContextKey contextKey = "auth.session"
)

type Handler struct {
	service         *Service
	publicURL       string
	secureCookies   bool
	loginLimiter    *limiter
	registerLimiter *limiter
}

type limiter struct {
	mu      sync.Mutex
	entries map[string][]time.Time
	limit   int
	window  time.Duration
}

func newLimiter(limit int, window time.Duration) *limiter {
	return &limiter{entries: map[string][]time.Time{}, limit: limit, window: window}
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	cutoff := now.Add(-l.window)
	kept := l.entries[key][:0]
	for _, t := range l.entries[key] {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.limit {
		l.entries[key] = kept
		return false
	}
	l.entries[key] = append(kept, now)
	return true
}

func NewHandler(service *Service, publicURL string, secureCookies bool) *Handler {
	return &Handler{
		service:         service,
		publicURL:       strings.TrimRight(publicURL, "/"),
		secureCookies:   secureCookies,
		loginLimiter:    newLimiter(10, time.Minute),
		registerLimiter: newLimiter(10, time.Minute),
	}
}

func UserFromContext(ctx context.Context) (User, bool) {
	u, ok := ctx.Value(userContextKey).(User)
	return u, ok
}

func SessionFromContext(ctx context.Context) (SessionContext, bool) {
	s, ok := ctx.Value(sessionContextKey).(SessionContext)
	return s, ok
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if value != nil {
		_ = json.NewEncoder(w).Encode(value)
	}
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := "internal_error"
	switch {
	case errors.Is(err, ErrValidation):
		status, code = http.StatusBadRequest, "validation_error"
	case errors.Is(err, ErrInvalidCredentials):
		status, code = http.StatusUnauthorized, "invalid_credentials"
	case errors.Is(err, ErrInvalidInvite):
		status, code = http.StatusBadRequest, "invalid_invite"
	case errors.Is(err, ErrForbidden):
		status, code = http.StatusForbidden, "forbidden"
	case errors.Is(err, ErrNotFound):
		status, code = http.StatusNotFound, "not_found"
	case errors.Is(err, ErrAlreadyInitialized):
		status, code = http.StatusConflict, "already_initialized"
	}
	writeJSON(w, status, map[string]string{"error": code})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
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

func (h *Handler) sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		origin := r.Header.Get("Origin")
		if origin != "" && !h.allowedOrigin(r, origin) {
			writeJSON(w, http.StatusForbidden, map[string]string{"error": "bad_origin"})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (h *Handler) allowedOrigin(r *http.Request, origin string) bool {
	if strings.EqualFold(origin, h.publicURL) {
		return true
	}
	parsed, err := url.Parse(origin)
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return false
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	return strings.EqualFold(parsed.Scheme+"://"+parsed.Host, scheme+"://"+r.Host)
}

func (h *Handler) setSessionCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: token, Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: h.secureCookies, Expires: expires,
	})
}

func (h *Handler) clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/", HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: h.secureCookies, MaxAge: -1,
	})
}

func (h *Handler) requireUser(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(sessionCookieName)
		if err != nil || cookie.Value == "" {
			writeError(w, ErrInvalidCredentials)
			return
		}
		user, session, err := h.service.AuthenticateSession(r.Context(), cookie.Value)
		if err != nil {
			h.clearSessionCookie(w)
			writeError(w, ErrInvalidCredentials)
			return
		}
		ctx := context.WithValue(r.Context(), userContextKey, user)
		ctx = context.WithValue(ctx, sessionContextKey, SessionContext{
			RawToken: cookie.Value, TokenHash: session.TokenHash, ExpiresAt: session.ExpiresAt,
		})
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func (h *Handler) requireAdmin(next http.Handler) http.Handler {
	return h.requireUser(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, _ := UserFromContext(r.Context())
		if user.Role != RoleAdmin || !user.Active {
			writeError(w, ErrForbidden)
			return
		}
		next.ServeHTTP(w, r)
	}))
}

// RequireUser exposes the authentication middleware to the composition layer.
func (h *Handler) RequireUser(next http.Handler) http.Handler { return h.requireUser(next) }

// RequireAdmin exposes the admin middleware to the composition layer.
func (h *Handler) RequireAdmin(next http.Handler) http.Handler { return h.requireAdmin(next) }

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

func (h *Handler) wrapMutation(next http.Handler) http.Handler {
	return h.sameOrigin(next)
}

func (h *Handler) Routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("POST /api/auth/register", h.wrapMutation(http.HandlerFunc(h.register)))
	mux.Handle("POST /api/auth/login", h.wrapMutation(http.HandlerFunc(h.login)))
	mux.Handle("POST /api/auth/logout", h.wrapMutation(h.requireUser(http.HandlerFunc(h.logout))))
	mux.Handle("GET /api/auth/me", h.requireUser(http.HandlerFunc(h.me)))
	mux.Handle("POST /api/auth/password", h.wrapMutation(h.requireUser(http.HandlerFunc(h.changePassword))))
	mux.Handle("POST /api/admin/invites", h.wrapMutation(h.requireAdmin(http.HandlerFunc(h.createInvite))))
	mux.Handle("GET /api/admin/invites", h.requireAdmin(http.HandlerFunc(h.listInvites)))
	mux.Handle("DELETE /api/admin/invites/{id}", h.wrapMutation(h.requireAdmin(http.HandlerFunc(h.revokeInvite))))
	mux.Handle("GET /api/admin/users", h.requireAdmin(http.HandlerFunc(h.listUsers)))
	mux.Handle("POST /api/admin/users/{id}/deactivate", h.wrapMutation(h.requireAdmin(http.HandlerFunc(h.deactivateUser))))
	return mux
}

func (h *Handler) register(w http.ResponseWriter, r *http.Request) {
	if !h.registerLimiter.allow(clientIP(r), time.Now()) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
		return
	}
	var body struct {
		InviteToken string `json:"invite_token"`
		Login       string `json:"login"`
		DisplayName string `json:"display_name"`
		Password    string `json:"password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	token, user, expires, err := h.service.Register(r.Context(), body.InviteToken, body.Login, body.DisplayName, body.Password)
	if err != nil {
		writeError(w, err)
		return
	}
	h.setSessionCookie(w, token, expires)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (h *Handler) login(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	key := clientIP(r) + "|" + strings.ToLower(strings.TrimSpace(body.Login))
	if !h.loginLimiter.allow(key, time.Now()) {
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "rate_limited"})
		return
	}
	token, user, expires, err := h.service.Login(r.Context(), body.Login, body.Password)
	if err != nil {
		writeError(w, err)
		return
	}
	h.setSessionCookie(w, token, expires)
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (h *Handler) logout(w http.ResponseWriter, r *http.Request) {
	cookie, _ := r.Cookie(sessionCookieName)
	if cookie != nil {
		if err := h.service.Logout(r.Context(), cookie.Value); err != nil {
			writeError(w, err)
			return
		}
	}
	h.clearSessionCookie(w)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFromContext(r.Context())
	writeJSON(w, http.StatusOK, map[string]any{"user": user})
}

func (h *Handler) changePassword(w http.ResponseWriter, r *http.Request) {
	user, _ := UserFromContext(r.Context())
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil {
		writeError(w, ErrInvalidCredentials)
		return
	}
	var body struct {
		OldPassword string `json:"current_password"`
		NewPassword string `json:"new_password"`
	}
	if err := decodeJSON(w, r, &body); err != nil {
		writeError(w, err)
		return
	}
	if err := h.service.ChangePassword(r.Context(), user.ID, cookie.Value, body.OldPassword, body.NewPassword); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) createInvite(w http.ResponseWriter, r *http.Request) {
	admin, _ := UserFromContext(r.Context())
	invite, raw, err := h.service.CreateInvite(r.Context(), admin.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	registrationURL := h.publicURL + "/register?invite=" + url.QueryEscape(raw)
	writeJSON(w, http.StatusCreated, map[string]any{
		"invite": invite, "token": raw, "registration_url": registrationURL,
	})
}

func (h *Handler) listInvites(w http.ResponseWriter, r *http.Request) {
	admin, _ := UserFromContext(r.Context())
	invites, err := h.service.ListInvites(r.Context(), admin.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	if invites == nil {
		invites = []Invite{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"invites": invites})
}

func parseID(raw string) (int64, error) {
	id, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || id <= 0 {
		return 0, ErrValidation
	}
	return id, nil
}

func (h *Handler) revokeInvite(w http.ResponseWriter, r *http.Request) {
	admin, _ := UserFromContext(r.Context())
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := h.service.RevokeInvite(r.Context(), admin.ID, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) listUsers(w http.ResponseWriter, r *http.Request) {
	admin, _ := UserFromContext(r.Context())
	users, err := h.service.ListUsers(r.Context(), admin.ID)
	if err != nil {
		writeError(w, err)
		return
	}
	if users == nil {
		users = []User{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": users})
}

func (h *Handler) deactivateUser(w http.ResponseWriter, r *http.Request) {
	admin, _ := UserFromContext(r.Context())
	id, err := parseID(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	if err := h.service.DeactivateUser(r.Context(), admin.ID, id); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
