package httpapi

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestRateLimiter_BlocksAboveLimit(t *testing.T) {
	limiter := newRateLimiter()
	for request := 0; request < rateLimitMaxRequests; request++ {
		assert.True(t, limiter.allow("10.0.0.1"))
	}
	assert.False(t, limiter.allow("10.0.0.1"))
	assert.True(t, limiter.allow("10.0.0.2"), "other clients keep their own window")
}

func TestRateLimiter_EvictsExpiredWindowsAtCap(t *testing.T) {
	limiter := newRateLimiter()
	expired := time.Now().Add(-time.Minute)
	for index := 0; index < rateLimiterMaxTracked; index++ {
		limiter.windows[string(rune(index))+"key"] = &rateWindow{count: 1, resetAt: expired}
	}

	assert.True(t, limiter.allow("fresh-client"))
	assert.Less(t, len(limiter.windows), rateLimiterMaxTracked,
		"expired windows must be evicted so spoofed keys cannot grow memory unbounded")
}

func TestClientIP_HonorsForwardedForOnlyBehindTrustedProxy(t *testing.T) {
	request := httptest.NewRequest("GET", "/", nil)
	request.RemoteAddr = "203.0.113.9:4242"
	request.Header.Set("X-Forwarded-For", "1.2.3.4, 5.6.7.8")

	direct := &Server{trustProxy: false}
	assert.Equal(t, "203.0.113.9", direct.clientIP(request), "spoofable header ignored without a trusted proxy")

	proxied := &Server{trustProxy: true}
	assert.Equal(t, "5.6.7.8", proxied.clientIP(request), "rightmost hop is the one the trusted proxy appended")
}

func TestTimingSafeEqual(t *testing.T) {
	assert.True(t, timingSafeEqual("secret-token", "secret-token"))
	assert.False(t, timingSafeEqual("secret-token", "secret-tokeN"))
	assert.False(t, timingSafeEqual("short", "secret-token"))
}
