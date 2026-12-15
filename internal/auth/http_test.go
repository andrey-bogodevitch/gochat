package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func testAuthHTTP(t *testing.T) (*Service, *Handler, *User) {
	t.Helper()
	repo := newFakeRepo()
	svc := NewService(repo, nil, ServiceConfig{SessionTTL: time.Hour, InviteTTL: time.Hour})
	admin, err := svc.BootstrapAdmin(context.Background(), "admin", "Admin", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	h := NewHandler(svc, "http://example.test", false)
	return svc, h, &admin
}

func doJSON(t *testing.T, h http.Handler, method, path string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sessionCookie(t *testing.T, rec *httptest.ResponseRecorder) *http.Cookie {
	t.Helper()
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	t.Fatalf("no session cookie in %+v", rec.Result().Cookies())
	return nil
}

func TestAuthHTTP(t *testing.T) {
	svc, h, admin := testAuthHTTP(t)
	routes := h.Routes()

	login := doJSON(t, routes, "POST", "/api/auth/login", map[string]string{"login": "admin", "password": "correct horse battery"}, nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login = %d %s", login.Code, login.Body.String())
	}
	cookie := sessionCookie(t, login)
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Secure {
		t.Fatalf("cookie = %+v", cookie)
	}
	me := doJSON(t, routes, "GET", "/api/auth/me", nil, cookie)
	if me.Code != http.StatusOK {
		t.Fatalf("me = %d %s", me.Code, me.Body.String())
	}
	var meBody struct {
		User User `json:"user"`
	}
	if err := json.Unmarshal(me.Body.Bytes(), &meBody); err != nil || meBody.User.ID != admin.ID {
		t.Fatalf("me body = %s err=%v", me.Body.String(), err)
	}
	bad := doJSON(t, routes, "POST", "/api/auth/login", map[string]string{"login": "admin", "password": "wrong password"}, nil)
	if bad.Code != http.StatusUnauthorized {
		t.Fatalf("bad login = %d", bad.Code)
	}
	unauthenticated := doJSON(t, routes, "GET", "/api/auth/me", nil, nil)
	if unauthenticated.Code != http.StatusUnauthorized {
		t.Fatalf("me without cookie = %d", unauthenticated.Code)
	}
	logout := doJSON(t, routes, "POST", "/api/auth/logout", nil, cookie)
	if logout.Code != http.StatusNoContent {
		t.Fatalf("logout = %d", logout.Code)
	}
	if meAgain := doJSON(t, routes, "GET", "/api/auth/me", nil, cookie); meAgain.Code != http.StatusUnauthorized {
		t.Fatalf("me after logout = %d", meAgain.Code)
	}
	_ = svc
}

func TestAdminHTTP(t *testing.T) {
	svc, h, admin := testAuthHTTP(t)
	routes := h.Routes()
	login := doJSON(t, routes, "POST", "/api/auth/login", map[string]string{"login": "admin", "password": "correct horse battery"}, nil)
	adminCookie := sessionCookie(t, login)

	created := doJSON(t, routes, "POST", "/api/admin/invites", nil, adminCookie)
	if created.Code != http.StatusCreated {
		t.Fatalf("create invite = %d %s", created.Code, created.Body.String())
	}
	var inviteBody struct {
		Invite          Invite `json:"invite"`
		Token           string `json:"token"`
		RegistrationURL string `json:"registration_url"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &inviteBody); err != nil {
		t.Fatal(err)
	}
	if inviteBody.Token == "" || inviteBody.Invite.ID == 0 || inviteBody.RegistrationURL == "" {
		t.Fatalf("invite body = %+v", inviteBody)
	}
	list := doJSON(t, routes, "GET", "/api/admin/invites", nil, adminCookie)
	if list.Code != http.StatusOK || !bytes.Contains(list.Body.Bytes(), []byte(`"invites"`)) {
		t.Fatalf("list invites = %d %s", list.Code, list.Body.String())
	}
	invitesURL := "/api/admin/invites/" + strconv.FormatInt(inviteBody.Invite.ID, 10)
	revoked := doJSON(t, routes, "DELETE", invitesURL, nil, adminCookie)
	if revoked.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d %s", revoked.Code, revoked.Body.String())
	}

	// Register via a fresh invite and confirm non-admin cannot use admin routes.
	inv2, raw2, err := svc.CreateInvite(context.Background(), admin.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = inv2
	reg := doJSON(t, routes, "POST", "/api/auth/register", map[string]string{
		"invite_token": raw2, "login": "bob", "display_name": "Bob", "password": "correct horse battery",
	}, nil)
	if reg.Code != http.StatusOK {
		t.Fatalf("register = %d %s", reg.Code, reg.Body.String())
	}
	bobCookie := sessionCookie(t, reg)
	if code := doJSON(t, routes, "GET", "/api/admin/users", nil, bobCookie).Code; code != http.StatusForbidden {
		t.Fatalf("non-admin users = %d", code)
	}
	users := doJSON(t, routes, "GET", "/api/admin/users", nil, adminCookie)
	if users.Code != http.StatusOK || !bytes.Contains(users.Body.Bytes(), []byte("bob")) {
		t.Fatalf("users = %d %s", users.Code, users.Body.String())
	}
	var usersBody struct {
		Users []User `json:"users"`
	}
	if err := json.Unmarshal(users.Body.Bytes(), &usersBody); err != nil {
		t.Fatal(err)
	}
	var bobID int64
	for _, u := range usersBody.Users {
		if u.Login == "bob" {
			bobID = u.ID
		}
	}
	deact := doJSON(t, routes, "POST", "/api/admin/users/"+strconv.FormatInt(bobID, 10)+"/deactivate", nil, adminCookie)
	if deact.Code != http.StatusNoContent {
		t.Fatalf("deactivate = %d %s", deact.Code, deact.Body.String())
	}
	if code := doJSON(t, routes, "GET", "/api/auth/me", nil, bobCookie).Code; code != http.StatusUnauthorized {
		t.Fatalf("disabled me = %d", code)
	}
}

func TestHTTPOriginAndRateLimits(t *testing.T) {
	_, h, _ := testAuthHTTP(t)
	routes := h.Routes()
	req := httptest.NewRequest("POST", "/api/auth/login", bytes.NewBufferString(`{"login":"admin","password":"correct horse battery"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "http://evil.test")
	rec := httptest.NewRecorder()
	routes.ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("foreign origin = %d", rec.Code)
	}
	var last int
	for i := 0; i < 12; i++ {
		last = doJSON(t, routes, "POST", "/api/auth/login", map[string]string{"login": "rate-me", "password": "wrong password"}, nil).Code
	}
	if last != http.StatusTooManyRequests {
		t.Fatalf("rate limit code = %d", last)
	}
}
