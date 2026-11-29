package httpx

import (
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// RateLimiter keeps one token bucket per key (a client IP here). It lives
// in process memory, which is enough for one API instance.
type RateLimiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	every     time.Duration
	burst     int
	lastPrune time.Time
	now       func() time.Time
}

type bucket struct {
	limiter *rate.Limiter
	seen    time.Time
}

// NewRateLimiter allows burst requests at once, then one per every.
func NewRateLimiter(every time.Duration, burst int) *RateLimiter {
	return &RateLimiter{
		buckets: make(map[string]*bucket),
		every:   every,
		burst:   burst,
		now:     time.Now,
	}
}

// Allow reports whether key may make a request now and, if not, how long
// it should wait.
func (l *RateLimiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(now)
	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{limiter: rate.NewLimiter(rate.Every(l.every), l.burst)}
		l.buckets[key] = b
	}
	b.seen = now
	res := b.limiter.ReserveN(now, 1)
	if delay := res.DelayFrom(now); delay > 0 {
		res.CancelAt(now)
		return false, delay
	}
	return true, 0
}

// prune drops buckets idle long enough to have refilled, so the map does
// not grow without bound.
func (l *RateLimiter) prune(now time.Time) {
	if now.Sub(l.lastPrune) < time.Minute {
		return
	}
	l.lastPrune = now
	idle := l.every*time.Duration(l.burst) + time.Minute
	for k, b := range l.buckets {
		if now.Sub(b.seen) > idle {
			delete(l.buckets, k)
		}
	}
}

// Limit rejects requests over the limit with 429 and a Retry-After header.
func Limit(l *RateLimiter, trustProxy bool) Middleware {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ok, wait := l.Allow(ClientIP(r, trustProxy))
			if !ok {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(wait.Seconds()))))
				WriteError(w, r, E(http.StatusTooManyRequests, "rate_limited", "Too many attempts. Please wait a moment and try again."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
