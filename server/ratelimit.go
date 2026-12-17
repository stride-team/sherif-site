package main

import (
	"sync"
	"time"
)

// maxRateLimitKeys bounds the limiter's memory. When the table is full and
// cannot be swept, new clients are refused until old entries expire.
const maxRateLimitKeys = 100_000

// rateLimiter is an in-memory sliding-window limiter: at most limit events
// per key within window.
type rateLimiter struct {
	mu        sync.Mutex
	limit     int
	window    time.Duration
	now       func() time.Time
	hits      map[string][]time.Time
	lastSweep time.Time
}

func newRateLimiter(limit int, window time.Duration) *rateLimiter {
	return &rateLimiter{
		limit:  limit,
		window: window,
		now:    time.Now,
		hits:   make(map[string][]time.Time),
	}
}

// Allow records an event for key if it is within the limit. Otherwise it
// returns false and how long until the next event would be allowed.
func (l *rateLimiter) Allow(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	if blocked, retry := l.blockedLocked(key, now); blocked {
		return false, retry
	}
	l.hits[key] = append(l.hits[key], now)
	return true, 0
}

// Blocked reports whether key is over the limit, without recording an event.
func (l *rateLimiter) Blocked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.blockedLocked(key, l.now())
}

// Record records an event for key regardless of the limit.
func (l *rateLimiter) Record(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	l.prune(key, now)
	l.hits[key] = append(l.hits[key], now)
}

func (l *rateLimiter) blockedLocked(key string, now time.Time) (bool, time.Duration) {
	l.sweep(now, false)
	ts := l.prune(key, now)
	if len(ts) >= l.limit {
		return true, ts[0].Add(l.window).Sub(now)
	}
	if len(ts) == 0 && len(l.hits) >= maxRateLimitKeys {
		l.sweep(now, true)
		if len(l.hits) >= maxRateLimitKeys {
			return true, l.window
		}
	}
	return false, 0
}

// prune drops expired events for key and returns the remaining ones.
func (l *rateLimiter) prune(key string, now time.Time) []time.Time {
	ts := l.hits[key]
	i := 0
	for i < len(ts) && now.Sub(ts[i]) >= l.window {
		i++
	}
	ts = ts[i:]
	if len(ts) == 0 {
		delete(l.hits, key)
		return nil
	}
	l.hits[key] = ts
	return ts
}

// sweep removes expired keys, at most once per window unless forced.
func (l *rateLimiter) sweep(now time.Time, force bool) {
	if !force && now.Sub(l.lastSweep) < l.window {
		return
	}
	for key := range l.hits {
		l.prune(key, now)
	}
	l.lastSweep = now
}
