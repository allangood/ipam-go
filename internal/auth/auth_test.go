package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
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
	if c.Secure || !c.Expires.Equal(exp) {
		t.Fatalf("cookie secure/expires: %+v", c)
	}
	clr := httptest.NewRecorder()
	ClearCookie(clr)
	if cc := clr.Result().Cookies()[0]; cc.MaxAge >= 0 {
		t.Fatalf("ClearCookie MaxAge: %d", cc.MaxAge)
	}
	req := httptest.NewRequest("GET", "/api/x", nil)
	req.AddCookie(c)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != 204 {
		t.Fatalf("with cookie: %d", rec.Code)
	}
}

func TestRateLimitConcurrent(t *testing.T) {
	a, _ := newAuth(t)
	var wg sync.WaitGroup
	var mu sync.Mutex
	counts := map[error]int{}
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := a.Login(ctx, "admin", "nope", "10.0.0.2")
			mu.Lock()
			counts[err]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	if counts[ErrInvalidCredentials] != 5 || counts[ErrRateLimited] != 15 {
		t.Fatalf("got %v", counts)
	}
}

func TestSuccessAfterFewFailures(t *testing.T) {
	a, _ := newAuth(t)
	for i := 0; i < 4; i++ {
		a.Login(ctx, "admin", "nope", "10.0.0.2")
	}
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.2"); err != nil {
		t.Fatal(err)
	}
	if len(a.failures["10.0.0.2"]) != 4 {
		t.Fatalf("reservation not released: %d", len(a.failures["10.0.0.2"]))
	}
}

func TestLimiterPrunesIdleIPs(t *testing.T) {
	a, now := newAuth(t)
	for i := 0; i < 50; i++ {
		a.Login(ctx, "admin", "nope", "10.1.0."+string(rune('A'+i)))
	}
	if len(a.failures) != 50 {
		t.Fatalf("setup: %d", len(a.failures))
	}
	*now = now.Add(2 * time.Minute)
	if _, _, err := a.Login(ctx, "admin", "s3cret", "10.0.0.9"); err != nil {
		t.Fatal(err)
	}
	if len(a.failures) != 0 {
		t.Fatalf("map not pruned: %d", len(a.failures))
	}
}

func TestLoginPurgesExpiredSessions(t *testing.T) {
	a, now := newAuth(t)
	old, _, _ := a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	*now = now.Add(8 * 24 * time.Hour)
	a.Login(ctx, "admin", "s3cret", "10.0.0.2")
	ok, _ := a.st.SessionValid(ctx, hashToken(old), now.Add(-9*24*time.Hour))
	if ok {
		t.Fatal("expired session row still present")
	}
}
