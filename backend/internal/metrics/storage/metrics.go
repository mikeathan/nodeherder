package storage

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/internal/metrics/domain"
	"node-herder/internal/metrics/query"
	"node-herder/models/devices"
	"node-herder/utils"
	"node-herder/utils/storage"
	"path/filepath"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	berrors "go.etcd.io/bbolt/errors"
)

const metricsBaseFilename = "metrics.db"
const metricsBucketName = "metrics"

// metricsLayoutKey is a root value, not a bucket. DeleteBefore and DeleteNestedBefore skip
// root values, so the marker travels with the database and is never pruned.
const metricsLayoutKey = "metrics_layout"
const metricsLayoutV2 = "2"

// metricsMigrationCursorKey is an internal root value storing the last completed
// device/key position of the v1-to-v2 copy so an interrupted migration can resume.
// Root values are skipped by DeleteBefore/DeleteNestedBefore and bucket listings.
const metricsMigrationCursorKey = "metrics_migration_cursor"

// migrationCursor is the durable resume position for migrateLegacy. AfterKey is the
// last copied v1 key and resumes strictly after it; DeviceDone marks a completed device
// bucket so a restart advances to the next sorted device.
type migrationCursor struct {
	Device     string `json:"device"`
	AfterKey   []byte `json:"afterKey,omitempty"`
	DeviceDone bool   `json:"deviceDone,omitempty"`
	// Revisit tracks bounded progress through pre-cursor buckets that need a
	// compatibility revisit without ever overwriting the forward Device fields.
	RevisitDevice     string `json:"revisitDevice,omitempty"`
	RevisitAfterKey   []byte `json:"revisitAfterKey,omitempty"`
	RevisitDeviceDone bool   `json:"revisitDeviceDone,omitempty"`
}

// pruneBatchSize bounds one write transaction's deletions. Keys are timestamp-ordered, so
// a larger value trades writer-lock time for transaction overhead on SD-card storage.
const pruneBatchSize = 10_000

// defaultFlushInterval is the durability window for buffered metrics writes. One owned
// goroutine commits the queue on this interval and on clean shutdown.
const defaultFlushInterval = time.Second

// defaultSnapshotFlushTimeout bounds how long a backup waits for queued metrics before
// giving up with an error instead of blocking the request indefinitely.
const defaultSnapshotFlushTimeout = 5 * time.Second

// defaultMaxPending bounds the in-memory queue if disk writes stall.
const defaultMaxPending = 10_000

// migrationBatchSize bounds the rows copied before one v2 write transaction.
const migrationBatchSize = 1_000

var errMigrationBatch = errors.New("metrics migration batch full")

type pendingSample struct {
	deviceID  string
	expose    string
	timestamp time.Time
	v1Value   []byte
	v2Value   []byte
}

// contextMutex serialises metrics writers while allowing shutdown to stop waiting for a
// lock held by a prune or migration. Lock remains available to non-cancellable maintenance
// work; LockContext is used by flushes whose caller owns a deadline.
type contextMutex struct {
	token chan struct{}
}

func newContextMutex() *contextMutex {
	m := &contextMutex{token: make(chan struct{}, 1)}
	m.token <- struct{}{}
	return m
}

func (m *contextMutex) Lock() {
	<-m.token
}

func (m *contextMutex) Unlock() {
	m.token <- struct{}{}
}

func (m *contextMutex) LockContext(ctx context.Context) error {
	select {
	case <-m.token:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type MetricsRepo struct {
	keyGenerator domain.TimestampedKeyGenerator
	kvdb         storage.KeyValueDatabase
	clock        utils.Clock

	// cache for tailing recent metrics
	tailWindow    time.Duration
	tailCache     map[string][]domain.CachedEntry
	tailCacheLock sync.RWMutex

	maintenanceLock sync.Mutex
	maintenance     domain.MaintenanceStatus

	// writeMu serialises flushes, prunes and purges. It prevents a purge from racing a
	// flush that would otherwise rewrite a deleted reading.
	writeMu *contextMutex

	pendingMu    sync.Mutex
	pending      []pendingSample
	pendingCount int
	maxPending   int

	flushInterval time.Duration
	stopFlush     chan struct{}
	flushDone     chan struct{}

	// rollupInterval is zero when the rollup worker is disabled (tests and opt-out
	// configurations). Production starts it after v2 raw storage is available.
	rollupInterval time.Duration
	stopRollup     chan struct{}
	rollupDone     chan struct{}

	v2Active atomic.Bool

	migrationCtx    context.Context
	migrationCancel context.CancelFunc
	migrationDone   chan struct{}
	migrationErr    error

	writeCount     atomic.Uint64
	writeFailures  atomic.Uint64
	flushCount     atomic.Uint64
	queryCount     atomic.Uint64
	prunedReadings atomic.Uint64

	closeOnce sync.Once
	closeErr  error
}

// RepoOption configures buffering and migration behavior. Tests use the zero-value
// defaults (synchronous flush and migration); production opts into buffering and a
// background migration.
type RepoOption func(*MetricsRepo)

// WithFlushInterval buffers writes for d. A non-positive interval flushes synchronously
// inside Store, which keeps existing and test callers deterministic.
func WithFlushInterval(d time.Duration) RepoOption {
	return func(r *MetricsRepo) { r.flushInterval = d }
}

// WithAsyncMigration runs the v1-to-v2 copy in the background. Without it the constructor
// completes the migration before returning, which tests rely on.
func WithAsyncMigration() RepoOption {
	return func(r *MetricsRepo) {
		ctx, cancel := context.WithCancel(context.Background())
		r.migrationCtx = ctx
		r.migrationCancel = cancel
	}
}

// WithRollupInterval enables background history rollups for d. A non-positive interval
// leaves the worker disabled so tests and lightweight configurations pay no goroutine or
// background reads. Existing rollup buckets stay readable either way.
func WithRollupInterval(d time.Duration) RepoOption {
	return func(r *MetricsRepo) { r.rollupInterval = d }
}

func NewMetricsRepo() (domain.Repository, error) {
	kvdb, err := storage.NewBoltKeyValueDatabase(filepath.Join(utils.GetDataDir(), metricsBaseFilename), metricsBucketName)
	if err != nil {
		return nil, err
	}
	return NewMetricsRepoFromDatabase(kvdb, utils.NewRealClock(), 90*time.Second,
		WithFlushInterval(defaultFlushInterval), WithAsyncMigration(), WithRollupInterval(defaultRollupInterval))
}

func NewMetricsRepoFromDatabase(kvdb storage.KeyValueDatabase, clock utils.Clock, tailWindow time.Duration, opts ...RepoOption) (domain.Repository, error) {
	repo := &MetricsRepo{
		keyGenerator:  domain.NewTimestampedKeyGenerator(clock),
		kvdb:          kvdb,
		clock:         clock,
		tailWindow:    tailWindow,
		tailCache:     make(map[string][]domain.CachedEntry),
		tailCacheLock: sync.RWMutex{},
		writeMu:       newContextMutex(),
		maxPending:    defaultMaxPending,
		stopFlush:     make(chan struct{}),
		flushDone:     make(chan struct{}),
		stopRollup:    make(chan struct{}),
		rollupDone:    make(chan struct{}),
		migrationDone: make(chan struct{}),
	}
	for _, opt := range opts {
		opt(repo)
	}
	if err := repo.loadLayout(); err != nil {
		_ = kvdb.Close()
		return nil, err
	}
	if through, ok := repo.RollupThrough(); ok {
		repo.maintenance.RollupThrough = through
	}
	if repo.rollupInterval > 0 {
		repo.setRollupState(domain.RollupStateBackfilling, "")
	}

	async := repo.migrationCtx != nil
	switch {
	case repo.v2Active.Load():
		repo.setMigrationState(domain.MigrationStateComplete, "")
	case async:
		repo.setMigrationState(domain.MigrationStatePending, "")
	}
	if repo.flushInterval > 0 {
		go repo.flushLoop()
	} else {
		close(repo.flushDone)
	}
	if async {
		go repo.runMigration()
	} else {
		if err := repo.migrateLegacy(); err != nil {
			// The flusher may already be running; stop it before closing the database so
			// the failed constructor does not leak a goroutine retrying a closed store.
			if repo.flushInterval > 0 {
				close(repo.stopFlush)
				<-repo.flushDone
			}
			_ = kvdb.Close()
			return nil, err
		}
		close(repo.migrationDone)
	}
	if repo.rollupInterval > 0 {
		go repo.rollupLoop()
	} else {
		repo.setRollupState(domain.RollupStateDisabled, "")
		close(repo.rollupDone)
	}
	return repo, nil
}

func (s *MetricsRepo) loadLayout() error {
	value, err := s.kvdb.Get([]byte(metricsLayoutKey))
	if err != nil {
		return fmt.Errorf("read metrics layout: %w", err)
	}
	if string(value) == metricsLayoutV2 {
		s.v2Active.Store(true)
		// A crash after writing the layout marker but before clearing the cursor is
		// harmless; remove the stale resume value now that migration is complete.
		// Read first so a normal v2 startup does not issue a needless write transaction.
		if raw, err := s.kvdb.Get([]byte(metricsMigrationCursorKey)); err == nil && len(raw) > 0 {
			if err := s.kvdb.DeleteKey([]byte(metricsMigrationCursorKey)); err != nil {
				utils.LogWarnf("metrics migration: clear stale cursor: %v", err)
			}
		}
	}
	return nil
}

// loadMigrationCursor reads the bounded resume position. A malformed value restarts the
// idempotent copy safely rather than failing startup.
func (s *MetricsRepo) loadMigrationCursor() *migrationCursor {
	raw, err := s.kvdb.Get([]byte(metricsMigrationCursorKey))
	if err != nil {
		utils.LogWarnf("metrics migration: read cursor: %v", err)
		return nil
	}
	if len(raw) == 0 {
		return nil
	}
	var cursor migrationCursor
	if err := json.Unmarshal(raw, &cursor); err != nil || cursor.Device == "" {
		utils.LogWarnf("metrics migration: ignoring invalid resume cursor")
		return nil
	}
	return &cursor
}

// saveMigrationCursor persists one resume point. It is written under writeMu with the
// batch it describes so a crash repeats at most that batch.
func (s *MetricsRepo) saveMigrationCursor(cursor migrationCursor) error {
	raw, err := json.Marshal(cursor)
	if err != nil {
		return fmt.Errorf("encode migration cursor: %w", err)
	}
	if err := s.kvdb.Set([]byte(metricsMigrationCursorKey), raw); err != nil {
		return fmt.Errorf("write migration cursor: %w", err)
	}
	return nil
}

// WaitForMigration waits for a background migration. Production never needs it; tests and
// diagnostics use it to avoid racing a v1 fixture with v2 queries.
func (s *MetricsRepo) WaitForMigration(ctx context.Context) error {
	select {
	case <-s.migrationDone:
		return s.migrationErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Flush commits queued samples now. It is used by graceful shutdown and tests; normal
// callers rely on the flusher.
func (s *MetricsRepo) Flush(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	return s.flushPending(ctx)
}

// Close flushes queued samples and releases the database with the default five-second
// shutdown budget.
func (s *MetricsRepo) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.CloseContext(ctx)
}

// CloseContext stops the flush, rollup and migration owners, flushes queued samples and
// closes the database within ctx. Worker joins, write-lock acquisition and the final flush
// wait honour the deadline. If the deadline expires, the context error is returned and an
// in-flight flush, rollup window or bbolt close continues in the background because a
// transaction already in progress cannot be cancelled. It is safe to call more than once.
func (s *MetricsRepo) CloseContext(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	s.closeOnce.Do(func() {
		// Cancel migration first so it can release writeMu after its current batch and
		// let an in-flight flush finish before the shutdown deadline.
		if s.migrationCancel != nil {
			s.migrationCancel()
		}
		if s.rollupInterval > 0 {
			close(s.stopRollup)
		}
		if s.flushInterval > 0 {
			close(s.stopFlush)
			if err := waitForMetricsOwner(ctx, s.flushDone, "flusher"); err != nil {
				s.closeErr = err
			}
		}
		if err := waitForMetricsOwner(ctx, s.rollupDone, "rollup worker"); err != nil && s.closeErr == nil {
			s.closeErr = err
		}
		if err := waitForMetricsOwner(ctx, s.migrationDone, "migration"); err != nil && s.closeErr == nil {
			s.closeErr = err
		}
		if s.closeErr == nil {
			if err := ctx.Err(); err != nil {
				s.closeErr = err
			} else {
				flushDone := make(chan error, 1)
				go func() { flushDone <- s.flushPending(ctx) }()
				select {
				case err := <-flushDone:
					if err != nil {
						s.closeErr = err
					}
				case <-ctx.Done():
					s.closeErr = ctx.Err()
				}
			}
		}
		if err := s.closeDatabase(ctx); err != nil && s.closeErr == nil {
			s.closeErr = err
		}
	})
	return s.closeErr
}

// waitForMetricsOwner bounds a worker join by the shutdown context.
func waitForMetricsOwner(ctx context.Context, done <-chan struct{}, owner string) error {
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return fmt.Errorf("metrics %s did not stop before shutdown: %w", owner, ctx.Err())
	}
}

// closeDatabase starts the bbolt close exactly once and lets the caller stop waiting at
// its deadline. bbolt close itself waits for active transactions, so the close goroutine
// may finish after a timed-out shutdown returns.
func (s *MetricsRepo) closeDatabase(ctx context.Context) error {
	done := make(chan error, 1)
	go func() { done <- s.kvdb.Close() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		utils.LogWarn("metrics database close continuing after shutdown deadline")
		return ctx.Err()
	}
}

func (s *MetricsRepo) Store(id string, data map[string]any) error {
	if len(data) == 0 {
		return nil
	}
	now := s.clock.Now()
	samples := make([]pendingSample, 0, len(data))
	tail := make([]domain.CachedEntry, 0, len(data))
	for exposeName, value := range data {
		if isReservedExposeName(exposeName) {
			return fmt.Errorf("expose name %q is reserved for rollup buckets", exposeName)
		}
		var v1Value []byte
		if !s.v2Active.Load() {
			encoded, err := utils.AnyToByteArray(value)
			if err != nil {
				return fmt.Errorf("encode legacy metric value for %s: %w", exposeName, err)
			}
			v1Value = encoded
		}
		v2Value, err := domain.EncodeMetricValue(value)
		if err != nil {
			return fmt.Errorf("encode metric value for %s: %w", exposeName, err)
		}
		samples = append(samples, pendingSample{
			deviceID:  id,
			expose:    exposeName,
			timestamp: now,
			v1Value:   v1Value,
			v2Value:   v2Value,
		})
		tail = append(tail, domain.CachedEntry{
			ExposeName: exposeName,
			Timestamp:  now,
			Value:      v2Value,
		})
	}

	s.pendingMu.Lock()
	s.pending = append(s.pending, samples...)
	s.pendingCount = len(s.pending)
	full := s.pendingCount >= s.maxPending
	s.pendingMu.Unlock()

	s.updateTailCache(id, tail)

	if s.flushInterval <= 0 || full {
		return s.flushPending(context.Background())
	}
	return nil
}

func (s *MetricsRepo) flushLoop() {
	defer close(s.flushDone)
	ticker := time.NewTicker(s.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopFlush:
			return
		case <-ticker.C:
		}
		if err := s.flushPending(context.Background()); err != nil {
			utils.LogErrorf("metrics flush failed: %v", err)
		}
	}
}

func (s *MetricsRepo) flushPending(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := s.writeMu.LockContext(ctx); err != nil {
		return err
	}
	defer s.writeMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}

	s.pendingMu.Lock()
	if len(s.pending) == 0 {
		s.pendingMu.Unlock()
		return nil
	}
	batch := s.pending
	s.pending = nil
	s.pendingCount = 0
	s.pendingMu.Unlock()

	// writeMu excludes migration marker publication, so one read of the flag applies to
	// the whole batch and the dual-write decision cannot change mid-flush.
	v2Active := s.v2Active.Load()
	capacity := len(batch)
	if !v2Active {
		capacity *= 2
	}
	entries := make([]storage.BatchEntry, 0, capacity)
	for _, sample := range batch {
		if err := ctx.Err(); err != nil {
			s.requeue(batch)
			return err
		}
		if v2Active {
			entries = append(entries, storage.BatchEntry{
				Bucket: sample.deviceID, SubBucket: sample.expose,
				Key: encodeTimestamp(sample.timestamp), Value: sample.v2Value,
			})
			continue
		}
		entries = append(entries,
			storage.BatchEntry{
				Bucket: sample.deviceID,
				Key:    s.keyGenerator.CreateKeyFromTimestamp(sample.expose, sample.timestamp),
				Value:  sample.v1Value,
			},
			storage.BatchEntry{
				Bucket: sample.deviceID, SubBucket: sample.expose,
				Key: encodeTimestamp(sample.timestamp), Value: sample.v2Value,
			},
		)
	}
	// Do not start a write when the shutdown budget is already spent.
	if err := ctx.Err(); err != nil {
		s.requeue(batch)
		return err
	}

	if err := s.kvdb.WriteBatch(entries); err != nil {
		s.writeFailures.Add(1)
		s.maintenanceLock.Lock()
		s.maintenance.LastWriteError = "write_failed"
		s.maintenanceLock.Unlock()
		s.requeue(batch)
		return err
	}

	s.writeCount.Add(uint64(len(batch)))
	s.flushCount.Add(1)
	s.maintenanceLock.Lock()
	s.maintenance.LastWriteAt = s.clock.Now()
	s.maintenance.LastWriteError = ""
	s.maintenanceLock.Unlock()
	return nil
}

// requeue puts a failed batch ahead of samples accepted while the write ran. If the
// combined queue exceeds maxPending, the oldest samples are dropped and counted in the
// log so a stalled disk does not grow memory without an operator-visible signal.
func (s *MetricsRepo) requeue(samples []pendingSample) {
	s.pendingMu.Lock()
	pending := append(samples, s.pending...)
	dropped := 0
	if len(pending) > s.maxPending {
		dropped = len(pending) - s.maxPending
		pending = pending[len(pending)-s.maxPending:]
	}
	if dropped > 0 {
		// Copy so the dropped prefix is not retained by the backing array.
		pending = append([]pendingSample(nil), pending...)
	}
	s.pending = pending
	s.pendingCount = len(pending)
	s.pendingMu.Unlock()
	if dropped > 0 {
		utils.LogWarnf("metrics buffer overflow dropped %d oldest samples", dropped)
	}
}

func (s *MetricsRepo) ViewDeviceTimeRange(device *devices.Device, from time.Time, to time.Time) (*domain.DeviceMetricsResult, error) {
	s.queryCount.Add(1)
	collectors, err := s.prepareExposeCollectors(device, from, to)
	if err != nil {
		return nil, err
	}

	if err := s.execute(device.Id, from, to, nil, collectors); err != nil {
		return nil, err
	}

	result := s.finalizeCollectors(collectors, device.Id)
	return result, nil
}

func (s *MetricsRepo) Prune(expireAt time.Duration) error {
	started := s.clock.Now()
	s.maintenanceLock.Lock()
	s.maintenance.LastStartedAt = started
	s.maintenanceLock.Unlock()

	s.writeMu.Lock()
	defer s.writeMu.Unlock()

	currentTime := started
	cutoff := currentTime.Add(-expireAt)
	s.dropPendingBefore(cutoff)
	// Count the authoritative layout so "readings removed" means one logical reading,
	// not the v1+v2 copy retained during the migration window.
	v2Active := s.v2Active.Load()
	deletedV1, err := s.kvdb.DeleteBefore(s.keyGenerator.CreateKeyPrefixFromTimestamp(cutoff), pruneBatchSize)
	deletedV2 := 0
	if err == nil {
		// Count only raw readings; rollup rows are derived and would inflate the logical
		// reading count an operator sees in health.
		deletedV2, err = s.kvdb.DeleteNestedBeforeFiltered(encodeTimestamp(cutoff), pruneBatchSize, isRollupBucket)
	}
	if err == nil {
		// A bucket that contains the cutoff still has retained samples. Delete by bucket
		// start so the boundary minute/hour is kept instead of leaving a rollup gap.
		err = s.deleteRollupResolutionBefore(cutoff, domain.RollupResolutionMinute)
	}
	if err == nil {
		err = s.deleteRollupResolutionBefore(cutoff, domain.RollupResolutionHour)
	}
	if err == nil {
		err = s.advanceRollupCoverageLocked(cutoff)
	}
	deleted := deletedV1
	if v2Active {
		deleted = deletedV2
	}
	// A sample enqueued while the deletes ran must not be resurrected by the next flush.
	s.dropPendingBefore(cutoff)
	if err == nil {
		s.clearTailCache()
	}
	if deleted > 0 {
		s.prunedReadings.Add(uint64(deleted))
	}

	s.maintenanceLock.Lock()
	s.maintenance.LastFinishedAt = s.clock.Now()
	if err != nil {
		// The full error may include storage paths; health only needs a bounded category.
		s.maintenance.LastError = "prune_failed"
	} else {
		s.maintenance.LastError = ""
	}
	s.maintenanceLock.Unlock()
	if err != nil {
		return err
	}
	utils.LogInfof("Metrics prune removed %d readings older than %s", deleted, cutoff.Format(time.RFC3339))
	return nil
}

// Maintenance reports the last prune outcome and process-lifetime metrics counters. The
// returned value is a copy, so callers cannot mutate repository state.
func (s *MetricsRepo) Maintenance() domain.MaintenanceStatus {
	s.maintenanceLock.Lock()
	status := s.maintenance
	s.maintenanceLock.Unlock()
	status.WriteCount = s.writeCount.Load()
	status.WriteFailures = s.writeFailures.Load()
	status.FlushCount = s.flushCount.Load()
	status.QueryCount = s.queryCount.Load()
	status.PrunedReadings = s.prunedReadings.Load()
	return status
}

// DeleteBefore removes readings older than cutoff and drops the tail cache, which may still
// hold entries from the deleted window. It never touches device or configuration state.
func (s *MetricsRepo) DeleteBefore(cutoff time.Time) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	s.dropPendingBefore(cutoff)
	// Count the authoritative layout so "readings removed" means one logical reading,
	// not the v1+v2 copy retained during the migration window.
	v2Active := s.v2Active.Load()
	deletedV1, err := s.kvdb.DeleteBefore(s.keyGenerator.CreateKeyPrefixFromTimestamp(cutoff), pruneBatchSize)
	deletedV2 := 0
	if err == nil {
		// Count only raw readings; rollup rows are derived and would inflate the logical
		// reading count an operator sees in health.
		deletedV2, err = s.kvdb.DeleteNestedBeforeFiltered(encodeTimestamp(cutoff), pruneBatchSize, isRollupBucket)
	}
	if err == nil {
		// A bucket that contains the cutoff still has retained samples. Delete by bucket
		// start so the boundary minute/hour is kept instead of leaving a rollup gap.
		err = s.deleteRollupResolutionStrictBefore(cutoff, domain.RollupResolutionMinute)
	}
	if err == nil {
		err = s.deleteRollupResolutionStrictBefore(cutoff, domain.RollupResolutionHour)
	}
	if err == nil {
		err = s.advanceRollupCoverageStrictLocked(cutoff)
	}
	deleted := deletedV1
	if v2Active {
		deleted = deletedV2
	}
	// A sample enqueued while the deletes ran must not be resurrected by the next flush.
	s.dropPendingBefore(cutoff)
	if err != nil {
		return err
	}
	s.prunedReadings.Add(uint64(deleted))
	s.clearTailCache()
	utils.LogInfof("Metrics purge removed %d readings older than %s", deleted, cutoff.Format(time.RFC3339))
	return nil
}

// dropPendingBefore removes queued samples older than cutoff so a later flush cannot
// resurrect them. Caller holds writeMu.
func (s *MetricsRepo) dropPendingBefore(cutoff time.Time) {
	s.pendingMu.Lock()
	defer s.pendingMu.Unlock()
	kept := s.pending[:0]
	for _, sample := range s.pending {
		if sample.timestamp.Before(cutoff) {
			continue
		}
		kept = append(kept, sample)
	}
	s.pending = kept
	s.pendingCount = len(s.pending)
}

// Snapshot flushes queued samples with a bounded default timeout and then opens a
// consistent read view for backup, so an archive does not omit readings accepted inside
// the durability window or block forever behind a stalled writer.
func (s *MetricsRepo) Snapshot() (storage.Snapshot, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultSnapshotFlushTimeout)
	defer cancel()
	return s.SnapshotContext(ctx)
}

// SnapshotContext flushes queued samples within ctx before opening a consistent backup
// view. A deadline or failed flush returns an error instead of silently omitting samples;
// a flush already writing to bbolt may finish in the background after the deadline.
func (s *MetricsRepo) SnapshotContext(ctx context.Context) (storage.Snapshot, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return storage.Snapshot{}, err
	}
	flushDone := make(chan error, 1)
	go func() { flushDone <- s.flushPending(ctx) }()
	select {
	case err := <-flushDone:
		if err != nil {
			return storage.Snapshot{}, fmt.Errorf("flush metrics before snapshot: %w", err)
		}
	case <-ctx.Done():
		utils.LogWarn("metrics snapshot flush continuing after deadline")
		return storage.Snapshot{}, ctx.Err()
	}
	if err := ctx.Err(); err != nil {
		return storage.Snapshot{}, err
	}
	return s.kvdb.Snapshot()
}

// Compact flushes queued samples and rewrites the metrics file so freed pages leave it.
// The database lifecycle lock blocks reads, writes and snapshots for the swap; the
// caller sees a reopened database and every committed reading remains readable. The
// pre-compaction flush is bounded so a stalled writer cannot hold the admin action open.
func (s *MetricsRepo) Compact() (storage.CompactionResult, error) {
	ctx, cancel := context.WithTimeout(context.Background(), defaultSnapshotFlushTimeout)
	defer cancel()
	if err := s.Flush(ctx); err != nil {
		return storage.CompactionResult{}, fmt.Errorf("flush metrics before compaction: %w", err)
	}
	result, err := s.kvdb.Compact()
	if err != nil {
		return storage.CompactionResult{}, fmt.Errorf("compact metrics: %w", err)
	}
	return result, nil
}

func (s *MetricsRepo) QueryDevice(deviceID string,
	from, to time.Time, filters []domain.MetricFilter, collectors map[string]domain.ExposeResult) (*domain.DeviceMetricsResult, error) {
	s.queryCount.Add(1)
	if err := s.execute(deviceID, from, to, filters, collectors); err != nil {
		return nil, err
	}

	result := s.finalizeCollectors(collectors, deviceID)
	return result, nil
}

func (s *MetricsRepo) execute(deviceID string, from, to time.Time, filters []domain.MetricFilter, collectors map[string]domain.ExposeResult) error {

	// Snapshot the cache once so pruning cannot move the split during this read.
	entries := s.tailEntries(deviceID)
	dbFrom, dbTo, tailFrom := from, to, to
	if len(entries) > 0 {
		dbFrom, dbTo, tailFrom = computeDatabaseRange(from, to, entries[0].Timestamp)
	}
	if err := s.queryDatabase(deviceID, dbFrom, dbTo, filters, collectors); err != nil {
		// With no persisted bucket yet, the tail cache is still a valid source (for example
		// immediately after a buffered write). Otherwise preserve the legacy missing-device
		// error for callers such as ViewMetrics.
		if len(entries) == 0 || !errors.Is(err, berrors.ErrBucketNotFound) {
			return err
		}
	}
	if len(entries) > 0 {
		return collectTail(entries, tailFrom, to, filters, collectors)
	}

	return nil
}

// updateTailCache keeps recent encoded readings for read-your-writes before the next
// flush. It trims each device to tailWindow based on the process clock.
func (s *MetricsRepo) updateTailCache(deviceID string, newEntries []domain.CachedEntry) {
	if s.tailWindow == 0 || len(newEntries) == 0 {
		return
	}
	now := s.clock.Now()

	s.tailCacheLock.Lock()
	defer s.tailCacheLock.Unlock()

	entries := s.tailCache[deviceID]
	entries = append(entries, newEntries...)

	cutoff := now.Add(-s.tailWindow)
	idx := 0
	for ; idx < len(entries); idx++ {
		if entries[idx].Timestamp.After(cutoff) {
			break
		}
	}
	if idx > 0 {
		entries = entries[idx:]
	}

	s.tailCache[deviceID] = entries
}

// clearTailCache drops every cached reading after a prune or purge. Callers hold writeMu,
// so no flush can persist a sample after the cache is cleared; a report accepted after
// the purge is newer than the cutoff and is cached normally.
func (s *MetricsRepo) clearTailCache() {
	s.tailCacheLock.Lock()
	s.tailCache = make(map[string][]domain.CachedEntry)
	s.tailCacheLock.Unlock()
}

// setMigrationState records the background v1-to-v2 copy outcome for health. The error
// category is bounded; raw storage text stays in the log.
func (s *MetricsRepo) setMigrationState(state, errorCategory string) {
	s.maintenanceLock.Lock()
	s.maintenance.MigrationState = state
	s.maintenance.MigrationError = errorCategory
	s.maintenanceLock.Unlock()
}

func (s *MetricsRepo) prepareExposeCollectors(device *devices.Device, from, to time.Time) (map[string]domain.ExposeResult, error) {
	exposeNames := device.ExposeNames()
	sort.Strings(exposeNames)

	collectors := make(map[string]domain.ExposeResult, len(exposeNames))
	for _, name := range exposeNames {
		ex, ok := device.GetExpose(name)
		if !ok || ex == nil {
			continue
		}
		r, err := domain.NewExposeResult(ex.Name, ex.Type, domain.AggNone, from, to)
		if err != nil {
			// unknown expose type, skip
			continue
		}
		collectors[ex.Name] = r
	}

	return collectors, nil
}

func (s *MetricsRepo) finalizeCollectors(collectors map[string]domain.ExposeResult, deviceID string) *domain.DeviceMetricsResult {
	result := domain.NewDeviceMetricsResult(deviceID)

	for _, c := range collectors {
		if c.Size() == 0 {
			continue
		}
		c.Flush()
		result.Add(c)
	}

	return result
}

func computeDatabaseRange(from, to, tailStart time.Time) (time.Time, time.Time, time.Time) {

	dbFrom := from
	dbTo := to

	// The tail owns its lower boundary; a query ending there must not read it twice.
	if !to.Before(tailStart) {
		dbTo = tailStart.Add(-time.Nanosecond)
	}

	if from.After(tailStart) {
		tailStart = from
	}
	return dbFrom, dbTo, tailStart
}

func (s *MetricsRepo) queryDatabase(deviceID string,
	dbFrom, dbTo time.Time,
	filters []domain.MetricFilter,
	collectors map[string]domain.ExposeResult) error {

	if dbTo.Before(dbFrom) {
		return nil
	}
	if s.v2Active.Load() {
		return s.queryDatabaseV2(deviceID, dbFrom, dbTo, filters, collectors)
	}
	return s.queryDatabaseV1(deviceID, dbFrom, dbTo, filters, collectors)
}

func (s *MetricsRepo) queryDatabaseV1(deviceID string,
	dbFrom, dbTo time.Time,
	filters []domain.MetricFilter,
	collectors map[string]domain.ExposeResult) error {

	fromKey := s.keyGenerator.CreateKeyPrefixFromTimestamp(dbFrom)
	toKey := s.keyGenerator.CreateMaxKeyFromTimestamp(dbTo)

	callback := func(key, value []byte) error {
		if err := checkScan(collectors); err != nil {
			return err
		}
		expose, err := s.keyGenerator.GetIdFromKey(key)
		if err != nil {
			return err
		}
		collector, ok := collectors[expose]
		if !ok {
			return nil
		}

		ts, err := s.keyGenerator.GetTimestampFromkey(key)
		if err != nil {
			return err
		}
		if !query.MatchesFilters(value, filters, collector.GetType()) {
			return nil
		}

		return collector.Collect(ts, value)
	}

	return s.kvdb.ViewInRange(deviceID, fromKey, toKey, callback)
}

func (s *MetricsRepo) queryDatabaseV2(deviceID string,
	dbFrom, dbTo time.Time,
	filters []domain.MetricFilter,
	collectors map[string]domain.ExposeResult) error {

	fromKey := encodeTimestamp(dbFrom)
	toKey := encodeTimestamp(dbTo)
	exposes := make([]string, 0, len(collectors))
	for expose := range collectors {
		exposes = append(exposes, expose)
	}
	sort.Strings(exposes)
	// One read transaction covers every requested expose, so a multi-expose response is a
	// single snapshot and a missing sub-bucket is an empty result rather than an error.
	return s.kvdb.ViewNestedRanges(deviceID, exposes, fromKey, toKey, func(expose string, key, value []byte) error {
		collector, ok := collectors[expose]
		if !ok {
			return nil
		}
		if err := checkScan(collectors); err != nil {
			return err
		}
		ts, err := decodeTimestamp(key)
		if err != nil {
			// One corrupt key must not hide every readable reading in the range.
			return nil
		}
		if !query.MatchesFilters(value, filters, collector.GetType()) {
			return nil
		}
		return collector.Collect(ts, value)
	})
}

// tailEntries returns a stable snapshot; an empty cache falls back to the full DB
// range, including recent persisted samples after a process restart.
func (s *MetricsRepo) tailEntries(deviceID string) []domain.CachedEntry {
	s.tailCacheLock.RLock()
	defer s.tailCacheLock.RUnlock()
	return append([]domain.CachedEntry(nil), s.tailCache[deviceID]...)
}

func collectTail(entries []domain.CachedEntry, from, to time.Time,
	filters []domain.MetricFilter, collectors map[string]domain.ExposeResult) error {

	for _, e := range entries {
		if err := checkScan(collectors); err != nil {
			return err
		}
		// filter by time
		if e.Timestamp.Before(from) || e.Timestamp.After(to) {
			continue
		}

		collector, ok := collectors[e.ExposeName]
		if !ok {
			continue
		}

		if !query.MatchesFilters(e.Value, filters, collector.GetType()) {
			continue
		}

		// merge
		if err := collector.Collect(e.Timestamp, e.Value); err != nil {
			return err
		}
	}

	return nil
}

func checkScan(collectors map[string]domain.ExposeResult) error {
	for _, collector := range collectors {
		if guard, ok := collector.(domain.ScanGuard); ok {
			return guard.CheckScan()
		}
	}
	return nil
}

func encodeTimestamp(t time.Time) []byte {
	// Flip the sign bit so signed UnixNano values sort correctly as unsigned big-endian.
	var buffer [8]byte
	binary.BigEndian.PutUint64(buffer[:], uint64(t.UnixNano())^(1<<63))
	return append([]byte(nil), buffer[:]...)
}

func decodeTimestamp(key []byte) (time.Time, error) {
	if len(key) != 8 {
		return time.Time{}, fmt.Errorf("metrics timestamp key has %d bytes, want 8", len(key))
	}
	// #nosec G115 -- the sign-bit flip round-trips signed UnixNano through unsigned ordering.
	nanos := int64(binary.BigEndian.Uint64(key) ^ (1 << 63))
	return time.Unix(0, nanos).UTC(), nil
}

func (s *MetricsRepo) runMigration() {
	defer close(s.migrationDone)
	if s.v2Active.Load() {
		s.setMigrationState(domain.MigrationStateComplete, "")
		return
	}
	if err := s.migrateLegacy(); err != nil {
		s.migrationErr = err
		if errors.Is(err, context.Canceled) {
			s.setMigrationState(domain.MigrationStateCanceled, "")
			utils.LogWarn("metrics storage v2 migration canceled during shutdown")
			return
		}
		// The error category is safe for health; the detailed error stays in the log.
		s.setMigrationState(domain.MigrationStateFailed, "migration_failed")
		utils.LogErrorf("metrics storage migration failed: %v", err)
		return
	}
	s.setMigrationState(domain.MigrationStateComplete, "")
	utils.LogInfo("metrics storage v2 migration complete")
}

// migrateLegacy copies direct v1 keys into per-expose v2 buckets. It is idempotent and
// resumes from the durable cursor after an interruption; the layout marker is written only
// after a complete pass.
func (s *MetricsRepo) migrateLegacy() error {
	var names []string
	if err := s.kvdb.ViewBucketNames(func(name string) error {
		names = append(names, name)
		return nil
	}); err != nil {
		return err
	}
	sort.Strings(names)
	persisted := migrationCursor{}
	if cursor := s.loadMigrationCursor(); cursor != nil {
		persisted = *cursor
	}
	start := 0
	var resumeAfter []byte
	if persisted.Device != "" {
		index := sort.SearchStrings(names, persisted.Device)
		switch {
		case index < len(names) && names[index] == persisted.Device && persisted.DeviceDone:
			start = index + 1
		case index < len(names) && names[index] == persisted.Device:
			start = index
			resumeAfter = persisted.AfterKey
		default:
			// The cursor device disappeared (bucket removed) or the cursor names a
			// device between remaining buckets. Everything before the cursor was already
			// copied, so continue at the first bucket sorting at/after the cursor name.
			start = index
		}
	}
	// Buckets sorting before the forward cursor were previously treated as complete,
	// but a legacy device bucket may have been created after that pass. Revisit them
	// with separate durable progress that preserves the forward cursor; a partial
	// revisit resumes from its own AfterKey instead of relying on a nested bucket
	// already existing from the first batch.
	if persisted.Device != "" && start > 0 {
		revisit := func(name string, from []byte) error {
			forward := migrationCursor{Device: persisted.Device, AfterKey: persisted.AfterKey, DeviceDone: persisted.DeviceDone}
			return s.migrateDevice(name, from, func(done bool, afterKey []byte) error {
				next := migrationCursor{
					Device: forward.Device, AfterKey: forward.AfterKey, DeviceDone: forward.DeviceDone,
					RevisitDevice: name, RevisitDeviceDone: done,
				}
				if !done {
					next.RevisitAfterKey = afterKey
				}
				if err := s.saveMigrationCursor(next); err != nil {
					return err
				}
				persisted = next
				return nil
			})
		}
		clearRevisit := func() error {
			if persisted.RevisitDevice == "" && !persisted.RevisitDeviceDone && len(persisted.RevisitAfterKey) == 0 {
				return nil
			}
			forward := migrationCursor{Device: persisted.Device, AfterKey: persisted.AfterKey, DeviceDone: persisted.DeviceDone}
			if err := s.saveMigrationCursor(forward); err != nil {
				return err
			}
			persisted = forward
			return nil
		}
		// Finish an interrupted revisit first; another newly-appearing bucket must
		// never overwrite the in-progress revisit marker.
		if persisted.RevisitDevice != "" && !persisted.RevisitDeviceDone {
			pending := persisted.RevisitDevice
			index := sort.SearchStrings(names[:start], pending)
			if index < start && names[index] == pending {
				var from []byte
				if len(persisted.RevisitAfterKey) > 0 {
					from = append(bytes.Clone(persisted.RevisitAfterKey), 0x00)
				}
				if err := revisit(pending, from); err != nil {
					return err
				}
			} else if err := clearRevisit(); err != nil {
				return err
			}
		}
		for index := 0; index < start; index++ {
			name := names[index]
			hasNested, err := s.hasNestedBuckets(name)
			if err != nil {
				return fmt.Errorf("inspect migrated device %s: %w", name, err)
			}
			if hasNested {
				continue
			}
			// Persist the in-progress marker before the first batch creates a
			// nested bucket, so a crash before the progress save resumes this
			// bucket instead of treating it as complete via hasNestedBuckets.
			marker := migrationCursor{
				Device: persisted.Device, AfterKey: persisted.AfterKey, DeviceDone: persisted.DeviceDone,
				RevisitDevice: name,
			}
			if err := s.saveMigrationCursor(marker); err != nil {
				return err
			}
			persisted = marker
			if err := revisit(name, nil); err != nil {
				return err
			}
		}
		if err := clearRevisit(); err != nil {
			return err
		}
	}
	for index := start; index < len(names); index++ {
		name := names[index]
		var from []byte
		if index == start && len(resumeAfter) > 0 {
			// Resume strictly after the last copied key from the interrupted batch.
			from = append(bytes.Clone(resumeAfter), 0x00)
		}
		if err := s.migrateDevice(name, from, func(done bool, afterKey []byte) error {
			next := migrationCursor{Device: name, DeviceDone: done}
			if !done {
				next.AfterKey = afterKey
			}
			return s.saveMigrationCursor(next)
		}); err != nil {
			return err
		}
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.kvdb.Set([]byte(metricsLayoutKey), []byte(metricsLayoutV2)); err != nil {
		return fmt.Errorf("write metrics layout marker: %w", err)
	}
	s.v2Active.Store(true)
	if err := s.kvdb.DeleteKey([]byte(metricsMigrationCursorKey)); err != nil {
		// The marker is authoritative; a stale cursor is cleaned by loadLayout on the
		// next start, so this cannot fail an otherwise complete migration.
		utils.LogWarnf("metrics migration: clear resume cursor: %v", err)
	}
	s.setMigrationState(domain.MigrationStateComplete, "")
	return nil
}

// hasNestedBuckets reports whether a device bucket already contains a v2
// expose sub-bucket. Completed migrations of non-empty v1 devices create one;
// a newly-created legacy bucket sorting before a cursor has none.
func (s *MetricsRepo) hasNestedBuckets(deviceID string) (bool, error) {
	hasNested := false
	err := s.kvdb.ViewNestedBucketNames(deviceID, func(string) error {
		hasNested = true
		return nil
	})
	return hasNested, err
}

func (s *MetricsRepo) migrateDevice(deviceID string, from []byte, onCursor func(done bool, afterKey []byte) error) error {
	upper := bytes.Repeat([]byte{0xff}, 64)
	for {
		entries := make([]storage.BatchEntry, 0, migrationBatchSize)
		var last []byte
		s.writeMu.Lock()
		err := s.kvdb.ViewInRange(deviceID, from, upper, func(key, value []byte) error {
			if s.migrationCtx != nil && s.migrationCtx.Err() != nil {
				return s.migrationCtx.Err()
			}
			if value == nil {
				// A v2 expose bucket; direct v1 keys are the values.
				return nil
			}
			timestamp, err := s.keyGenerator.GetTimestampFromkey(key)
			if err != nil {
				return nil
			}
			expose, err := s.keyGenerator.GetIdFromKey(key)
			if err != nil {
				return nil
			}
			if isReservedExposeName(expose) {
				// Never create a raw bucket that the rollup namespace reserves.
				return nil
			}
			entries = append(entries, storage.BatchEntry{
				Bucket: deviceID, SubBucket: expose,
				Key: encodeTimestamp(timestamp), Value: bytes.Clone(value),
			})
			if len(entries) >= migrationBatchSize {
				// Resume strictly after the last appended key.
				last = bytes.Clone(key)
				return errMigrationBatch
			}
			return nil
		})
		if len(entries) > 0 && (err == nil || errors.Is(err, errMigrationBatch)) {
			if writeErr := s.kvdb.WriteBatch(entries); writeErr != nil {
				s.writeMu.Unlock()
				return fmt.Errorf("migrate device %s: %w", deviceID, writeErr)
			}
		}
		if onCursor != nil {
			switch {
			case err == nil:
				if cursorErr := onCursor(true, nil); cursorErr != nil {
					s.writeMu.Unlock()
					return cursorErr
				}
			case errors.Is(err, errMigrationBatch) && len(last) > 0:
				if cursorErr := onCursor(false, last); cursorErr != nil {
					s.writeMu.Unlock()
					return cursorErr
				}
			}
		}
		s.writeMu.Unlock()
		if err != nil && !errors.Is(err, errMigrationBatch) {
			if errors.Is(err, berrors.ErrBucketNotFound) {
				return nil
			}
			return err
		}
		if !errors.Is(err, errMigrationBatch) {
			return nil
		}
		if len(last) == 0 {
			return nil
		}
		from = append(last, 0x00)
	}
}
