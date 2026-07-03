package httpapi

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

const (
	requestIDHeader = "X-Request-Id"
	requestIDBytes  = 8

	// Chat endpoints allow this many requests per IP per window - cheap
	// first line of the anti-abuse ladder (plan §8).
	rateLimitWindow      = time.Minute
	rateLimitMaxRequests = 30

	// rateLimiterMaxTracked caps the window map; expired entries are evicted
	// once it fills so spoofed keys cannot grow memory without bound.
	rateLimiterMaxTracked = 4096
)

// chain applies middleware right-to-left around a handler.
func chain(handler http.Handler, middlewares ...func(http.Handler) http.Handler) http.Handler {
	for index := len(middlewares) - 1; index >= 0; index-- {
		handler = middlewares[index](handler)
	}
	return handler
}

func withRequestID(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buffer := make([]byte, requestIDBytes)
		if _, err := rand.Read(buffer); err == nil {
			w.Header().Set(requestIDHeader, hex.EncodeToString(buffer))
		}
		next.ServeHTTP(w, r)
	})
}

func withRecovery(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if recovered := recover(); recovered != nil {
					logger.Error("panic recovered", "path", r.URL.Path, "panic", recovered)
					writeError(w, http.StatusInternalServerError, "internal_error", "something went wrong")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		headers := w.Header()
		headers.Set("X-Content-Type-Options", "nosniff")
		headers.Set("X-Frame-Options", "DENY")
		headers.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		next.ServeHTTP(w, r)
	})
}

// rateLimiter is a fixed-window per-IP counter. Mutex-protected in-memory
// state is deliberate: one process, one origin (plan §8).
type rateLimiter struct {
	mutex   sync.Mutex
	windows map[string]*rateWindow
}

type rateWindow struct {
	count   int
	resetAt time.Time
}

func newRateLimiter() *rateLimiter {
	return &rateLimiter{windows: map[string]*rateWindow{}}
}

func (limiter *rateLimiter) allow(clientKey string) bool {
	limiter.mutex.Lock()
	defer limiter.mutex.Unlock()

	now := time.Now()
	window, exists := limiter.windows[clientKey]
	if !exists || now.After(window.resetAt) {
		if len(limiter.windows) >= rateLimiterMaxTracked {
			limiter.evictExpired(now)
		}
		limiter.windows[clientKey] = &rateWindow{count: 1, resetAt: now.Add(rateLimitWindow)}
		return true
	}
	window.count++
	return window.count <= rateLimitMaxRequests
}

// evictExpired runs under the mutex when the map hits its cap.
func (limiter *rateLimiter) evictExpired(now time.Time) {
	for key, window := range limiter.windows {
		if now.After(window.resetAt) {
			delete(limiter.windows, key)
		}
	}
}

func (limiter *rateLimiter) middleware(resolveClientIP func(*http.Request) string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !limiter.allow(resolveClientIP(r)) {
			writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests, slow down")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// clientIP resolves the caller's address. X-Forwarded-For is client-supplied
// and trivially spoofable, so it is honored only when the deployment declares
// a trusted reverse proxy (TRUST_PROXY) - and then only its rightmost hop,
// the one appended by that proxy.
func (s *Server) clientIP(r *http.Request) string {
	if s.trustProxy {
		if forwarded := r.Header.Get("X-Forwarded-For"); forwarded != "" {
			hops := strings.Split(forwarded, ",")
			return strings.TrimSpace(hops[len(hops)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// requireAdmin authenticates the bearer token. Only FAILED attempts count
// against the limiter: brute force stays throttled while a legitimately
// authenticated admin UI is never rate-limited out of its own dashboard.
func (s *Server) requireAdmin(limiter *rateLimiter, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const bearerPrefix = "Bearer "
		authorization := r.Header.Get("Authorization")
		authorized := len(authorization) > len(bearerPrefix) &&
			authorization[:len(bearerPrefix)] == bearerPrefix &&
			timingSafeEqual(authorization[len(bearerPrefix):], s.adminToken)
		if !authorized {
			if !limiter.allow(s.clientIP(r)) {
				writeError(w, http.StatusTooManyRequests, "rate_limited", "too many requests, slow down")
				return
			}
			writeError(w, http.StatusUnauthorized, "unauthorized", "missing or invalid bearer token")
			return
		}
		next(w, r)
	})
}

// timingSafeEqual compares hashes so the check is constant-time regardless
// of where the strings diverge or how long they are.
func timingSafeEqual(candidate, expected string) bool {
	candidateSum := sha256.Sum256([]byte(candidate))
	expectedSum := sha256.Sum256([]byte(expected))
	return subtle.ConstantTimeCompare(candidateSum[:], expectedSum[:]) == 1
}
