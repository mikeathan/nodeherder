package backup

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"node-herder/utils"
)

// fakeClock is a deterministic utils.Clock for scheduler tests: Advance moves
// time and runs due timer callbacks synchronously, in registration order.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
}

type fakeTimer struct {
	clock   *fakeClock
	at      time.Time
	f       func()
	stopped bool
	fired   bool
}

func (t *fakeTimer) Stop() bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	if t.stopped || t.fired {
		return false
	}
	t.stopped = true
	return true
}

func (t *fakeTimer) Reset(d time.Duration) bool {
	t.clock.mu.Lock()
	defer t.clock.mu.Unlock()
	t.at = t.clock.now.Add(d)
	t.stopped = false
	t.fired = false
	return true
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) utils.Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	timer := &fakeTimer{clock: c, at: c.now.Add(d), f: f}
	c.timers = append(c.timers, timer)
	return timer
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []*fakeTimer
	var remaining []*fakeTimer
	for _, timer := range c.timers {
		switch {
		case timer.stopped || timer.fired:
			// dropped
		case !timer.at.After(c.now):
			timer.fired = true
			due = append(due, timer)
		default:
			remaining = append(remaining, timer)
		}
	}
	c.timers = remaining
	c.mu.Unlock()
	for _, timer := range due {
		timer.f()
	}
}

func (c *fakeClock) Sleep(d time.Duration) { c.Advance(d) }

func (c *fakeClock) CompareWithNow(t time.Time, operator utils.EqualityOperator) bool {
	return utils.CompareTimeRange(c.Now(), t, operator)
}

func (c *fakeClock) IsInRange(from time.Time, to time.Time) bool {
	return utils.CompareTimeRange(c.Now(), from, utils.GreaterThanEqual) && utils.CompareTimeRange(c.Now(), to, utils.LessThanEqual)
}

func newTestScheduler(t *testing.T, retention int) (*Scheduler, *fakeClock, string) {
	t.Helper()
	_, snapshotter := createSourceDB(t)
	service := NewService("3.2.0", t.TempDir(), Source{Name: "settings.db", Snapshotter: snapshotter})
	start := time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC)
	clock := newFakeClock(start)
	dir := filepath.Join(t.TempDir(), "backups")
	scheduler := NewScheduler(service, dir, clock)
	scheduler.interval = time.Hour
	return scheduler, clock, dir
}

func countArchives(t *testing.T, dir string) []string {
	t.Helper()
	archives, err := listScheduledArchives(dir)
	if err != nil {
		t.Fatal(err)
	}
	return archives
}

func TestSchedulerPublishesAtomicallyAndPrunesToRetention(t *testing.T) {
	scheduler, clock, dir := newTestScheduler(t, 2)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	// Files outside the scheduled pattern must never be pruned.
	keep := filepath.Join(dir, "keep.txt")
	other := filepath.Join(dir, "operator-backup.tar.gz")
	for _, path := range []string{keep, other} {
		if err := os.WriteFile(path, []byte("keep"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	scheduler.Start(ScheduleConfig{Enabled: true, RetentionCount: 2})
	if state := scheduler.State(); state.NextRunAt == nil {
		t.Fatal("enabled scheduler should have a next run armed")
	}

	for i := 0; i < 3; i++ {
		clock.Advance(time.Hour)
	}

	archives := countArchives(t, dir)
	if len(archives) != 2 {
		t.Fatalf("scheduled archives = %d, want retention-pruned 2 (%v)", len(archives), archives)
	}
	for _, path := range []string{keep, other} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("unrelated file %s was pruned: %v", path, err)
		}
	}
	info, err := os.Stat(archives[0])
	if err != nil {
		t.Fatal(err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("scheduled archive mode = %o, want 0600", perm)
	}

	state := scheduler.State()
	if state.LastError != "" || state.LastRunAt == nil || state.NextRunAt == nil {
		t.Fatalf("state after successful runs = %+v, want last/next set and no error", state)
	}
	if state.ScheduledCount != 2 {
		t.Fatalf("ScheduledCount = %d, want 2", state.ScheduledCount)
	}
	if err := scheduler.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSchedulerDisabledAndApplyTransitions(t *testing.T) {
	scheduler, clock, dir := newTestScheduler(t, 7)
	scheduler.Start(ScheduleConfig{Enabled: false, RetentionCount: 7})
	clock.Advance(48 * time.Hour)
	if got := countArchives(t, dir); len(got) != 0 {
		t.Fatalf("disabled scheduler wrote archives: %v", got)
	}
	if state := scheduler.State(); state.NextRunAt != nil {
		t.Fatalf("disabled scheduler NextRunAt = %v, want nil", state.NextRunAt)
	}

	scheduler.Apply(ScheduleConfig{Enabled: true, RetentionCount: 7})
	if state := scheduler.State(); state.NextRunAt == nil {
		t.Fatal("Apply(enable) should arm the next run")
	}
	clock.Advance(time.Hour)
	if got := countArchives(t, dir); len(got) != 1 {
		t.Fatalf("after enable + interval archives = %v, want 1", got)
	}

	scheduler.Apply(ScheduleConfig{Enabled: false, RetentionCount: 7})
	if state := scheduler.State(); state.NextRunAt != nil {
		t.Fatalf("Apply(disable) NextRunAt = %v, want nil", state.NextRunAt)
	}
	clock.Advance(48 * time.Hour)
	if got := countArchives(t, dir); len(got) != 1 {
		t.Fatalf("disabled-again scheduler wrote more archives: %v", got)
	}
	if err := scheduler.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSchedulerBusyRunRecordsErrorAndRecovers(t *testing.T) {
	scheduler, clock, dir := newTestScheduler(t, 7)
	scheduler.Start(ScheduleConfig{Enabled: true, RetentionCount: 7})

	// Hold the shared single-flight service busy, like an open download.
	_, snapshotter := createSourceDB(t)
	_ = snapshotter
	held, err := scheduler.service.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	clock.Advance(time.Hour)
	state := scheduler.State()
	if !strings.Contains(state.LastError, "already running") {
		t.Fatalf("LastError = %q, want busy recorded", state.LastError)
	}
	if state.NextRunAt == nil {
		t.Fatal("failed run should reschedule the next interval")
	}
	if got := countArchives(t, dir); len(got) != 0 {
		t.Fatalf("busy run wrote archives: %v", got)
	}

	held.Close()
	clock.Advance(time.Hour)
	state = scheduler.State()
	if state.LastError != "" {
		t.Fatalf("LastError after recovery = %q, want cleared", state.LastError)
	}
	if got := countArchives(t, dir); len(got) != 1 {
		t.Fatalf("recovered run archives = %v, want 1", got)
	}
	if err := scheduler.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// LastError reaches the browser through the status endpoint, so it must never
// carry filesystem paths or wrapped OS errors (spec 103 FR-08, review M3).
func TestSchedulerLastErrorNeverContainsPaths(t *testing.T) {
	_, snapshotter := createSourceDB(t)
	service := NewService("3.2.0", t.TempDir(), Source{Name: "settings.db", Snapshotter: snapshotter})
	blocker := filepath.Join(t.TempDir(), "backups")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	clock := newFakeClock(time.Date(2026, 12, 9, 3, 0, 0, 0, time.UTC))
	scheduler := NewScheduler(service, blocker, clock)
	scheduler.interval = time.Hour
	scheduler.Start(ScheduleConfig{Enabled: true, RetentionCount: 7})

	clock.Advance(time.Hour)

	state := scheduler.State()
	if state.LastError != "Scheduled backup failed; see the hub log." {
		t.Fatalf("LastError = %q, want bounded generic message", state.LastError)
	}
	if strings.Contains(state.LastError, blocker) || strings.Contains(state.LastError, "mkdir") {
		t.Fatalf("LastError leaks internals: %q", state.LastError)
	}
	if err := scheduler.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestSweepBackupsDirRemovesOnlyTempLitter(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{".upload-111", ".scheduled-222", "staged-restore.tar.gz", "nodeherder-backup-x.tar.gz", "keep.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".upload-dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := SweepBackupsDir(dir); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{".upload-111", ".scheduled-222"} {
		if _, err := os.Stat(filepath.Join(dir, gone)); !os.IsNotExist(err) {
			t.Fatalf("litter %s should be swept, stat err = %v", gone, err)
		}
	}
	for _, kept := range []string{"staged-restore.tar.gz", "nodeherder-backup-x.tar.gz", "keep.txt", ".upload-dir"} {
		if _, err := os.Stat(filepath.Join(dir, kept)); err != nil {
			t.Fatalf("non-litter %s should survive sweep: %v", kept, err)
		}
	}
	if err := SweepBackupsDir(filepath.Join(dir, "missing")); err != nil {
		t.Fatalf("sweep of missing dir should be a no-op: %v", err)
	}
}

// Stop racing timer fires must never return while a run is still going, nor
// trip WaitGroup misuse (review M2). Real-clock hammer under -race.
func TestSchedulerStopDuringFires(t *testing.T) {
	for i := 0; i < 10; i++ {
		_, snapshotter := createSourceDB(t)
		service := NewService("3.2.0", t.TempDir(), Source{Name: "settings.db", Snapshotter: snapshotter})
		scheduler := NewScheduler(service, filepath.Join(t.TempDir(), "backups"), utils.NewRealClock())
		scheduler.interval = 2 * time.Millisecond
		scheduler.Start(ScheduleConfig{Enabled: true, RetentionCount: 7})
		time.Sleep(9 * time.Millisecond)
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		err := scheduler.Stop(ctx)
		cancel()
		if err != nil {
			t.Fatalf("iteration %d: Stop = %v", i, err)
		}
		if state := scheduler.State(); state.Running {
			t.Fatalf("iteration %d: run still in flight after Stop returned", i)
		}
	}
}
