package storage

import (
	"node-herder/internal/metrics/domain"
	"node-herder/internal/metrics/query"
	"node-herder/models/devices"
	"node-herder/utils"
	"node-herder/utils/storage"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

const metricsBaseFilename = "metrics.db"
const metricsBucketName = "metrics"

// pruneBatchSize bounds one write transaction's deletions. Keys are timestamp-ordered, so
// a larger value trades writer-lock time for transaction overhead on SD-card storage.
const pruneBatchSize = 10_000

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
}

func NewMetricsRepo() (domain.Repository, error) {
	kvdb, err := storage.NewBoltKeyValueDatabase(filepath.Join(utils.GetDataDir(), metricsBaseFilename), metricsBucketName)
	if err != nil {
		return nil, err
	}
	return NewMetricsRepoFromDatabase(kvdb, utils.NewRealClock(), 90*time.Second)
}

func NewMetricsRepoFromDatabase(kvdb storage.KeyValueDatabase, clock utils.Clock, tailWindow time.Duration) (domain.Repository, error) {
	repo := &MetricsRepo{
		keyGenerator:  domain.NewTimestampedKeyGenerator(clock),
		kvdb:          kvdb,
		clock:         clock,
		tailWindow:    tailWindow,
		tailCache:     make(map[string][]domain.CachedEntry),
		tailCacheLock: sync.RWMutex{},
	}
	return repo, nil
}

func (s *MetricsRepo) Close() error {
	err := s.kvdb.Close()
	if err != nil {
		return err
	}
	return nil
}

func (s *MetricsRepo) Store(id string, data map[string]any) error {

	callback := func(exposeName string, value any) ([]byte, []byte, error) {
		buffer, err := utils.AnyToByteArray(value)
		if err != nil {
			return nil, nil, err
		}

		return s.keyGenerator.CreateKey(exposeName), buffer, nil
	}

	err := s.kvdb.SetBatch(id, data, callback)
	if err != nil {
		return err
	}

	// cache metrics in tail cache
	s.updateTailCache(id, data)
	return nil
}

func (s *MetricsRepo) ViewDeviceTimeRange(device *devices.Device, from time.Time, to time.Time) (*domain.DeviceMetricsResult, error) {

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

	currentTime := started
	cutoff := currentTime.Add(-expireAt)
	deleted, err := s.kvdb.DeleteBefore(s.keyGenerator.CreateKeyPrefixFromTimestamp(cutoff), pruneBatchSize)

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

// Maintenance reports the last prune outcome for health collection. The returned
// value is a copy, so callers cannot mutate repository state.
func (s *MetricsRepo) Maintenance() domain.MaintenanceStatus {
	s.maintenanceLock.Lock()
	defer s.maintenanceLock.Unlock()
	return s.maintenance
}

// DeleteBefore removes readings older than cutoff and drops the tail cache, which may still
// hold entries from the deleted window. It never touches device or configuration state.
func (s *MetricsRepo) DeleteBefore(cutoff time.Time) error {
	deleted, err := s.kvdb.DeleteBefore(s.keyGenerator.CreateKeyPrefixFromTimestamp(cutoff), pruneBatchSize)
	if err != nil {
		return err
	}
	s.tailCacheLock.Lock()
	s.tailCache = make(map[string][]domain.CachedEntry)
	s.tailCacheLock.Unlock()
	utils.LogInfof("Metrics purge removed %d readings older than %s", deleted, cutoff.Format(time.RFC3339))
	return nil
}

// Snapshot opens a consistent read view of the metrics database for backup.
func (s *MetricsRepo) Snapshot() (storage.Snapshot, error) {
	return s.kvdb.Snapshot()
}

func (s *MetricsRepo) QueryDevice(deviceID string,
	from, to time.Time, filters []domain.MetricFilter, collectors map[string]domain.ExposeResult) (*domain.DeviceMetricsResult, error) {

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
		return err
	}
	if len(entries) > 0 {
		return collectTail(entries, tailFrom, to, filters, collectors)
	}

	return nil
}

func (s *MetricsRepo) updateTailCache(deviceID string, data map[string]any) {

	if s.tailWindow == 0 {
		return
	}

	now := s.clock.Now()

	s.tailCacheLock.Lock()
	defer s.tailCacheLock.Unlock()

	entries := s.tailCache[deviceID]

	// append new entries
	for exposeName, val := range data {
		buf, err := utils.AnyToByteArray(val)
		if err != nil {
			continue
		}

		entries = append(entries, domain.CachedEntry{
			ExposeName: exposeName,
			Timestamp:  now,
			Value:      buf,
		})
	}

	// prune old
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

func (s *MetricsRepo) prepareExposeCollectors(device *devices.Device, from, to time.Time) (map[string]domain.ExposeResult, error) {
	exposeNames := make([]string, 0, len(device.Exposes))
	for k := range device.Exposes {
		exposeNames = append(exposeNames, k)
	}
	sort.Strings(exposeNames)

	collectors := make(map[string]domain.ExposeResult, len(exposeNames))
	for _, name := range exposeNames {
		ex := device.Exposes[name]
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
