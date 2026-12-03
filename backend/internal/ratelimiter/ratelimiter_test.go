package ratelimiter

import (
	"fmt"
	"testing"
	"time"
)

func TestWindowRateLimiter_Capacity(t *testing.T) {
	limiter := NewWindowRateLimiter(2, time.Second)

	if !limiter.Allow() {
		t.Fatal("expected first allow to pass")
	}
	if !limiter.Allow() {
		t.Fatal("expected second allow to pass")
	}
	if limiter.Allow() {
		t.Fatal("expected third allow to be rate limited")
	}
}

func TestWindowRateLimiter_ResetsAfterWindow(t *testing.T) {
	window := 20 * time.Millisecond
	limiter := NewWindowRateLimiter(1, window)

	if !limiter.Allow() {
		t.Fatal("expected first allow to pass")
	}
	if limiter.Allow() {
		t.Fatal("expected second allow to be rate limited in same window")
	}

	time.Sleep(window + 10*time.Millisecond)

	if !limiter.Allow() {
		t.Fatal("expected allow to pass after window reset")
	}
}

type fakeNow struct{ t time.Time }

func (f *fakeNow) now() time.Time          { return f.t }
func (f *fakeNow) advance(d time.Duration) { f.t = f.t.Add(d) }

func TestDeviceRateLimiterIsBounded(t *testing.T) {
	clock := &fakeNow{t: time.Unix(0, 0)}
	limiter := NewDeviceRateLimiter()
	limiter.now = clock.now
	for i := 0; i < maxTrackedKeys*2; i++ {
		if !limiter.AllowWrite(fmt.Sprintf("automation-%d", i), time.Second) {
			t.Fatalf("first write for a new key must pass (%d)", i)
		}
	}
	if size := limiter.Size(); size > maxTrackedKeys {
		t.Fatalf("limiter grew to %d keys", size)
	}
	// Existing behaviour: a repeated key inside its interval is still limited.
	if !limiter.AllowWrite("same", time.Second) || limiter.AllowWrite("same", time.Second) {
		t.Fatal("repeat inside interval must be limited")
	}
	clock.advance(time.Second)
	if !limiter.AllowWrite("same", time.Second) {
		t.Fatal("write after interval must pass")
	}
}

func TestKeyedWindowLimiterSeparatesKeys(t *testing.T) {
	clock := &fakeNow{t: time.Unix(0, 0)}
	limiter := NewKeyedWindowLimiter(2, time.Second)
	limiter.now = clock.now
	if !limiter.Allow("alice") || !limiter.Allow("alice") || limiter.Allow("alice") {
		t.Fatal("alice budget must be 2 per window")
	}
	if !limiter.Allow("bob") {
		t.Fatal("bob must not share alice's budget")
	}
	clock.advance(time.Second)
	if !limiter.Allow("alice") {
		t.Fatal("budget must reset after the window")
	}
	for i := 0; i < maxTrackedKeys*2; i++ {
		limiter.Allow(fmt.Sprintf("client-%d", i))
	}
	if len(limiter.windows) > maxTrackedKeys {
		t.Fatalf("limiter grew to %d keys", len(limiter.windows))
	}
}

func TestFailureLimiterBlocksOnlyAfterFailures(t *testing.T) {
	clock := &fakeNow{t: time.Unix(0, 0)}
	limiter := NewFailureLimiter(3, time.Minute)
	limiter.now = clock.now
	for i := 0; i < 3; i++ {
		if blocked, _ := limiter.Blocked("203.0.113.9"); blocked {
			t.Fatalf("blocked before %d failures", i)
		}
		limiter.Fail("203.0.113.9")
	}
	blocked, retry := limiter.Blocked("203.0.113.9")
	if !blocked || retry != time.Minute {
		t.Fatalf("blocked=%v retry=%v", blocked, retry)
	}
	if blocked, _ := limiter.Blocked("192.168.1.2"); blocked {
		t.Fatal("other clients must not be blocked")
	}
	clock.advance(time.Minute)
	if blocked, _ := limiter.Blocked("203.0.113.9"); blocked {
		t.Fatal("block must lift after the window")
	}
	for i := 0; i < maxTrackedKeys*2; i++ {
		limiter.Fail(fmt.Sprintf("client-%d", i))
	}
	if len(limiter.failures) > maxTrackedKeys {
		t.Fatalf("limiter grew to %d keys", len(limiter.failures))
	}
}
