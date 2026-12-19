package automations

import (
	"errors"
	"fmt"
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
	// defaultRunHistoryFlushInterval bounds how long a recorded run waits in memory
	// before the write-behind worker persists it.
	defaultRunHistoryFlushInterval = time.Second
)

// errRunHistoryClosed reports a flush attempted after the persistent recorder closed.
var errRunHistoryClosed = errors.New("automation run history is closed")

// AutomationOrigin identifies what started a run.
type AutomationOrigin string

const (
	// AutomationOriginDevice is a device telemetry update.
	AutomationOriginDevice AutomationOrigin = "device"
	// AutomationOriginManual is a user-started trigger.
	AutomationOriginManual AutomationOrigin = "manual"
	// AutomationOriginSun is a computed sun timer.
	AutomationOriginSun AutomationOrigin = "sun"
	// AutomationOriginIntegration is a committed integration snapshot publication.
	AutomationOriginIntegration AutomationOrigin = "integration"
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
	// ClearedThrough is the highest assigned run id removed by a clear; any
	// record with a newer id raced ahead of the clear broadcast and must survive
	// client-side reconciliation.
	ClearedThrough uint64 `json:"clearedThrough"`
}

// AutomationRunSummaryEntry is one compact retained-run identity used to keep
// closed-view summaries exact across cap eviction and clear reconciliation.
type AutomationRunSummaryEntry struct {
	ID      uint64            `json:"id"`
	Outcome AutomationOutcome `json:"outcome"`
	At      time.Time         `json:"at"`
}

// AutomationRunSummary is the bounded health summary attached to an automation
// inventory row. It never carries full records or unbounded error text; Recent
// contains only the same bounded IDs/outcomes/timestamps.
type AutomationRunSummary struct {
	Total       int                         `json:"total"`
	Failures    int                         `json:"failures"`
	LastAt      *time.Time                  `json:"lastAt,omitempty"`
	LastOutcome AutomationOutcome           `json:"lastOutcome,omitempty"`
	Generation  uint64                      `json:"generation,omitempty"`
	Recent      []AutomationRunSummaryEntry `json:"recent,omitempty"`
}

// AutomationHistoryClearResult reports the records removed by a clear-all and
// the new per-automation generations used by live history views.
type AutomationHistoryClearResult struct {
	Runs           int               `json:"runs"`
	Automations    int               `json:"automations"`
	Generations    map[string]uint64 `json:"generations,omitempty"`
	ClearedThrough uint64            `json:"clearedThrough"`
}

// RunObserver receives each record after it is stored. Callbacks are serialized
// in ascending run-ID order with the recorder's state/clear locks released;
// implementations must return promptly, must be safe if Clear/List run during a
// callback, and must not call Record re-entrantly (that deadlocks).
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
// used for the live WS event, must return promptly, and must not call Record
// re-entrantly (Clear/List are safe).
func WithRunHistoryObserver(observer func(AutomationRun)) RunHistoryOption {
	return func(h *RunHistory) {
		h.observer = observer
	}
}

// WithRunHistoryFlushInterval sets the write-behind interval for a persistent
// recorder. Non-positive values keep the one-second default; in-memory recorders
// ignore the option.
func WithRunHistoryFlushInterval(interval time.Duration) RunHistoryOption {
	return func(h *RunHistory) {
		if interval > 0 {
			h.flushInterval = interval
		}
	}
}

// RunHistory is a bounded execution recorder owned by the automation engine. It is
// safe for concurrent use. In-memory by default; NewPersistentRunHistory adds
// write-behind persistence under DATA_DIR with the same caps and clear semantics.
type RunHistory struct {
	// opMu serializes clear/remove operations with Record so a failed persistent
	// clear can restore the prior memory state without racing a new run.
	opMu sync.Mutex
	// observeMu preserves observer callback order for assigned run IDs without
	// holding opMu across a potentially slow WS broadcast.
	observeMu     sync.Mutex
	mu            sync.Mutex
	clock         utils.Clock
	perAutomation int
	global        int
	records       map[string][]AutomationRun
	generations   map[string]uint64
	total         int
	nextID        atomic.Uint64
	observer      func(AutomationRun)

	// Persistence state. store is nil for in-memory recorders; dirty and nextIDDirty
	// are guarded by mu. The write-behind worker owns store writes.
	store         *RunHistoryStore
	dirty         map[string]struct{}
	nextIDDirty   bool
	resetPending  bool
	flushInterval time.Duration
	flushCh       chan chan error
	stopCh        chan struct{}
	doneCh        chan struct{}
	closeOnce     sync.Once
	closeErr      error
}

// NewRunHistory builds an empty in-memory recorder with the default caps and real clock.
func NewRunHistory(opts ...RunHistoryOption) *RunHistory {
	h := &RunHistory{
		clock:         utils.NewRealClock(),
		perAutomation: DefaultRunHistoryPerAutomation,
		global:        DefaultRunHistoryGlobal,
		records:       make(map[string][]AutomationRun),
		generations:   make(map[string]uint64),
		dirty:         make(map[string]struct{}),
		flushInterval: defaultRunHistoryFlushInterval,
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// NewPersistentRunHistory builds a recorder backed by store, restoring persisted records,
// generations and next-id metadata, and starting one write-behind flush worker. The store
// ownership transfers to the recorder; callers must call Close to flush and release it.
// On a load error the store is left open for the caller to close or fall back from.
func NewPersistentRunHistory(store *RunHistoryStore, opts ...RunHistoryOption) (*RunHistory, error) {
	if store == nil {
		return NewRunHistory(opts...), nil
	}
	h := NewRunHistory(opts...)
	entries, nextID, err := store.load()
	if err != nil {
		return nil, fmt.Errorf("load automation run history: %w", err)
	}
	h.store = store
	h.flushCh = make(chan chan error)
	h.stopCh = make(chan struct{})
	h.doneCh = make(chan struct{})
	h.applyLoaded(entries, nextID)
	store.setBeforeSnapshot(h.Flush)
	go h.flushLoop()
	return h, nil
}

// applyLoaded restores persisted entries into the in-memory recorder, dropping stale or
// malformed records and enforcing the configured caps. It runs before the flush worker
// starts so no other goroutine accesses the recorder yet.
func (h *RunHistory) applyLoaded(entries map[string]storedAutomationHistory, nextID uint64) {
	h.mu.Lock()
	defer h.mu.Unlock()

	changed := make(map[string]struct{})
	maxID := nextID
	for id, entry := range entries {
		if id == "" {
			continue
		}
		generation := entry.Generation
		for _, run := range entry.Records {
			if run.Generation > generation {
				generation = run.Generation
			}
		}
		records := make([]AutomationRun, 0, len(entry.Records))
		for _, run := range entry.Records {
			if run.ID == 0 || run.AutomationID != id || !validAutomationOrigin(run.Origin) ||
				!validAutomationOutcome(run.Outcome) || run.At.IsZero() {
				changed[id] = struct{}{}
				continue
			}
			if run.Generation < generation {
				changed[id] = struct{}{}
				continue
			}
			sanitized := sanitizeRunError(run.Error)
			if sanitized != run.Error {
				changed[id] = struct{}{}
				run.Error = sanitized
			}
			records = append(records, run)
			if run.ID > maxID {
				maxID = run.ID
			}
		}
		if len(records) > h.perAutomation {
			records = append([]AutomationRun(nil), records[len(records)-h.perAutomation:]...)
			changed[id] = struct{}{}
		}
		if len(records) == 0 && generation == 0 {
			changed[id] = struct{}{}
			continue
		}
		h.records[id] = records
		if generation > 0 {
			h.generations[id] = generation
		}
		h.total += len(records)
	}
	for h.total > h.global {
		evicted := h.evictOldestLocked()
		if evicted == "" {
			break
		}
		changed[evicted] = struct{}{}
	}
	h.nextID.Store(maxID)
	if maxID != nextID {
		h.nextIDDirty = true
	}
	for id := range changed {
		h.dirty[id] = struct{}{}
	}
}

func validAutomationOrigin(origin AutomationOrigin) bool {
	return origin == AutomationOriginDevice || origin == AutomationOriginManual ||
		origin == AutomationOriginSun || origin == AutomationOriginIntegration
}

func validAutomationOutcome(outcome AutomationOutcome) bool {
	return outcome == AutomationOutcomeSuccess || outcome == AutomationOutcomeFailure
}

// Record stores one run, assigning its id and timestamp when absent, then
// evicts the oldest records beyond the per-automation or global cap. The
// observer runs after the lock is released. Disk persistence, when enabled,
// happens in the owned write-behind worker, never on the caller's lane.
func (h *RunHistory) Record(run AutomationRun) {
	if h == nil || run.AutomationID == "" {
		return
	}
	run.Error = sanitizeRunError(run.Error)
	h.observeMu.Lock()
	defer h.observeMu.Unlock()
	h.opMu.Lock()
	h.mu.Lock()
	run.Generation = h.generations[run.AutomationID]
	assigned := run.ID == 0
	previousNext := h.nextID.Load()
	if assigned {
		run.ID = h.nextID.Add(1)
	} else if run.ID > previousNext {
		h.nextID.Store(run.ID)
	}
	if run.At.IsZero() {
		run.At = h.clock.Now().UTC()
	}
	h.records[run.AutomationID] = append(h.records[run.AutomationID], run)
	h.total++
	h.trimAutomationLocked(run.AutomationID)
	dirtyIDs := map[string]struct{}{run.AutomationID: {}}
	for h.total > h.global {
		evicted := h.evictOldestLocked()
		if evicted == "" {
			break
		}
		dirtyIDs[evicted] = struct{}{}
	}
	if h.store != nil {
		for id := range dirtyIDs {
			h.dirty[id] = struct{}{}
		}
		if assigned || run.ID > previousNext {
			h.nextIDDirty = true
		}
	}
	observer := h.observer
	h.mu.Unlock()
	h.opMu.Unlock()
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

type clearRollback struct {
	automationID  string
	records       []AutomationRun
	hadRecords    bool
	generation    uint64
	hadGeneration bool
	total         int
}

func (h *RunHistory) applyClearLocked(automationID string) clearRollback {
	records, hadRecords := h.records[automationID]
	generation, hadGeneration := h.generations[automationID]
	rollback := clearRollback{
		automationID:  automationID,
		records:       records,
		hadRecords:    hadRecords,
		generation:    generation,
		hadGeneration: hadGeneration,
		total:         h.total,
	}
	h.total -= len(records)
	delete(h.records, automationID)
	h.generations[automationID]++
	h.markDirtyLocked(automationID)
	return rollback
}

func (h *RunHistory) restoreClearLocked(rollback clearRollback) {
	if rollback.hadRecords {
		h.records[rollback.automationID] = rollback.records
	} else {
		delete(h.records, rollback.automationID)
	}
	if rollback.hadGeneration {
		h.generations[rollback.automationID] = rollback.generation
	} else {
		delete(h.generations, rollback.automationID)
	}
	h.total = rollback.total
	h.markDirtyLocked(rollback.automationID)
}

// persistNow waits for the write-behind worker to persist pending changes and
// returns any storage error so user-visible clears cannot claim false success.
func (h *RunHistory) persistNow() error {
	if h == nil || h.store == nil {
		return nil
	}
	return h.Flush()
}

// Clear removes one automation's records and starts a new generation so stale
// snapshots/run frames cannot resurrect them. It never changes execution state.
// On persistence failure the prior memory state is restored and the error is
// returned so callers do not claim success or diverge from disk.
func (h *RunHistory) Clear(automationID string) error {
	if h == nil {
		return nil
	}
	h.opMu.Lock()
	defer h.opMu.Unlock()
	h.mu.Lock()
	rollback := h.applyClearLocked(automationID)
	h.mu.Unlock()
	if err := h.persistNow(); err != nil {
		h.mu.Lock()
		h.restoreClearLocked(rollback)
		h.mu.Unlock()
		return fmt.Errorf("clear automation history: %w", err)
	}
	return nil
}

// Remove deletes one automation's history and generation, persisting deletion of the
// stored entry. It is used when the automation itself is deleted or re-targeted so a
// removed automation does not accumulate empty persisted records.
func (h *RunHistory) Remove(automationID string) {
	if h == nil {
		return
	}
	h.opMu.Lock()
	defer h.opMu.Unlock()
	h.mu.Lock()
	h.total -= len(h.records[automationID])
	delete(h.records, automationID)
	delete(h.generations, automationID)
	h.markDirtyLocked(automationID)
	h.mu.Unlock()
	if err := h.persistNow(); err != nil {
		utils.LogErrorf("automation run history: remove automation history: %v", err)
	}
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

// ClearSnapshot clears one automation, persists the generation, and returns the
// empty snapshot with its new generation and the highest cleared run id. On
// persistence failure the prior state is restored and the error is returned.
func (h *RunHistory) ClearSnapshot(automationID string) ([]AutomationRun, uint64, uint64, error) {
	if h == nil {
		return []AutomationRun{}, 0, 0, nil
	}
	h.opMu.Lock()
	defer h.opMu.Unlock()
	h.mu.Lock()
	rollback := h.applyClearLocked(automationID)
	generation := h.generations[automationID]
	clearedThrough := h.nextID.Load()
	h.mu.Unlock()
	if err := h.persistNow(); err != nil {
		h.mu.Lock()
		h.restoreClearLocked(rollback)
		h.mu.Unlock()
		return []AutomationRun{}, 0, 0, fmt.Errorf("clear automation history: %w", err)
	}
	return []AutomationRun{}, generation, clearedThrough, nil
}

// Totals returns the retained run-record count and the number of automations
// with retained records, including recipes omitted from the current inventory.
func (h *RunHistory) Totals() (runs, automations int) {
	if h == nil {
		return 0, 0
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, records := range h.records {
		if len(records) > 0 {
			automations++
		}
	}
	return h.total, automations
}

// Summary returns a bounded run summary for one automation under the recorder
// lock. It returns the zero value when no records are retained.
func (h *RunHistory) Summary(automationID string) AutomationRunSummary {
	if h == nil {
		return AutomationRunSummary{}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	records := h.records[automationID]
	if len(records) == 0 {
		return AutomationRunSummary{}
	}
	failures := 0
	for _, record := range records {
		if record.Outcome == AutomationOutcomeFailure {
			failures++
		}
	}
	recent := make([]AutomationRunSummaryEntry, len(records))
	for index, record := range records {
		recent[index] = AutomationRunSummaryEntry{ID: record.ID, Outcome: record.Outcome, At: record.At}
	}
	last := records[len(records)-1]
	at := last.At
	return AutomationRunSummary{
		Total:       len(records),
		Failures:    failures,
		LastAt:      &at,
		LastOutcome: last.Outcome,
		Generation:  h.generations[automationID],
		Recent:      recent,
	}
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

// ClearAllSnapshot removes every record, advances the generation of every known
// automation so stale snapshots/run frames cannot resurrect records, and returns
// what was removed plus the new generations. Persistence uses the existing reset
// path so the database stays empty while keeping the monotonic next-run id.
func (h *RunHistory) ClearAllSnapshot() (AutomationHistoryClearResult, error) {
	if h == nil {
		return AutomationHistoryClearResult{}, nil
	}
	h.opMu.Lock()
	defer h.opMu.Unlock()
	h.mu.Lock()
	oldRecords := h.records
	oldGenerations := make(map[string]uint64, len(h.generations))
	for id, generation := range h.generations {
		oldGenerations[id] = generation
	}
	oldTotal := h.total
	oldDirty := make(map[string]struct{}, len(h.dirty))
	for id := range h.dirty {
		oldDirty[id] = struct{}{}
	}
	automations := 0
	for _, records := range h.records {
		if len(records) > 0 {
			automations++
		}
	}
	result := AutomationHistoryClearResult{
		Runs:        h.total,
		Automations: automations,
		Generations: make(map[string]uint64, len(h.generations)+len(h.records)),
	}
	for id := range h.generations {
		h.generations[id]++
		result.Generations[id] = h.generations[id]
	}
	for id, records := range h.records {
		if len(records) == 0 {
			continue
		}
		if _, ok := result.Generations[id]; !ok {
			h.generations[id]++
			result.Generations[id] = h.generations[id]
		}
	}
	result.ClearedThrough = h.nextID.Load()
	h.records = make(map[string][]AutomationRun)
	h.total = 0
	if h.store != nil {
		h.dirty = make(map[string]struct{})
		h.resetPending = true
	}
	h.mu.Unlock()
	if h.store != nil {
		if err := h.Flush(); err != nil {
			utils.LogErrorf("automation run history: reset automation history: %v", err)
			h.mu.Lock()
			h.records = oldRecords
			h.generations = oldGenerations
			h.total = oldTotal
			h.resetPending = false
			h.dirty = make(map[string]struct{}, len(oldDirty)+len(oldRecords)+len(result.Generations))
			for id := range oldDirty {
				h.dirty[id] = struct{}{}
			}
			for id := range oldRecords {
				h.dirty[id] = struct{}{}
			}
			for id := range result.Generations {
				h.dirty[id] = struct{}{}
			}
			h.nextIDDirty = true
			h.mu.Unlock()
			return AutomationHistoryClearResult{}, err
		}
	}
	return result, nil
}

// ClearAll removes every record and advances known generations. A persistence
// failure is logged by ClearAllSnapshot; callers that need the error use it directly.
func (h *RunHistory) ClearAll() {
	if h == nil {
		return
	}
	_, _ = h.ClearAllSnapshot()
}

// Flush waits for the write-behind worker to persist pending changes. It is a no-op for
// an in-memory recorder and returns errRunHistoryClosed after Close.
func (h *RunHistory) Flush() error {
	if h == nil || h.store == nil {
		return nil
	}
	request := make(chan error, 1)
	select {
	case h.flushCh <- request:
	case <-h.doneCh:
		return errRunHistoryClosed
	}
	select {
	case err := <-request:
		return err
	case <-h.doneCh:
		return errRunHistoryClosed
	}
}

// Close flushes pending records and closes the persistent store. It is idempotent and a
// no-op for an in-memory recorder.
func (h *RunHistory) Close() error {
	if h == nil || h.store == nil {
		return nil
	}
	h.closeOnce.Do(func() {
		close(h.stopCh)
		<-h.doneCh
	})
	return h.closeErr
}

func (h *RunHistory) markDirtyLocked(automationID string) {
	if h.store == nil {
		return
	}
	h.dirty[automationID] = struct{}{}
}

func (h *RunHistory) flushLoop() {
	defer close(h.doneCh)
	ticker := time.NewTicker(h.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-h.stopCh:
			if err := h.flushPending(); err != nil {
				h.closeErr = errors.Join(h.closeErr, err)
			}
			if err := h.store.Close(); err != nil {
				h.closeErr = errors.Join(h.closeErr, err)
			}
			return
		case request := <-h.flushCh:
			request <- h.flushPending()
		case <-ticker.C:
			if err := h.flushPending(); err != nil {
				utils.LogErrorf("automation run history flush: %v", err)
			}
		}
	}
}

// flushPending copies the bounded dirty set under mu, releases the lock, and writes it
// through the store. A failed write requeues entries that have not been superseded so the
// next tick retries without affecting automation execution.
func (h *RunHistory) flushPending() error {
	if h.store == nil {
		return nil
	}
	h.mu.Lock()
	reset := h.resetPending
	if !reset && len(h.dirty) == 0 && !h.nextIDDirty {
		h.mu.Unlock()
		return nil
	}
	dirty := h.dirty
	h.dirty = make(map[string]struct{})
	nextIDDirty := h.nextIDDirty
	h.nextIDDirty = false
	if reset {
		h.resetPending = false
	}
	updates := make(map[string]storedAutomationHistory, len(dirty))
	deletes := make([]string, 0)
	for id := range dirty {
		records := append([]AutomationRun(nil), h.records[id]...)
		generation := h.generations[id]
		if len(records) == 0 && generation == 0 {
			deletes = append(deletes, id)
			continue
		}
		updates[id] = storedAutomationHistory{Records: records, Generation: generation}
	}
	nextID := h.nextID.Load()
	h.mu.Unlock()

	var err error
	if reset {
		err = h.store.reset(nextID)
		if err == nil && (len(updates) > 0 || len(deletes) > 0) {
			err = h.store.write(updates, deletes, nextID)
		}
	} else {
		err = h.store.write(updates, deletes, nextID)
	}
	if err == nil {
		return nil
	}
	h.mu.Lock()
	for id := range dirty {
		if _, newer := h.dirty[id]; !newer {
			h.dirty[id] = struct{}{}
		}
	}
	if reset {
		h.resetPending = true
	}
	if nextIDDirty || h.nextID.Load() > nextID {
		h.nextIDDirty = true
	}
	h.mu.Unlock()
	return err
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

func (h *RunHistory) evictOldestLocked() string {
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
		return ""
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
	return oldestID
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
