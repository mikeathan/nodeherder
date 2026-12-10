package automations

import (
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"

	"node-herder/utils"
)

const (
	// DefaultRunHistoryPerAutomation bounds one automation's records.
	DefaultRunHistoryPerAutomation = 100
	// DefaultRunHistoryGlobal bounds the whole recorder across automations.
	DefaultRunHistoryGlobal = 1000
	// maxRunErrorRunes bounds stored failure text before it reaches a client.
	maxRunErrorRunes = 500
)

// AutomationOrigin identifies what started a run.
type AutomationOrigin string

const (
	// AutomationOriginDevice is a device telemetry update.
	AutomationOriginDevice AutomationOrigin = "device"
	// AutomationOriginManual is a user-started trigger.
	AutomationOriginManual AutomationOrigin = "manual"
	// AutomationOriginSun is a computed sun timer.
	AutomationOriginSun AutomationOrigin = "sun"
)

// AutomationOutcome identifies whether a trigger completed without an error.
type AutomationOutcome string

const (
	// AutomationOutcomeSuccess means the trigger completed without an error.
	AutomationOutcomeSuccess AutomationOutcome = "success"
	// AutomationOutcomeFailure means the trigger returned an execution error.
	AutomationOutcomeFailure AutomationOutcome = "failure"
)

// AutomationRun is one executed trigger record. At is RFC3339 when serialized;
// Error is already sanitized and bounded. A run is observational history, never
// device state or an automation input.
type AutomationRun struct {
	ID           uint64            `json:"id"`
	AutomationID string            `json:"automationId"`
	TriggerName  string            `json:"triggerName"`
	At           time.Time         `json:"at"`
	Origin       AutomationOrigin  `json:"origin"`
	Outcome      AutomationOutcome `json:"outcome"`
	Error        string            `json:"error,omitempty"`
	// Generation increments when the automation's history is cleared; clients
	// drop records from an older generation.
	Generation uint64 `json:"generation"`
}

// AutomationHistory is the bounded snapshot returned by history load/clear
// requests. Clear returns the empty snapshot with Cleared set and a newer
// generation so every tab can replace its local copy.
type AutomationHistory struct {
	AutomationID string          `json:"automationId"`
	Records      []AutomationRun `json:"records"`
	Generation   uint64          `json:"generation"`
	Cleared      bool            `json:"cleared,omitempty"`
}

// RunObserver receives each record after it is stored. Implementations must be
// safe to call concurrently; the recorder releases its lock before calling.
type RunObserver interface {
	Record(AutomationRun)
}

// RunHistoryOption customises a RunHistory without changing its default limits.
type RunHistoryOption func(*RunHistory)

// WithRunHistoryClock injects the clock used for record timestamps.
func WithRunHistoryClock(clock utils.Clock) RunHistoryOption {
	return func(h *RunHistory) {
		if clock != nil {
			h.clock = clock
		}
	}
}

// WithRunHistoryLimits overrides the per-automation and global record caps.
// Non-positive values keep the defaults.
func WithRunHistoryLimits(perAutomation, global int) RunHistoryOption {
	return func(h *RunHistory) {
		if perAutomation > 0 {
			h.perAutomation = perAutomation
		}
		if global > 0 {
			h.global = global
		}
	}
}

// WithRunHistoryObserver installs a callback invoked after each append. It is
// used for the live WS event and must not call back into the recorder.
func WithRunHistoryObserver(observer func(AutomationRun)) RunHistoryOption {
	return func(h *RunHistory) {
		h.observer = observer
	}
}

// RunHistory is a bounded, in-memory execution recorder owned by the
// automation engine. It is safe for concurrent use and never persists data.
type RunHistory struct {
	mu            sync.Mutex
	clock         utils.Clock
	perAutomation int
	global        int
	records       map[string][]AutomationRun
	generations   map[string]uint64
	total         int
	nextID        atomic.Uint64
	observer      func(AutomationRun)
}

// NewRunHistory builds an empty recorder with the default caps and real clock.
func NewRunHistory(opts ...RunHistoryOption) *RunHistory {
	h := &RunHistory{
		clock:         utils.NewRealClock(),
		perAutomation: DefaultRunHistoryPerAutomation,
		global:        DefaultRunHistoryGlobal,
		records:       make(map[string][]AutomationRun),
		generations:   make(map[string]uint64),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Record stores one run, assigning its id and timestamp when absent, then
// evicts the oldest records beyond the per-automation or global cap. The
// observer runs after the lock is released.
func (h *RunHistory) Record(run AutomationRun) {
	if h == nil || run.AutomationID == "" {
		return
	}
	run.Error = sanitizeRunError(run.Error)
	h.mu.Lock()
	run.Generation = h.generations[run.AutomationID]
	if run.ID == 0 {
		run.ID = h.nextID.Add(1)
	}
	if run.At.IsZero() {
		run.At = h.clock.Now().UTC()
	}
	h.records[run.AutomationID] = append(h.records[run.AutomationID], run)
	h.total++
	h.trimAutomationLocked(run.AutomationID)
	for h.total > h.global {
		if !h.evictOldestLocked() {
			break
		}
	}
	observer := h.observer
	h.mu.Unlock()
	if observer != nil {
		observer(run)
	}
}

// List returns a copy of one automation's records, oldest first.
func (h *RunHistory) List(automationID string) []AutomationRun {
	if h == nil {
		return nil
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	records := h.records[automationID]
	if len(records) == 0 {
		return []AutomationRun{}
	}
	out := make([]AutomationRun, len(records))
	copy(out, records)
	return out
}

// Clear removes one automation's records and starts a new generation so stale
// snapshots/run frames cannot resurrect them. It never changes execution state.
func (h *RunHistory) Clear(automationID string) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.total -= len(h.records[automationID])
	delete(h.records, automationID)
	h.generations[automationID]++
}

// Snapshot returns one automation's records and generation under one lock so a
// concurrent clear cannot pair old records with a newer generation.
func (h *RunHistory) Snapshot(automationID string) ([]AutomationRun, uint64) {
	if h == nil {
		return []AutomationRun{}, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	records := h.records[automationID]
	out := make([]AutomationRun, len(records))
	copy(out, records)
	return out, h.generations[automationID]
}

// ClearSnapshot clears one automation and returns the empty snapshot with its
// new generation under the same lock.
func (h *RunHistory) ClearSnapshot(automationID string) ([]AutomationRun, uint64) {
	if h == nil {
		return []AutomationRun{}, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.total -= len(h.records[automationID])
	delete(h.records, automationID)
	h.generations[automationID]++
	return []AutomationRun{}, h.generations[automationID]
}

// Generation returns the current history generation for one automation.
func (h *RunHistory) Generation(automationID string) uint64 {
	if h == nil {
		return 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.generations[automationID]
}

// ClearAll removes every record and resets generations.
func (h *RunHistory) ClearAll() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	h.records = make(map[string][]AutomationRun)
	h.generations = make(map[string]uint64)
	h.total = 0
}

func (h *RunHistory) trimAutomationLocked(automationID string) {
	records := h.records[automationID]
	if len(records) <= h.perAutomation {
		return
	}
	drop := len(records) - h.perAutomation
	h.total -= drop
	copy(records, records[drop:])
	for i := h.perAutomation; i < len(records); i++ {
		records[i] = AutomationRun{}
	}
	h.records[automationID] = records[:h.perAutomation]
}

func (h *RunHistory) evictOldestLocked() bool {
	oldestID := ""
	var oldest AutomationRun
	for id, records := range h.records {
		if len(records) == 0 {
			continue
		}
		if oldestID == "" || records[0].At.Before(oldest.At) ||
			(records[0].At.Equal(oldest.At) && records[0].ID < oldest.ID) {
			oldestID = id
			oldest = records[0]
		}
	}
	if oldestID == "" {
		return false
	}
	records := h.records[oldestID]
	if len(records) == 1 {
		delete(h.records, oldestID)
	} else {
		copy(records, records[1:])
		records[len(records)-1] = AutomationRun{}
		h.records[oldestID] = records[:len(records)-1]
	}
	h.total--
	return true
}

// sanitizeRunError removes control characters, collapses whitespace and caps
// stored failure text so provider detail cannot bloat the record or the wire.
func sanitizeRunError(text string) string {
	text = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, text)
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) > maxRunErrorRunes {
		return string(runes[:maxRunErrorRunes])
	}
	return text
}

// runErrorText renders an execution error for storage without a stack or
// multiline provider payload.
func runErrorText(err error) string {
	if err == nil {
		return ""
	}
	return sanitizeRunError(err.Error())
}
