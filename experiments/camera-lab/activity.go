package main

import (
	"sync"
	"time"
)

// sceneActivity shares cheap motion results with the expensive consumers
// (presence, pose) so they can slow down while nothing moves and wake at once.
type sceneActivity struct {
	mu         sync.Mutex
	lastMotion time.Time
	validUntil time.Time
	waiters    map[chan struct{}]struct{}
}

func newSceneActivity() *sceneActivity {
	return &sceneActivity{waiters: map[chan struct{}]struct{}{}}
}

// Observe records one motion sample. validFor states how long the observation
// may be trusted; after that Quiet reports false so consumers run ungated.
func (s *sceneActivity) Observe(now time.Time, moving bool, validFor time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.validUntil = now.Add(validFor)
	// The first observation counts as motion so consumers assess the scene once.
	if !moving && !s.lastMotion.IsZero() {
		return
	}
	s.lastMotion = now
	for waiter := range s.waiters {
		select {
		case waiter <- struct{}{}:
		default:
		}
	}
}

// Quiet reports whether motion is being monitored and none occurred within hold.
func (s *sceneActivity) Quiet(now time.Time, hold time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return now.Before(s.validUntil) && now.Sub(s.lastMotion) >= hold
}

// Wake returns a channel signalled on motion and a function that releases it.
func (s *sceneActivity) Wake() (<-chan struct{}, func()) {
	waiter := make(chan struct{}, 1)
	s.mu.Lock()
	s.waiters[waiter] = struct{}{}
	s.mu.Unlock()
	return waiter, func() {
		s.mu.Lock()
		delete(s.waiters, waiter)
		s.mu.Unlock()
	}
}
