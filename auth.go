package main

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"net/http"
	"sync"
	"time"
)

const (
	sessionCookieName = "library_session_id"
	sessionIdleTTL    = 30 * time.Minute
)

type Session struct {
	ID         string
	UserID     int
	Username   string
	Role       string
	CSRFToken  string
	LastActive time.Time
}

type sessionStore struct {
	mu       sync.RWMutex
	sessions map[string]*Session
}

var sessions = &sessionStore{
	sessions: make(map[string]*Session),
}

func generateRandomToken(numBytes int) (string, error) {
	buf := make([]byte, numBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

func createSession(w http.ResponseWriter, userID int, username, role string) (*Session, error) {
	sid, err := generateRandomToken(32)
	if err != nil {
		return nil, err
	}
	csrf, err := generateRandomToken(32)
	if err != nil {
		return nil, err
	}

	sess := &Session{
		ID:         sid,
		UserID:     userID,
		Username:   username,
		Role:       role,
		CSRFToken:  csrf,
		LastActive: time.Now(),
	}

	sessions.mu.Lock()
	sessions.sessions[sid] = sess
	sessions.mu.Unlock()

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    sid,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(sessionIdleTTL.Seconds()),
	})

	return sess, nil
}

func getSession(r *http.Request) *Session {
	cookie, err := r.Cookie(sessionCookieName)
	if err != nil || cookie.Value == "" {
		return nil
	}

	now := time.Now()
	sessions.mu.Lock()
	defer sessions.mu.Unlock()

	sess, ok := sessions.sessions[cookie.Value]
	if !ok {
		return nil
	}

	if now.Sub(sess.LastActive) > sessionIdleTTL {
		delete(sessions.sessions, cookie.Value)
		return nil
	}

	sess.LastActive = now
	return sess
}

func destroySession(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		sessions.mu.Lock()
		delete(sessions.sessions, cookie.Value)
		sessions.mu.Unlock()
	}

	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})
}

func startSessionCleanup(interval time.Duration) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for range ticker.C {
			now := time.Now()
			sessions.mu.Lock()
			for id, sess := range sessions.sessions {
				if now.Sub(sess.LastActive) > sessionIdleTTL {
					delete(sessions.sessions, id)
				}
			}
			sessions.mu.Unlock()
		}
	}()
}

func csrfOK(r *http.Request, sess *Session) bool {
	if sess == nil || sess.CSRFToken == "" {
		return false
	}
	provided := r.Header.Get("X-CSRF-Token")
	if provided == "" {
		provided = r.FormValue("csrf_token")
	}
	if len(provided) != len(sess.CSRFToken) {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(provided), []byte(sess.CSRFToken)) == 1
}

func requireLogin(next func(http.ResponseWriter, *http.Request, *Session)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sess := getSession(r)
		if sess == nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}
		next(w, r, sess)
	}
}

func requireAdmin(next func(http.ResponseWriter, *http.Request, *Session)) http.HandlerFunc {
	return requireLogin(func(w http.ResponseWriter, r *http.Request, sess *Session) {
		if sess.Role != "admin" {
			http.Error(w, "Forbidden: admin access required", http.StatusForbidden)
			return
		}
		next(w, r, sess)
	})
}
