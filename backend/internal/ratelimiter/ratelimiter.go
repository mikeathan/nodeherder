package ratelimiter

import (
	"sync"
	"time"
)

// maxTrackedKeys bounds every per-key limiter map. Keys can be caller-supplied (automation
// ids, client addresses), so an unbounded map would let a client grow memory without limit.
const maxTrackedKeys = 4096

// DeviceRateLimiter allows one write per key per interval. It tracks at most maxTrackedKeys
// keys: when full it first drops keys whose interval has passed (they no longer limit
// anything) and, if every key is still active, forgets an arbitrary one. Forgetting can only
// admit an extra write for that key; it never blocks a legitimate one.
type DeviceRateLimiter struct {
	mutex    sync.Mutex
	store    map[string]time.Time // key -> last admitted write
	maxLimit time.Duration        // longest interval requested so far; older entries are inert
	now      func() time.Time
}

// NewDeviceRateLimiter returns an empty limiter using the wall clock.
func NewDeviceRateLimiter() *DeviceRateLimiter {
	return &DeviceRateLimiter{store: map[string]time.Time{}, now: time.Now}
}

// AllowWrite reports whether id may write now and, if so, records the write. rateLimit is the
// minimum interval between admitted writes for id.
func (rl *DeviceRateLimiter) AllowWrite(id string, rateLimit time.Duration) bool {
	rl.mutex.Lock()
	defer rl.mutex.Unlock()

	now := rl.now()
	if rateLimit > rl.maxLimit {
		rl.maxLimit = rateLimit
	}
	if lastWrite, ok := rl.store[id]; ok && now.Sub(lastWrite) < rateLimit {
		return false
	}
	if _, ok := rl.store[id]; !ok && len(rl.store) >= maxTrackedKeys {
		rl.evictLocked(now)
	}
	rl.store[id] = now
	return true
}

func (rl *DeviceRateLimiter) evictLocked(now time.Time) {
	for key, last := range rl.store {
		if now.Sub(last) >= rl.maxLimit {
			delete(rl.store, key)
		}
	}
	for key := range rl.store {
		if len(rl.store) < maxTrackedKeys {
			return
		}
		delete(rl.store, key)
	}
}

// Size returns the number of tracked keys.
func (rl *DeviceRateLimiter) Size() int {
	rl.mutex.Lock()
	defer rl.mutex.Unlock()
	return len(rl.store)
}

// KeyedWindowLimiter applies an independent fixed-window budget per key (for example per
// authenticated principal), so one client cannot exhaust another's budget. At most
// maxTrackedKeys windows are kept; expired windows are dropped first.
type KeyedWindowLimiter struct {
	mu       sync.Mutex
	capacity int
	window   time.Duration
	windows  map[string]*keyWindow
	now      func() time.Time
}

type keyWindow struct {
	start     time.Time
	remaining int
}

// NewKeyedWindowLimiter allows capacity requests per key in each window.
func NewKeyedWindowLimiter(capacity int, window time.Duration) *KeyedWindowLimiter {
	return &KeyedWindowLimiter{capacity: capacity, window: window, windows: map[string]*keyWindow{}, now: time.Now}
}

// Allow consumes one request from key's current window and reports whether it was available.
func (l *KeyedWindowLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.windows[key]
	if !ok || now.Sub(w.start) >= l.window {
		if !ok && len(l.windows) >= maxTrackedKeys {
			evictExpired(l.windows, now, l.window)
		}
		w = &keyWindow{start: now, remaining: l.capacity}
		l.windows[key] = w
	}
	if w.remaining <= 0 {
		return false
	}
	w.remaining--
	return true
}

// evictExpired drops windows that have ended and, if the map is still full, arbitrary
// entries until there is room for one more. Callers hold the owning limiter's lock.
func evictExpired(windows map[string]*keyWindow, now time.Time, window time.Duration) {
	for key, w := range windows {
		if now.Sub(w.start) >= window {
			delete(windows, key)
		}
	}
	for key := range windows {
		if len(windows) < maxTrackedKeys {
			return
		}
		delete(windows, key)
	}
}

// FailureLimiter blocks a key after maxFailures failed attempts within window, for the rest of
// that window. Only failures count, so a client with valid credentials is never slowed down.
// Used for credential endpoints keyed by client address; bounded like the other limiters.
type FailureLimiter struct {
	mu          sync.Mutex
	maxFailures int
	window      time.Duration
	failures    map[string]*keyWindow // remaining = failures recorded in the window
	now         func() time.Time
}

// NewFailureLimiter blocks a key after maxFailures failures in window.
func NewFailureLimiter(maxFailures int, window time.Duration) *FailureLimiter {
	return &FailureLimiter{maxFailures: maxFailures, window: window, failures: map[string]*keyWindow{}, now: time.Now}
}

// Blocked reports whether key is currently blocked and, if so, how long until it may retry.
func (l *FailureLimiter) Blocked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.failures[key]
	if !ok || now.Sub(w.start) >= l.window {
		return false, 0
	}
	if w.remaining < l.maxFailures {
		return false, 0
	}
	return true, w.start.Add(l.window).Sub(now)
}

// Fail records one failed attempt for key.
func (l *FailureLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	w, ok := l.failures[key]
	if !ok || now.Sub(w.start) >= l.window {
		if !ok && len(l.failures) >= maxTrackedKeys {
			evictExpired(l.failures, now, l.window)
		}
		w = &keyWindow{start: now}
		l.failures[key] = w
	}
	w.remaining++
}

// fixed window rate limiter
type WindowRateLimiter struct {
	mu          sync.Mutex
	capacity    int           // max requests per window
	remaining   int           // requests left in current window
	window      time.Duration // length of the window
	windowStart time.Time     // start of the current window
}

func NewWindowRateLimiter(capacity int, window time.Duration) *WindowRateLimiter {
	now := time.Now()
	return &WindowRateLimiter{
		capacity:    capacity,
		remaining:   capacity,
		window:      window,
		windowStart: now,
	}
}

func (rl *WindowRateLimiter) Allow() bool {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Reset window if expired
	if now.Sub(rl.windowStart) >= rl.window {
		rl.remaining = rl.capacity
		rl.windowStart = now
	}

	if rl.remaining <= 0 {
		return false
	}

	rl.remaining--
	return true
}
