package middleware

import (
	"math"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/alex-bogatiuk/metapus/internal/core/apperror"
)

// rateBucket tracks token-bucket state per key.
type rateBucket struct {
	tokens    float64
	lastCheck time.Time
}

// RateLimiter provides in-memory token-bucket rate limiting per IP.
// Suitable for single-instance deployments. For multi-instance, replace
// the in-memory map with Redis (GCRA algorithm).
type RateLimiter struct {
	mu          sync.Mutex
	buckets     map[string]*rateBucket
	rate        float64 // tokens per second
	burst       int     // max tokens (bucket capacity)
	nextCleanup time.Time
	now         func() time.Time
}

// NewRateLimiter creates a rate limiter with the given requests/second and burst capacity.
func NewRateLimiter(rps float64, burst int, now func() time.Time) *RateLimiter {
	rl := &RateLimiter{
		buckets: make(map[string]*rateBucket),
		rate:    rps,
		burst:   burst,
		now:     now,
	}

	return rl
}

// evictStaleLocked performs bounded-frequency cleanup during requests. The
// middleware owns no goroutine, ticker or shutdown hook; an idle router can be
// garbage collected with its buckets.
func (rl *RateLimiter) evictStaleLocked(now time.Time) {
	if now.Before(rl.nextCleanup) {
		return
	}
	rl.nextCleanup = now.Add(5 * time.Minute)
	threshold := now.Add(-10 * time.Minute)
	for key, bucket := range rl.buckets {
		if bucket.lastCheck.Before(threshold) {
			delete(rl.buckets, key)
		}
	}
}

// retryAfter consumes one token or returns the number of seconds until one is available.
func (rl *RateLimiter) retryAfter(key string) int {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := rl.now()
	rl.evictStaleLocked(now)
	b, ok := rl.buckets[key]
	if !ok {
		rl.buckets[key] = &rateBucket{
			tokens:    float64(rl.burst) - 1,
			lastCheck: now,
		}
		return 0
	}

	// Add tokens based on elapsed time
	elapsed := now.Sub(b.lastCheck).Seconds()
	b.tokens += elapsed * rl.rate
	if b.tokens > float64(rl.burst) {
		b.tokens = float64(rl.burst)
	}
	b.lastCheck = now

	if b.tokens >= 1 {
		b.tokens--
		return 0
	}
	return max(1, int(math.Ceil((1-b.tokens)/rl.rate)))
}

// RateLimit returns a Gin middleware that rate-limits by client IP.
// Uses token-bucket algorithm: `rps` tokens per second, `burst` max capacity.
//
// Recommended values for auth endpoints: rps=1, burst=5
// (5 rapid requests allowed, then 1/sec sustained).
func RateLimit(rps float64, burst int) gin.HandlerFunc {
	return NewRateLimiter(rps, burst, time.Now).ByIP()
}

// ByIP returns middleware backed by this limiter and the configured client IP.
func (rl *RateLimiter) ByIP() gin.HandlerFunc {
	return func(c *gin.Context) {
		if rl.Check(c, c.ClientIP()) {
			c.Next()
		}
	}
}

// Check applies the limit for an arbitrary key and aborts a rejected request.
func (rl *RateLimiter) Check(c *gin.Context, key string) bool {
	if seconds := rl.retryAfter(key); seconds > 0 {
		appErr := apperror.NewValidation("too many requests, please try again later").WithDetail("retryAfterSeconds", seconds)
		appErr.HTTPStatus = http.StatusTooManyRequests
		_ = c.Error(appErr)
		c.Abort()
		return false
	}
	return true
}
