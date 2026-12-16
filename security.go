package main

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

type loginAttempt struct {
	failures []time.Time
}

type rateLimiter struct {
	mu       sync.Mutex
	attempts map[string]*loginAttempt
	maxFail  int
	window   time.Duration
}

func newRateLimiter(maxFail int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		attempts: make(map[string]*loginAttempt),
		maxFail:  maxFail,
		window:   window,
	}
}

func clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr))
	if err != nil {
		return strings.TrimSpace(r.RemoteAddr)
	}
	return host
}

func (rl *rateLimiter) allow(ip string) bool {
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	entry, ok := rl.attempts[ip]
	if !ok {
		return true
	}

	valid := entry.failures[:0]
	for _, t := range entry.failures {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}
	entry.failures = valid

	if len(entry.failures) == 0 {
		delete(rl.attempts, ip)
		return true
	}
	return len(entry.failures) < rl.maxFail
}

func (rl *rateLimiter) recordFailure(ip string) {
	now := time.Now()
	cutoff := now.Add(-rl.window)

	rl.mu.Lock()
	defer rl.mu.Unlock()

	entry, ok := rl.attempts[ip]
	if !ok {
		entry = &loginAttempt{}
		rl.attempts[ip] = entry
	}

	valid := entry.failures[:0]
	for _, t := range entry.failures {
		if t.After(cutoff) {
			valid = append(valid, t)
		}
	}
	valid = append(valid, now)
	entry.failures = valid
}

func (rl *rateLimiter) reset(ip string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	delete(rl.attempts, ip)
}

var loginLimiter = newRateLimiter(5, time.Minute)

var loanMutationLimiter = newRateLimiter(20, time.Minute)

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https: data:; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

func limitBody(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && maxBytes > 0 {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}
