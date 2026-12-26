package main

import (
	"maps"
	"sync"
)

// Consumers of the local models, as named in the metrics.
const (
	inferenceEvent    = "event"
	inferencePresence = "presence"
	inferenceOverlay  = "overlay"
	inferencePose     = "pose"
	inferenceHand     = "hand"
)

// inferenceStats counts model runs per consumer, so that running with and
// without camera signals can be compared. A nil value counts nothing.
type inferenceStats struct {
	mu     sync.Mutex
	counts map[string]uint64
}

func newInferenceStats() *inferenceStats {
	return &inferenceStats{counts: map[string]uint64{}}
}

func (s *inferenceStats) add(consumer string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.counts[consumer]++
}

// snapshot returns a copy of the counts since the start.
func (s *inferenceStats) snapshot() map[string]uint64 {
	if s == nil {
		return map[string]uint64{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return maps.Clone(s.counts)
}
