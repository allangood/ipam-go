package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"ipam/internal/store"
)

var ctx = context.Background()

func newAuth(t *testing.T) (*Auth, *time.Time) {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	a, err := New(st, "admin", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return now }
	return a, &now
}

func TestLoginAndSession(t *testing.T) {
	a, now := newAuth(t)
	token, exp, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	if err != nil || len(token) < 40 || !exp.Equal(now.Add(7*24*time.Hour)) {
		t.Fatalf("login: %q %v %v", token, exp, err)
	}
	if !a.Valid(ctx, token) || a.Valid(ctx, token+"x") || a.Valid(ctx, "") {
		t.Fatal("validity wrong")
	}
	*now = now.Add(7*24*time.Hour + time.Second)
	if a.Valid(ctx, token) {
		t.Fatal("session must expire after 7 days")
	}
}

func TestLogout(t *testing.T) {
	a, _ := newAuth(t)
	token, _, _ := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	if err := a.Logout(ctx, token); err != nil {
		t.Fatal(err)
	}
	if a.Valid(ctx, token) {
		t.Fatal("logged-out session still valid")
	}
}

func TestWrongCredentials(t *testing.T) {
	a, _ := newAuth(t)
	if _, _, err := a.Login(ctx, "admin", "nope", "10.0.0.2"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, _, err := a.Login(ctx, "root", "s3cret", "10.0.0.2"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong user: %v", err)
	}
}

func TestRateLimit(t *testing.T) {
	a, now := newAuth(t)
	for i := 0; i < 5; i++ {
		a.Login(ctx, "admin", "nope", "10.0.0.2")
	}
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2"); !errors.Is(err, ErrRateLimited) {
		t.Fatalf("6th attempt must be refused even with the right password: %v", err)
	}
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.3"); err != nil {
		t.Fatalf("other clients are not affected: %v", err)
	}
	*now = now.Add(61 * time.Second)
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2"); err != nil {
		t.Fatalf("after a minute the client may try again: %v", err)
	}
}

func TestMiddleware(t *testing.T) {
	a, _ := newAuth(t)
	h := a.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest("GET", "/api/x", nil))
	if rec.Code != 401 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("no cookie: %d %s", rec.Code, rec.Header().Get("Content-Type"))
	}
	token, exp, _ := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	set := httptest.NewRecorder()
	SetCookie(set, token, exp)
	c := set.Result().Cookies()[0]
	if !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Name != CookieName || c.Path != "/" {
		t.Fatalf("cookie attributes: %+v", c)
	}
	req := httptest.NewRequest("GET", "/api/x", nil)
	req.AddCookie(c)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("with cookie: %d", rec.Code)
	}
}
