// Package auth handles the single admin login and its sessions.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"

	"ipam/internal/store"
)

const CookieName = "ipam_session"

const (
	sessionTTL  = 7 * 24 * time.Hour
	maxFailures = 5
	failWindow  = time.Minute
)

var (
	ErrInvalidCredentials = errors.New("wrong username or password")
	ErrRateLimited        = errors.New("too many failed sign-ins; wait a minute and try again")
)

type Auth struct {
	st   *store.Store
	user string
	hash []byte
	now  func() time.Time

	mu        sync.Mutex
	failures  map[string][]time.Time // client IP → recent attempts (failed or in flight)
	lastPrune time.Time
}

// New hashes the admin password once; it is only kept in memory as a bcrypt hash.
func New(st *store.Store, user, password string) (*Auth, error) {
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	return &Auth{st: st, user: user, hash: hash, now: time.Now, failures: map[string][]time.Time{}}, nil
}

func (a *Auth) User() string { return a.user }

func hashToken(t string) string {
	h := sha256.Sum256([]byte(t))
	return hex.EncodeToString(h[:])
}

// recentFailures drops attempts older than the window and returns how many remain.
func (a *Auth) recentFailures(ip string, now time.Time) int {
	kept := a.failures[ip][:0]
	for _, t := range a.failures[ip] {
		if now.Sub(t) < failWindow {
			kept = append(kept, t)
		}
	}
	if len(kept) == 0 {
		delete(a.failures, ip)
	} else {
		a.failures[ip] = kept
	}
	return len(kept)
}

// release removes one reserved attempt after a successful login.
func (a *Auth) release(ip string, at time.Time) {
	a.mu.Lock()
	defer a.mu.Unlock()
	list := a.failures[ip]
	for i, t := range list {
		if t.Equal(at) {
			list = append(list[:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(a.failures, ip)
	} else {
		a.failures[ip] = list
	}
}

func (a *Auth) Login(ctx context.Context, user, pass, clientIP string) (string, time.Time, error) {
	now := a.now()
	a.mu.Lock()
	if now.Sub(a.lastPrune) >= failWindow {
		for ip := range a.failures {
			a.recentFailures(ip, now)
		}
		a.lastPrune = now
	}
	if a.recentFailures(clientIP, now) >= maxFailures {
		a.mu.Unlock()
		return "", time.Time{}, ErrRateLimited
	}
	// Reserve the attempt before the slow bcrypt check so parallel requests
	// cannot all pass the limit; the reservation is released on success.
	a.failures[clientIP] = append(a.failures[clientIP], now)
	a.mu.Unlock()

	userOK := subtle.ConstantTimeCompare([]byte(user), []byte(a.user)) == 1
	passOK := bcrypt.CompareHashAndPassword(a.hash, []byte(pass)) == nil
	if !userOK || !passOK {
		return "", time.Time{}, ErrInvalidCredentials
	}
	a.release(clientIP, now)
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", time.Time{}, err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := now.Add(sessionTTL)
	if err := a.st.CreateSession(ctx, hashToken(token), expires); err != nil {
		return "", time.Time{}, err
	}
	if err := a.st.PurgeExpiredSessions(ctx, now); err != nil {
		slog.Warn("purging expired sessions", "err", err)
	}
	return token, expires, nil
}

func (a *Auth) Logout(ctx context.Context, token string) error {
	return a.st.DeleteSession(ctx, hashToken(token))
}

func (a *Auth) Valid(ctx context.Context, token string) bool {
	if token == "" {
		return false
	}
	ok, err := a.st.SessionValid(ctx, hashToken(token), a.now())
	if err != nil {
		slog.Error("checking session", "err", err)
		return false
	}
	return ok
}

func (a *Auth) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(CookieName)
		if err != nil || !a.Valid(r.Context(), c.Value) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusUnauthorized)
			w.Write([]byte(`{"error":"not signed in"}`))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func SetCookie(w http.ResponseWriter, token string, expires time.Time) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: token, Path: "/", Expires: expires,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}

func ClearCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: CookieName, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, SameSite: http.SameSiteStrictMode,
	})
}
