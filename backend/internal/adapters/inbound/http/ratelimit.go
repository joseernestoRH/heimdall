package http

import (
	"sync"
	"time"

	stdhttp "net/http"
)

// TokenBucket is a simple per-key in-process limiter (per-replica; see ADR-0007).
type TokenBucket struct {
	mu       sync.Mutex
	rate     float64 // tokens per second
	burst    float64
	buckets  map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

// NewTokenBucket constructs a limiter.
func NewTokenBucket(ratePerSec float64, burst int) *TokenBucket {
	if ratePerSec <= 0 {
		ratePerSec = 20
	}
	if burst <= 0 {
		burst = 40
	}
	return &TokenBucket{rate: ratePerSec, burst: float64(burst), buckets: make(map[string]*bucket)}
}

// Allow reports whether key may proceed.
func (t *TokenBucket) Allow(key string, now time.Time) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	b := t.buckets[key]
	if b == nil {
		b = &bucket{tokens: t.burst, last: now}
		t.buckets[key] = b
	}
	elapsed := now.Sub(b.last).Seconds()
	b.tokens = min(t.burst, b.tokens+elapsed*t.rate)
	b.last = now
	if b.tokens < 1 {
		return false
	}
	b.tokens--
	return true
}

func (t *TokenBucket) middleware(next stdhttp.Handler) stdhttp.Handler {
	return stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, r *stdhttp.Request) {
		owner, _ := ownerFromContext(r.Context())
		key := owner
		if key == "" {
			key = r.RemoteAddr
		}
		if !t.Allow(key, time.Now()) {
			writeError(w, stdhttp.StatusTooManyRequests, "rate_limited", "request rate limit exceeded", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}
