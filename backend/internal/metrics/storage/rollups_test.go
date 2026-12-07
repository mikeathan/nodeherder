package storage_test

import (
	"context"
	"math"
	"node-herder/internal/metrics/domain"
	metricsstorage "node-herder/internal/metrics/storage"
	"node-herder/mocks"
	utilsstorage "node-herder/utils/storage"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func newRollupRepo(t *testing.T) (*metricsstorage.MetricsRepo, *mocks.MockClock, utilsstorage.KeyValueDatabase) {
	t.Helper()
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "metrics.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		_ = kvdb.Close()
		t.Fatal(err)
	}
	repo, ok := repoIface.(*metricsstorage.MetricsRepo)
	if !ok {
		t.Fatal("expected MetricsRepo implementation")
	}
	return repo, clock, kvdb
}

func storeRollupSample(t *testing.T, repo *metricsstorage.MetricsRepo, clock *mocks.MockClock, at time.Time, value any) {
	t.Helper()
	clock.SetMockTime(at)
	if err := repo.Store("dev", map[string]any{"temperature": value}); err != nil {
		t.Fatal(err)
	}
}

func queryRollupPoints(t *testing.T, repo *metricsstorage.MetricsRepo, from, to time.Time, resolution string) []domain.HistoryPoint {
	t.Helper()
	collector := &domain.RollupResult{Name: "temperature", Type: "numeric", Resolution: resolution, Limit: 100}
	err := repo.QueryRollups("dev", from, to, resolution, map[string]domain.ExposeResult{"temperature": collector})
	if err != nil {
		t.Fatal(err)
	}
	return collector.Data
}

func TestRollupsGenerateMinuteBucketsAndGaps(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	storeRollupSample(t, repo, clock, base.Add(40*time.Second), float64(20))
	storeRollupSample(t, repo, clock, base.Add(70*time.Second), float64(30))
	clock.SetMockTime(base.Add(5 * time.Minute))

	if _, ok := repo.RollupThrough(); ok {
		t.Fatal("rollups reported available before generation")
	}
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	through, ok := repo.RollupThrough()
	if !ok || !through.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("watermark = %v, %v", through, ok)
	}
	points := queryRollupPoints(t, repo, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 2 {
		t.Fatalf("expected two non-empty minute buckets, got %+v", points)
	}
	first := points[0]
	if first.Value != float32(15) || first.Min == nil || *first.Min != 10 || first.Max == nil || *first.Max != 20 || first.Count != 2 {
		t.Fatalf("unexpected first bucket: %+v", first)
	}
	second := points[1]
	if second.Value != float32(30) || second.Count != 1 {
		t.Fatalf("unexpected second bucket: %+v", second)
	}
}

func TestRollupsFoldHoursAndRemainIdempotent(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	for _, sample := range []struct {
		offset time.Duration
		value  float64
	}{{10 * time.Second, 10}, {40 * time.Second, 20}, {70 * time.Second, 30}, {50 * time.Minute, 40}} {
		storeRollupSample(t, repo, clock, base.Add(sample.offset), sample.value)
	}
	clock.SetMockTime(base.Add(2 * time.Hour))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	points := queryRollupPoints(t, repo, base, base.Add(2*time.Hour), domain.RollupResolutionHour)
	if len(points) != 1 {
		t.Fatalf("expected one hour bucket, got %+v", points)
	}
	if points[0].Count != 4 || points[0].Value != float32(25) {
		t.Fatalf("unexpected hour bucket: %+v", points[0])
	}
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	again := queryRollupPoints(t, repo, base, base.Add(2*time.Hour), domain.RollupResolutionHour)
	if len(again) != 1 || again[0].Count != 4 {
		t.Fatalf("regeneration changed the bucket: %+v", again)
	}
}

func TestRollupsPruneWithRawRetentionWithoutInflatingCount(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	storeRollupSample(t, repo, clock, base.Add(40*time.Second), float64(20))
	storeRollupSample(t, repo, clock, base.Add(70*time.Second), float64(30))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteBefore(base.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	maintenance := repo.Maintenance()
	if maintenance.PrunedReadings != 2 {
		t.Fatalf("pruned readings = %d, want 2 raw readings", maintenance.PrunedReadings)
	}
	points := queryRollupPoints(t, repo, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 1 || points[0].Timestamp != base.Add(time.Minute).UnixMilli() {
		t.Fatalf("prune left unexpected buckets: %+v", points)
	}
}

func TestRollupQueriesSkipCorruptRowsAndNonNumericCollectors(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := kvdb.WriteBatch([]utilsstorage.BatchEntry{{
		Bucket: "dev", SubBucket: "\x00r1m\x00temperature", Key: encodeTimestampForTest(base.Add(time.Minute)), Value: []byte("corrupt"),
	}}); err != nil {
		t.Fatal(err)
	}
	points := queryRollupPoints(t, repo, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 1 {
		t.Fatalf("corrupt row was not skipped: %+v", points)
	}
	collector, err := domain.NewExposeResult("presence", "binary", domain.AggNone, base, base.Add(5*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.QueryRollups("dev", base, base.Add(5*time.Minute), domain.RollupResolutionMinute,
		map[string]domain.ExposeResult{"presence": collector}); err != nil {
		t.Fatal(err)
	}
	if size := collector.Size(); size != 0 {
		t.Fatalf("binary collector received %d rollup points", size)
	}
}

func TestRollupWorkerStartsAndStopsWithRepository(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "worker.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
	clock.SetMockTime(time.Now().UTC())
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0, metricsstorage.WithRollupInterval(5*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	deadline := time.Now().Add(2 * time.Second)
	for {
		if through, ok := repo.RollupThrough(); ok && through.Equal(base.Add(5*time.Minute)) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rollup worker did not advance the watermark")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	_ = kvdb
}

func BenchmarkQueryRollups(b *testing.B) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "bench.db"), "metrics")
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	entries := make([]utilsstorage.BatchEntry, 0, 744)
	value, err := domain.EncodeRollupValue(domain.RollupResolutionHour, domain.RollupValue{Count: 60, Sum: 600, Min: 5, Max: 15, Last: 10})
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 744; i++ {
		entries = append(entries, utilsstorage.BatchEntry{
			Bucket: "dev", SubBucket: "\x00r1h\x00temperature",
			Key: encodeTimestampForTest(base.Add(time.Duration(i) * time.Hour)), Value: value,
		})
	}
	if err := kvdb.WriteBatch(entries); err != nil {
		b.Fatal(err)
	}
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, mocks.NewMockClock(nil), 0)
	if err != nil {
		b.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	from, to := base, base.Add(31*24*time.Hour)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		collector := &domain.RollupResult{Name: "temperature", Type: "numeric", Resolution: domain.RollupResolutionHour, Limit: 10001}
		if err := repo.QueryRollups("dev", from, to, domain.RollupResolutionHour, map[string]domain.ExposeResult{"temperature": collector}); err != nil {
			b.Fatal(err)
		}
		if len(collector.Data) != 744 {
			b.Fatalf("points = %d", len(collector.Data))
		}
	}
}

func BenchmarkQueryRawHistory30Days(b *testing.B) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(b.TempDir(), "raw-bench.db"), "metrics")
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 1, 0, 0, 0, 0, time.UTC)
	value, err := domain.EncodeMetricValue(float64(10))
	if err != nil {
		b.Fatal(err)
	}
	entries := make([]utilsstorage.BatchEntry, 0, 31*24*60)
	for i := 0; i < 31*24*60; i++ {
		entries = append(entries, utilsstorage.BatchEntry{
			Bucket: "dev", SubBucket: "temperature",
			Key: encodeTimestampForTest(base.Add(time.Duration(i) * time.Minute)), Value: value,
		})
	}
	if err := kvdb.WriteBatch(entries); err != nil {
		b.Fatal(err)
	}
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, mocks.NewMockClock(nil), 0)
	if err != nil {
		b.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	from, to := base, base.Add(31*24*time.Hour)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		collector := &domain.HistoryResult{Name: "temperature", Type: "numeric", Limit: 10001}
		if _, err := repo.QueryDevice("dev", from, to, nil, map[string]domain.ExposeResult{"temperature": collector}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestPruneRetainsRollupBucketOverlappingCutoff(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	storeRollupSample(t, repo, clock, base.Add(40*time.Second), float64(20))
	clock.SetMockTime(base.Add(2 * time.Hour))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := repo.Prune(2*time.Hour - 30*time.Second); err != nil {
		t.Fatal(err)
	}
	// The 10:00 minute bucket still contains the retained 10:00:40 sample and must survive.
	points := queryRollupPoints(t, repo, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 1 || points[0].Timestamp != base.UnixMilli() {
		t.Fatalf("boundary minute bucket was lost: %+v", points)
	}
	hourPoints := queryRollupPoints(t, repo, base, base.Add(2*time.Hour), domain.RollupResolutionHour)
	if len(hourPoints) != 1 {
		t.Fatalf("boundary hour bucket was lost: %+v", hourPoints)
	}
}

func TestRollupsIgnoreNonFiniteRawSamples(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), math.NaN())
	storeRollupSample(t, repo, clock, base.Add(20*time.Second), math.Inf(1))
	storeRollupSample(t, repo, clock, base.Add(30*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatalf("non-finite sample blocked rollups: %v", err)
	}
	through, ok := repo.RollupThrough()
	if !ok || !through.Equal(base.Add(5*time.Minute)) {
		t.Fatalf("watermark did not advance: %v %v", through, ok)
	}
	points := queryRollupPoints(t, repo, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 1 || points[0].Count != 1 {
		t.Fatalf("non-finite samples were aggregated: %+v", points)
	}
}

func TestRollupWatermarkSurvivesRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "restart.db")
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return time.Now().UTC() })
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	through, _ := repo.RollupThrough()
	if state := repo.Maintenance().RollupState; state != domain.RollupStateReady {
		t.Fatalf("rollup state = %q, want ready", state)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	reopened, err := utilsstorage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	repoIface, err = metricsstorage.NewMetricsRepoFromDatabase(reopened, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	restarted := repoIface.(*metricsstorage.MetricsRepo)
	maintenance := restarted.Maintenance()
	if !maintenance.RollupThrough.Equal(through) {
		t.Fatalf("maintenance through = %v, want %v", maintenance.RollupThrough, through)
	}
	if from, ok := restarted.RollupFrom(); !ok || !from.Equal(base) {
		t.Fatalf("coverage after restart = %v, %v", from, ok)
	}
	points := queryRollupPoints(t, restarted, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 1 {
		t.Fatalf("rollups not readable after restart: %+v", points)
	}
}

func TestRollupSnapshotRestoresRollups(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	snapshot, err := repo.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "restored.db")
	file, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := snapshot.WriteTo(file); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if err := kvdb.Close(); err != nil {
		t.Fatal(err)
	}

	restoredKV, err := utilsstorage.NewBoltKeyValueDatabase(archive, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restoredKV.Close() }()
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(restoredKV, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	restored := repoIface.(*metricsstorage.MetricsRepo)
	points := queryRollupPoints(t, restored, base, base.Add(5*time.Minute), domain.RollupResolutionMinute)
	if len(points) != 1 || points[0].Count != 1 {
		t.Fatalf("restored rollups = %+v", points)
	}
}

func TestRollupWriteFailureDoesNotAdvanceWatermark(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "write-fail.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	value, err := domain.EncodeMetricValue(float64(10))
	if err != nil {
		t.Fatal(err)
	}
	if err := kvdb.WriteBatch([]utilsstorage.BatchEntry{{
		Bucket: "dev", SubBucket: "temperature", Key: encodeTimestampForTest(base.Add(10 * time.Second)), Value: value,
	}}); err != nil {
		t.Fatal(err)
	}
	clock := mocks.NewMockClock(func() time.Time { return base.Add(5 * time.Minute) })
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(failingBatchDatabase{KeyValueDatabase: kvdb}, clock, 0)
	if err != nil {
		t.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	if err := repo.GenerateRollups(context.Background()); err == nil {
		t.Fatal("write failure was hidden")
	}
	through, ok := repo.RollupThrough()
	if !ok || !through.Equal(base) {
		t.Fatalf("watermark advanced after failure: %v %v", through, ok)
	}
}

func TestRollupStateStaysReadyForRoutineCatchUp(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := repo.Maintenance().RollupState; state != domain.RollupStateReady {
		t.Fatalf("state = %q, want ready", state)
	}
	clock.SetMockTime(base.Add(6 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if state := repo.Maintenance().RollupState; state != domain.RollupStateReady {
		t.Fatalf("routine catch-up changed state to %q", state)
	}
}

func TestRollupBackwardClockOnlyRewinds(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	clock.SetMockTime(base.Add(5 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	clock.SetMockTime(base.Add(3 * time.Minute))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	through, ok := repo.RollupThrough()
	if !ok || !through.Equal(base.Add(3*time.Minute)) {
		t.Fatalf("backward clock watermark = %v, want rewind", through)
	}
}

func TestExplicitPurgeRemovesBoundaryAggregates(t *testing.T) {
	repo, clock, kvdb := newRollupRepo(t)
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	storeRollupSample(t, repo, clock, base.Add(10*time.Second), float64(10))
	storeRollupSample(t, repo, clock, base.Add(40*time.Second), float64(20))
	clock.SetMockTime(base.Add(2 * time.Hour))
	if err := repo.GenerateRollups(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := repo.DeleteBefore(base.Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if points := queryRollupPoints(t, repo, base, base.Add(5*time.Minute), domain.RollupResolutionMinute); len(points) != 0 {
		t.Fatalf("explicit purge left boundary aggregates: %+v", points)
	}
	if from, ok := repo.RollupFrom(); !ok || !from.Equal(base.Add(time.Minute)) {
		t.Fatalf("purge coverage = %v, %v", from, ok)
	}
}

func TestQueryRollupsStopsAtCollectorLimit(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "limit.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	base := time.Date(2024, time.January, 2, 10, 0, 0, 0, time.UTC)
	value, err := domain.EncodeRollupValue(domain.RollupResolutionMinute, domain.RollupValue{Count: 1, Sum: 10, Min: 10, Max: 10, Last: 10})
	if err != nil {
		t.Fatal(err)
	}
	entries := make([]utilsstorage.BatchEntry, 0, 20)
	for i := 0; i < 20; i++ {
		entries = append(entries, utilsstorage.BatchEntry{
			Bucket: "dev", SubBucket: "\x00r1m\x00temperature",
			Key: encodeTimestampForTest(base.Add(time.Duration(i) * time.Minute)), Value: value,
		})
	}
	if err := kvdb.WriteBatch(entries); err != nil {
		t.Fatal(err)
	}
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, mocks.NewMockClock(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	collector := &domain.RollupResult{Name: "temperature", Type: "numeric", Resolution: domain.RollupResolutionMinute, Limit: 5}
	if err := repo.QueryRollups("dev", base, base.Add(30*time.Minute), domain.RollupResolutionMinute,
		map[string]domain.ExposeResult{"temperature": collector}); err != nil {
		t.Fatal(err)
	}
	if len(collector.Data) != 5 || !collector.Partial {
		t.Fatalf("limit stop = %d points, partial %v", len(collector.Data), collector.Partial)
	}
}

func TestRollupsRefuseUnknownFormat(t *testing.T) {
	kvdb, err := utilsstorage.NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "future.db"), "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = kvdb.Close() }()
	if err := kvdb.Set([]byte("metrics_rollups_format"), []byte("2")); err != nil {
		t.Fatal(err)
	}
	repoIface, err := metricsstorage.NewMetricsRepoFromDatabase(kvdb, mocks.NewMockClock(nil), 0)
	if err != nil {
		t.Fatal(err)
	}
	repo := repoIface.(*metricsstorage.MetricsRepo)
	if err := repo.GenerateRollups(context.Background()); err == nil {
		t.Fatal("unknown format was overwritten")
	}
	format, err := kvdb.Get([]byte("metrics_rollups_format"))
	if err != nil || string(format) != "2" {
		t.Fatalf("format marker = %q, %v", format, err)
	}
}
