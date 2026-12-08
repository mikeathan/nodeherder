package storage

import (
	"context"
	"errors"
	"fmt"
	"node-herder/internal/metrics/domain"
	"node-herder/utils"
	"node-herder/utils/storage"
	"sort"
	"strings"
	"time"

	berrors "go.etcd.io/bbolt/errors"
)

// Rollup buckets live under the same device bucket as raw v2 exposes. The leading control
// characters keep them disjoint from expose names, while the exact expose suffix lets a
// query address one rollup series without a third bucket level.
const (
	rollupBucketPrefix    = "\x00r"
	rollupBucketSeparator = "\x00"

	rollupFormatKey       = "metrics_rollups_format"
	rollupFormatV1        = "1"
	rollupWatermarkKey    = "metrics_rollups_through" // #nosec G101 -- storage key name, not a credential
	rollupFromKey         = "metrics_rollups_from"
	defaultRollupInterval = time.Minute
	// rollupBackfillThreshold separates a real backlog from the normal one-minute
	// catch-up tick, so health does not flicker backfilling/ready every minute.
	rollupBackfillThreshold = time.Hour
)

// rollupBucketName returns the reserved nested bucket for one expose and resolution.
func rollupBucketName(expose, resolution string) string {
	return rollupBucketPrefix + resolution + rollupBucketSeparator + expose
}

// isRollupBucket reports whether a nested bucket name belongs to the rollup layer.
func isRollupBucket(name string) bool {
	return strings.HasPrefix(name, rollupBucketPrefix)
}

// isRollupResolutionBucket reports whether name is a rollup bucket for resolution.
func isRollupResolutionBucket(name, resolution string) bool {
	return strings.HasPrefix(name, rollupBucketPrefix+resolution+rollupBucketSeparator)
}

// skipOtherRollupResolutions lets a prune pass visit only one resolution's buckets.
func skipOtherRollupResolutions(resolution string) func(name string) bool {
	return func(name string) bool { return !isRollupResolutionBucket(name, resolution) }
}

// isReservedExposeName reports an expose name that would collide with a rollup bucket.
// Such names are rejected on write rather than silently shadowed.
func isReservedExposeName(name string) bool {
	return strings.HasPrefix(name, rollupBucketPrefix)
}

// RollupThrough reports the exclusive end of the newest persisted rollup window. The
// boolean is false until the rollup format marker and a valid watermark exist, which
// makes every query fall back to raw data on an un-migrated database.
func (s *MetricsRepo) RollupThrough() (time.Time, bool) {
	format, err := s.kvdb.Get([]byte(rollupFormatKey))
	if err != nil || string(format) != rollupFormatV1 {
		return time.Time{}, false
	}
	raw, err := s.kvdb.Get([]byte(rollupWatermarkKey))
	if err != nil || len(raw) == 0 {
		return time.Time{}, false
	}
	through, err := decodeTimestamp(raw)
	if err != nil {
		return time.Time{}, false
	}
	return through, true
}

// RollupFrom reports the earliest rollup bucket still present, including after retention
// pruning. False means the marker is absent or no rollups have been initialised.
func (s *MetricsRepo) RollupFrom() (time.Time, bool) {
	format, err := s.kvdb.Get([]byte(rollupFormatKey))
	if err != nil || string(format) != rollupFormatV1 {
		return time.Time{}, false
	}
	raw, err := s.kvdb.Get([]byte(rollupFromKey))
	if err != nil || len(raw) == 0 {
		return time.Time{}, false
	}
	from, err := decodeTimestamp(raw)
	if err != nil {
		return time.Time{}, false
	}
	return from, true
}

// ensureRollupCoverage records the first rollup bucket without moving an existing marker.
func (s *MetricsRepo) ensureRollupCoverage(start time.Time) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	// Re-check under the write lock: a concurrent prune may have advanced coverage.
	if _, ok := s.RollupFrom(); ok {
		return nil
	}
	return s.kvdb.Set([]byte(rollupFromKey), encodeTimestamp(start))
}

// advanceRollupCoverageLocked moves the coverage marker forward after retention prunes.
// The boundary bucket is retained, so coverage starts at that bucket's start. The caller
// already holds writeMu.
func (s *MetricsRepo) advanceRollupCoverageLocked(cutoff time.Time) error {
	next := domain.RollupBucketStart(cutoff, domain.RollupResolutionMinute)
	return s.setRollupCoverageLocked(next)
}

// advanceRollupCoverageStrictLocked moves coverage past buckets removed by an explicit
// purge. A bucket starting inside the cutoff is removed, so coverage starts at the next
// minute. The caller already holds writeMu.
func (s *MetricsRepo) advanceRollupCoverageStrictLocked(cutoff time.Time) error {
	next := domain.RollupBucketStart(cutoff, domain.RollupResolutionMinute)
	if next.Before(cutoff) {
		next = next.Add(time.Minute)
	}
	return s.setRollupCoverageLocked(next)
}

func (s *MetricsRepo) setRollupCoverageLocked(next time.Time) error {
	format, err := s.kvdb.Get([]byte(rollupFormatKey))
	if err != nil {
		return err
	}
	if len(format) == 0 {
		// Retention may run before the first rollup worker starts; do not seed coverage
		// for a layer that does not exist yet.
		return nil
	}
	if current, ok := s.RollupFrom(); ok && !current.Before(next) {
		return nil
	}
	return s.kvdb.Set([]byte(rollupFromKey), encodeTimestamp(next))
}

// deleteRollupResolutionBefore removes completed buckets of one resolution. The cutoff is
// aligned down to a bucket start so a bucket overlapping the cutoff is retained: it may
// still contain raw samples newer than the cutoff.
func (s *MetricsRepo) deleteRollupResolutionBefore(cutoff time.Time, resolution string) error {
	_, err := s.kvdb.DeleteNestedBeforeFiltered(
		encodeTimestamp(domain.RollupBucketStart(cutoff, resolution)), pruneBatchSize,
		skipOtherRollupResolutions(resolution))
	return err
}

// deleteRollupResolutionStrictBefore removes every rollup bucket that starts before the
// exact cutoff. Explicit purge must not leave aggregates containing pre-cutoff samples.
func (s *MetricsRepo) deleteRollupResolutionStrictBefore(cutoff time.Time, resolution string) error {
	_, err := s.kvdb.DeleteNestedBeforeFiltered(
		encodeTimestamp(cutoff), pruneBatchSize, skipOtherRollupResolutions(resolution))
	return err
}

// errRollupPointsFull stops a scan once every collector has its point budget.
var errRollupPointsFull = errors.New("rollup point limit reached")

// rollupCollectorsFull reports whether every requested rollup collector reached its limit.
func rollupCollectorsFull(collectors map[string]domain.ExposeResult) bool {
	if len(collectors) == 0 {
		return true
	}
	for _, collector := range collectors {
		result, ok := collector.(*domain.RollupResult)
		if !ok || result.Limit <= 0 || result.Size() < result.Limit {
			return false
		}
	}
	return true
}

// markRollupCollectorsPartial records truncation when another bucket exists after a full scan.
func markRollupCollectorsPartial(collectors map[string]domain.ExposeResult) {
	for _, collector := range collectors {
		if result, ok := collector.(*domain.RollupResult); ok {
			result.Partial = true
		}
	}
}

// QueryRollups scans persisted buckets for the requested numeric collectors. Buckets are
// read in one snapshot; a missing device or rollup bucket yields an empty result. Corrupt
// rows are skipped so one bad bucket cannot hide readable peers, while the collector's
// budget still bounds the scan. The scan stops as soon as every collector is full.
func (s *MetricsRepo) QueryRollups(deviceID string, from, to time.Time, resolution string,
	collectors map[string]domain.ExposeResult) error {
	if domain.RollupPeriod(resolution) == 0 {
		return fmt.Errorf("unsupported rollup resolution %q", resolution)
	}
	bucketNames := make([]string, 0, len(collectors))
	exposes := make(map[string]string, len(collectors))
	for expose, collector := range collectors {
		if collector.GetType() != "numeric" {
			continue
		}
		name := rollupBucketName(expose, resolution)
		bucketNames = append(bucketNames, name)
		exposes[name] = expose
	}
	if len(bucketNames) == 0 {
		return nil
	}
	sort.Strings(bucketNames)
	fromKey := encodeTimestamp(domain.RollupBucketStart(from, resolution))
	toKey := encodeTimestamp(domain.RollupBucketStart(to, resolution))
	err := s.kvdb.ViewNestedRanges(deviceID, bucketNames, fromKey, toKey,
		func(bucket string, key, value []byte) error {
			expose, ok := exposes[bucket]
			if !ok {
				return nil
			}
			if rollupCollectorsFull(collectors) {
				markRollupCollectorsPartial(collectors)
				return errRollupPointsFull
			}
			collector := collectors[expose]
			if err := checkScan(collectors); err != nil {
				if errors.Is(err, domain.ErrHistoryScanBudget) {
					markRollupCollectorsPartial(collectors)
					return errRollupPointsFull
				}
				return err
			}
			timestamp, err := decodeTimestamp(key)
			if err != nil {
				return nil
			}
			if err := collector.Collect(timestamp, value); err != nil {
				return nil
			}
			return nil
		})
	if errors.Is(err, errRollupPointsFull) {
		return nil
	}
	return err
}

// rollupLoop waits for v2 raw storage, advances the watermark continuously until it is
// within one completed window of the clock, then ticks. All catch-up is bounded per
// window and stopRollup interrupts it between windows.
func (s *MetricsRepo) rollupLoop() {
	defer close(s.rollupDone)
	select {
	case <-s.stopRollup:
		return
	case <-s.migrationDone:
	}
	if !s.v2Active.Load() {
		s.setRollupState(domain.RollupStateFailed, "migration_incomplete")
		return
	}
	if err := s.catchUpRollups(context.Background()); err != nil {
		s.recordRollupError(err)
	}
	ticker := time.NewTicker(s.rollupInterval)
	defer ticker.Stop()
	for {
		select {
		case <-s.stopRollup:
			return
		case <-ticker.C:
		}
		if err := s.catchUpRollups(context.Background()); err != nil {
			s.recordRollupError(err)
			if errors.Is(err, context.Canceled) {
				return
			}
		}
	}
}

// GenerateRollups processes every completed rollup window up to the last completed
// minute. It is idempotent, flushes buffered raw samples first, and returns context or
// shutdown cancellation between windows. The background worker calls it; tests and
// maintenance can call it directly for deterministic catch-up.
func (s *MetricsRepo) GenerateRollups(ctx context.Context) error {
	return s.catchUpRollups(ctx)
}

// catchUpRollups processes every completed window up to the last completed minute. The
// watermark advances only after a window is fully written, so a crash repeats the last
// window instead of skipping one; every write is idempotent.
func (s *MetricsRepo) catchUpRollups(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// A completed window must include samples still sitting in the bounded write buffer;
	// otherwise advancing the watermark would permanently omit them.
	if err := s.flushPending(ctx); err != nil {
		return err
	}
	through, ok := s.RollupThrough()
	if !ok {
		if err := s.initialiseRollups(); err != nil {
			return err
		}
		through, _ = s.RollupThrough()
	}
	target := s.lastCompletedMinute()
	if through.After(target) {
		// A backward clock step should rewind the watermark, not replay retention history.
		// Rewinding repeats only the affected windows when time advances again; every write
		// is idempotent.
		if err := s.storeRollupWatermark(target); err != nil {
			return err
		}
		through = target
	}
	if target.Sub(through) > rollupBackfillThreshold {
		s.setRollupState(domain.RollupStateBackfilling, "")
	}
	for through.Before(target) {
		if err := s.rollupCheckpoint(ctx); err != nil {
			return err
		}
		next := through.Add(time.Minute)
		if through.Minute() == 0 && !target.Before(through.Add(time.Hour)) {
			if err := s.rollupHourWindow(through); err != nil {
				return err
			}
			next = through.Add(time.Hour)
		} else {
			if err := s.rollupMinuteWindow(through); err != nil {
				return err
			}
		}
		if err := s.storeRollupWatermark(next); err != nil {
			return err
		}
		through = next
		if err := s.rollupPause(ctx); err != nil {
			return err
		}
	}
	s.setRollupState(domain.RollupStateReady, "")
	return nil
}

// rollupPause yields between completed windows so a long backfill does not monopolise
// the disk/CPU. Direct test catch-up (no worker interval) stays synchronous.
func (s *MetricsRepo) rollupPause(ctx context.Context) error {
	if s.rollupInterval <= 0 {
		return nil
	}
	timer := time.NewTimer(10 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-s.stopRollup:
		return context.Canceled
	case <-timer.C:
		return nil
	}
}

// rollupCheckpoint stops between windows when the caller cancelled or the repository is
// shutting down. Windows are the unit of resumable work, so no partial window is left
// without its watermark.
func (s *MetricsRepo) rollupCheckpoint(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	select {
	case <-s.stopRollup:
		return context.Canceled
	default:
		return nil
	}
}

// initialiseRollups writes the format marker and sets the first watermark to the oldest
// readable raw minute, or to the current minute when the database is empty.
func (s *MetricsRepo) initialiseRollups() error {
	existing, err := s.kvdb.Get([]byte(rollupFormatKey))
	if err != nil {
		return fmt.Errorf("read rollup format marker: %w", err)
	}
	if len(existing) > 0 && string(existing) != rollupFormatV1 {
		// A future format may have incompatible semantics. Refuse to rewrite it rather
		// than silently converting the database back to v1.
		return fmt.Errorf("unsupported rollup format %q", existing)
	}
	if err := s.kvdb.Set([]byte(rollupFormatKey), []byte(rollupFormatV1)); err != nil {
		return fmt.Errorf("write rollup format marker: %w", err)
	}
	oldest, err := s.oldestRawStart()
	if err != nil {
		return fmt.Errorf("find oldest raw reading: %w", err)
	}
	if oldest.IsZero() {
		oldest = s.lastCompletedMinute()
	}
	start := domain.RollupBucketStart(oldest, domain.RollupResolutionMinute)
	if err := s.ensureRollupCoverage(start); err != nil {
		return fmt.Errorf("write rollup coverage: %w", err)
	}
	return s.storeRollupWatermark(start)
}

func (s *MetricsRepo) storeRollupWatermark(at time.Time) error {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	if err := s.kvdb.Set([]byte(rollupWatermarkKey), encodeTimestamp(at)); err != nil {
		return fmt.Errorf("write rollup watermark: %w", err)
	}
	s.maintenanceLock.Lock()
	s.maintenance.RollupThrough = at
	s.maintenanceLock.Unlock()
	return nil
}

func (s *MetricsRepo) setRollupState(state, errorCategory string) {
	s.maintenanceLock.Lock()
	s.maintenance.RollupState = state
	s.maintenance.RollupError = errorCategory
	s.maintenanceLock.Unlock()
	if state == domain.RollupStateFailed {
		utils.LogWarnf("metrics rollups failed: %s", errorCategory)
	}
}

func (s *MetricsRepo) recordRollupError(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	s.maintenanceLock.Lock()
	s.maintenance.RollupFailures++
	s.maintenance.RollupError = "rollup_failed"
	state := s.maintenance.RollupState
	s.maintenanceLock.Unlock()
	if state != domain.RollupStateFailed {
		s.setRollupState(domain.RollupStateFailed, "rollup_failed")
		utils.LogErrorf("metrics rollup generation failed: %v", err)
	}
}

// lastCompletedMinute is the exclusive end of the last minute whose samples are final.
func (s *MetricsRepo) lastCompletedMinute() time.Time {
	return domain.RollupBucketStart(s.clock.Now().UTC(), domain.RollupResolutionMinute)
}

// rollupMinuteWindow aggregates and stores one completed minute for every numeric expose,
// then folds the hour when the minute closes one.
func (s *MetricsRepo) rollupMinuteWindow(start time.Time) error {
	devices, err := s.metricDeviceIDs()
	if err != nil {
		return err
	}
	for _, device := range devices {
		select {
		case <-s.stopRollup:
			return context.Canceled
		default:
		}
		if err := s.rollupDevice(device, start, start.Add(time.Minute), 1); err != nil {
			return err
		}
	}
	if start.Minute() == 59 {
		return s.foldHour(start.Add(-59*time.Minute), start.Add(time.Minute))
	}
	return nil
}

// rollupHourWindow backfills one hour from raw data, writing both minute and hour buckets.
func (s *MetricsRepo) rollupHourWindow(start time.Time) error {
	const chunk = 5 * time.Minute
	end := start.Add(time.Hour)
	devices, err := s.metricDeviceIDs()
	if err != nil {
		return err
	}
	for from := start; from.Before(end); from = from.Add(chunk) {
		select {
		case <-s.stopRollup:
			return context.Canceled
		default:
		}
		chunkEnd := from.Add(chunk)
		if chunkEnd.After(end) {
			chunkEnd = end
		}
		for _, device := range devices {
			select {
			case <-s.stopRollup:
				return context.Canceled
			default:
			}
			if err := s.rollupDevice(device, from, chunkEnd, 5); err != nil {
				return err
			}
		}
	}
	return s.foldHour(start, end)
}

// rollupDevice aggregates one device range. expectedBuckets sizes the batch; the actual
// rows come from the samples present, so gaps stay absent.
func (s *MetricsRepo) rollupDevice(device string, from, to time.Time, expectedBuckets int) error {
	exposes, err := s.rawExposeNames(device)
	if err != nil {
		return err
	}
	if len(exposes) == 0 {
		return nil
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	byExpose, err := s.aggregateDeviceRaw(device, exposes, from, to)
	if err != nil {
		return err
	}
	entries := make([]storage.BatchEntry, 0, len(exposes)*expectedBuckets)
	for _, expose := range exposes {
		minutes := byExpose[expose]
		if err := appendRollupEntries(device, expose, minutes, &entries); err != nil {
			return err
		}
	}
	if len(entries) == 0 {
		return nil
	}
	return s.kvdb.WriteBatch(entries)
}

// appendRollupEntries appends one expose's non-empty minute rows. Empty buckets are
// absent, so gaps stay gaps; foldHour owns the 1-hour row.
func appendRollupEntries(device, expose string, minutes map[time.Time]domain.RollupValue, entries *[]storage.BatchEntry) error {
	starts := make([]time.Time, 0, len(minutes))
	for start := range minutes {
		starts = append(starts, start)
	}
	sort.Slice(starts, func(i, j int) bool { return starts[i].Before(starts[j]) })
	for _, start := range starts {
		value := minutes[start]
		encoded, err := domain.EncodeRollupValue(domain.RollupResolutionMinute, value)
		if err != nil {
			return err
		}
		*entries = append(*entries, storage.BatchEntry{
			Bucket: device, SubBucket: rollupBucketName(expose, domain.RollupResolutionMinute),
			Key: encodeTimestamp(start), Value: encoded,
		})
	}
	return nil
}

// aggregateDeviceRaw folds raw numeric values in [from,to) into minute buckets for all
// exposures in one read transaction. Binary, enum and corrupt values are skipped; they
// are not numeric measurements.
func (s *MetricsRepo) aggregateDeviceRaw(device string, exposes []string, from, to time.Time) (map[string]map[time.Time]domain.RollupValue, error) {
	buckets := make(map[string]map[time.Time]domain.RollupValue, len(exposes))
	err := s.kvdb.ViewNestedRanges(device, exposes, encodeTimestamp(from), encodeTimestamp(to.Add(-time.Nanosecond)),
		func(expose string, key, value []byte) error {
			timestamp, err := decodeTimestamp(key)
			if err != nil {
				return nil
			}
			decoded, err := domain.DecodeMetricValue("numeric", value)
			if err != nil {
				return nil
			}
			sample, ok := decoded.(float64)
			if !ok {
				return nil
			}
			start := domain.RollupBucketStart(timestamp, domain.RollupResolutionMinute)
			byStart := buckets[expose]
			if byStart == nil {
				byStart = make(map[time.Time]domain.RollupValue)
				buckets[expose] = byStart
			}
			bucket := byStart[start]
			bucket.AddSample(sample)
			byStart[start] = bucket
			return nil
		})
	if errors.Is(err, berrors.ErrBucketNotFound) {
		return buckets, nil
	}
	return buckets, err
}

// foldHour merges the minute buckets of a completed hour into one hour row. All exposed
// minute buckets are read in one snapshot per device.
func (s *MetricsRepo) foldHour(start, end time.Time) error {
	devices, err := s.metricDeviceIDs()
	if err != nil {
		return err
	}
	for _, device := range devices {
		select {
		case <-s.stopRollup:
			return context.Canceled
		default:
		}
		exposes, err := s.rawExposeNames(device)
		if err != nil {
			return err
		}
		if len(exposes) == 0 {
			continue
		}
		s.writeMu.Lock()
		bucketNames := make([]string, 0, len(exposes))
		bucketExposes := make(map[string]string, len(exposes))
		for _, expose := range exposes {
			name := rollupBucketName(expose, domain.RollupResolutionMinute)
			bucketNames = append(bucketNames, name)
			bucketExposes[name] = expose
		}
		hours := make(map[string]domain.RollupValue, len(exposes))
		err = s.kvdb.ViewNestedRanges(device, bucketNames,
			encodeTimestamp(start), encodeTimestamp(end.Add(-time.Nanosecond)),
			func(bucket string, _ []byte, value []byte) error {
				expose, ok := bucketExposes[bucket]
				if !ok {
					return nil
				}
				decoded, err := domain.DecodeRollupValue(domain.RollupResolutionMinute, value)
				if err != nil {
					return nil
				}
				hour := hours[expose]
				hour.Merge(decoded)
				hours[expose] = hour
				return nil
			})
		if err != nil {
			s.writeMu.Unlock()
			return err
		}
		entries := make([]storage.BatchEntry, 0, len(exposes))
		for expose, hour := range hours {
			if hour.Count == 0 {
				continue
			}
			encoded, err := domain.EncodeRollupValue(domain.RollupResolutionHour, hour)
			if err != nil {
				s.writeMu.Unlock()
				return err
			}
			entries = append(entries, storage.BatchEntry{
				Bucket: device, SubBucket: rollupBucketName(expose, domain.RollupResolutionHour),
				Key: encodeTimestamp(domain.RollupBucketStart(start, domain.RollupResolutionHour)), Value: encoded,
			})
		}
		if len(entries) > 0 {
			if err := s.kvdb.WriteBatch(entries); err != nil {
				s.writeMu.Unlock()
				return err
			}
		}
		s.writeMu.Unlock()
	}
	return nil
}

// metricDeviceIDs lists root device buckets. Rollup metadata is a root value, so it is
// not returned by the storage primitive.
func (s *MetricsRepo) metricDeviceIDs() ([]string, error) {
	var devices []string
	if err := s.kvdb.ViewBucketNames(func(name string) error {
		devices = append(devices, name)
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Strings(devices)
	return devices, nil
}

// rawExposeNames lists nested expose buckets, skipping the rollup layer.
func (s *MetricsRepo) rawExposeNames(device string) ([]string, error) {
	var exposes []string
	if err := s.kvdb.ViewNestedBucketNames(device, func(name string) error {
		if !isRollupBucket(name) {
			exposes = append(exposes, name)
		}
		return nil
	}); err != nil {
		return nil, err
	}
	sort.Strings(exposes)
	return exposes, nil
}

// oldestRawStart returns the earliest readable v2 raw timestamp. A database without v2
// data returns the zero time so the caller can start at the current minute.
func (s *MetricsRepo) oldestRawStart() (time.Time, error) {
	var oldest time.Time
	devices, err := s.metricDeviceIDs()
	if err != nil {
		return time.Time{}, err
	}
	for _, device := range devices {
		select {
		case <-s.stopRollup:
			return time.Time{}, context.Canceled
		default:
		}
		err := s.kvdb.ViewNestedFirstKeys(device, func(name string, key []byte) error {
			if isRollupBucket(name) || len(key) == 0 {
				return nil
			}
			timestamp, err := decodeTimestamp(key)
			if err != nil {
				return nil
			}
			if oldest.IsZero() || timestamp.Before(oldest) {
				oldest = timestamp
			}
			return nil
		})
		if err != nil {
			return time.Time{}, err
		}
	}
	return oldest, nil
}
