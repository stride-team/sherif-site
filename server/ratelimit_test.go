package main

import (
	"strconv"
	"testing"
	"time"
)

func TestRateLimiterWindow(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	l := newRateLimiter(5, 10*time.Minute)
	l.now = func() time.Time { return now }

	for i := 0; i < 5; i++ {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("event %d denied", i+1)
		}
		now = now.Add(time.Minute)
	}
	// 5 events at t=0..4m; now is t=5m.
	ok, retry := l.Allow("a")
	if ok || retry != 5*time.Minute {
		t.Fatalf("6th: ok=%v retry=%v, want denied with 5m", ok, retry)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Error("other key denied")
	}
	now = now.Add(5 * time.Minute) // the first event expires
	if ok, _ := l.Allow("a"); !ok {
		t.Error("event after window denied")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Error("limit not enforced after sliding")
	}
	if got := retryAfterSeconds(1500 * time.Millisecond); got != 2 {
		t.Errorf("retryAfterSeconds rounds down: %d", got)
	}
	if got := retryAfterSeconds(0); got != 1 {
		t.Errorf("retryAfterSeconds(0) = %d", got)
	}
}

func TestRateLimiterBlockedAndRecord(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	l := newRateLimiter(2, time.Minute)
	l.now = func() time.Time { return now }
	if blocked, _ := l.Blocked("k"); blocked {
		t.Fatal("fresh key blocked")
	}
	l.Record("k")
	l.Record("k")
	if blocked, _ := l.Blocked("k"); !blocked {
		t.Fatal("key not blocked after limit")
	}
	now = now.Add(time.Minute)
	if blocked, _ := l.Blocked("k"); blocked {
		t.Fatal("key still blocked after window")
	}
}

func TestRateLimiterSweepsExpiredKeys(t *testing.T) {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	l := newRateLimiter(5, time.Minute)
	l.now = func() time.Time { return now }
	for i := 0; i < 100; i++ {
		l.Allow("client-" + strconv.Itoa(i))
	}
	now = now.Add(2 * time.Minute)
	l.Allow("late")
	l.mu.Lock()
	n := len(l.hits)
	l.mu.Unlock()
	if n != 1 {
		t.Errorf("expired keys not swept: %d left", n)
	}
}
