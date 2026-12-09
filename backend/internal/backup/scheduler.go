package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"node-herder/utils"
)

// ScheduledBackupInterval is the fixed cadence between scheduled backups
// (spec 103 Q2): every 24 hours from enable/start and from each run, rather
// than a wall-clock daily time.
const ScheduledBackupInterval = 24 * time.Hour

// BackupsDirName is the directory under DATA_DIR holding scheduled archives
// and staged restores. It lives on the existing data mount, so no new volume
// is needed; backup sources enumerate database files explicitly, so these
// archives are never recursively included in a backup.
const BackupsDirName = "backups"

// StagedRestoreName is the staged restore archive applied at the next boot.
const StagedRestoreName = "staged-restore.tar.gz"

// StagedRestoreFailedPrefix marks quarantined staged archives that failed to
// apply at boot; a UTC timestamp is appended.
const StagedRestoreFailedPrefix = "staged-restore.failed-"

// ScheduledArchivePrefix is the filename pattern scheduled archives must match
// to count for retention. Only these files are ever pruned.
const ScheduledArchivePrefix = "nodeherder-backup-"

// BackupsDir returns the backups directory under dataDir.
func BackupsDir(dataDir string) string {
	return filepath.Join(dataDir, BackupsDirName)
}

// SweepBackupsDir removes crash-leftover upload/scheduled temp files from the
// backups directory. It runs at hub startup, before the scheduler or upload
// handlers can create new ones, so any match is necessarily orphaned. A
// missing directory is not an error.
func SweepBackupsDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	var errs []error
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || (!strings.HasPrefix(name, ".upload-") && !strings.HasPrefix(name, ".scheduled-")) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !os.IsNotExist(err) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// StagedRestorePath returns where a staged restore archive waits for the next boot.
func StagedRestorePath(dataDir string) string {
	return filepath.Join(BackupsDir(dataDir), StagedRestoreName)
}

// ScheduleConfig is the scheduler's view of the scheduled-backup setting. It
// mirrors settings.BackupConfig without coupling this package to the settings
// model; the hub wiring converts between the two.
type ScheduleConfig struct {
	Enabled        bool
	RetentionCount int
}

// SchedulerState is a point-in-time view of the scheduler for status surfaces.
// Times are UTC instants; LastError is empty after a successful run.
type SchedulerState struct {
	Enabled        bool
	RetentionCount int
	Running        bool
	LastRunAt      *time.Time
	NextRunAt      *time.Time
	LastError      string
	ScheduledCount int
}

// Scheduler runs live backups on a fixed interval using the shared single-flight
// Service, so a scheduled run and a manual download can never overlap. All
// timing goes through the injected utils.Clock. The zero value is not usable.
type Scheduler struct {
	service *Service
	dir     string
	clock   utils.Clock

	mu       sync.Mutex
	config   ScheduleConfig
	timer    utils.Timer
	stopped  bool
	running  bool
	lastRun  *time.Time
	nextRun  *time.Time
	lastErr  string
	wg       sync.WaitGroup
	interval time.Duration
}

// NewScheduler builds a scheduler writing into dir (created on first run).
// A nil clock uses the real clock.
func NewScheduler(service *Service, dir string, clock utils.Clock) *Scheduler {
	if clock == nil {
		clock = utils.NewRealClock()
	}
	return &Scheduler{
		service:  service,
		dir:      dir,
		clock:    clock,
		interval: ScheduledBackupInterval,
	}
}

// Start applies the initial configuration and arms the first timer when
// scheduled backups are enabled. It does not run a backup immediately.
func (s *Scheduler) Start(config ScheduleConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stopped = false
	s.config = config
	if config.Enabled {
		s.armLocked()
	}
}

// Apply updates the schedule configuration after a settings save. Disabling
// cancels the pending run; enabling from disabled arms a fresh interval;
// changing only the retention count keeps the current schedule. During an
// in-flight run only the stored config changes: the run's completion re-arms
// from the latest config, so no second timer is ever armed mid-run.
func (s *Scheduler) Apply(config ScheduleConfig) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return
	}
	wasEnabled := s.config.Enabled
	s.config = config
	if s.running {
		return
	}
	if !config.Enabled {
		s.disarmLocked()
		return
	}
	if !wasEnabled || s.timer == nil {
		s.armLocked()
	}
}

// Stop cancels any pending timer and waits for an in-flight run to finish or
// ctx to expire. It is called during hub shutdown after HTTP has drained.
func (s *Scheduler) Stop(ctx context.Context) error {
	s.mu.Lock()
	s.stopped = true
	s.disarmLocked()
	s.mu.Unlock()

	done := make(chan struct{})
	go func() {
		s.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// State returns the current schedule state, including a live count of
// scheduled archives matching the retention pattern. The directory scan runs
// after unlocking so filesystem latency never blocks Apply/Stop.
func (s *Scheduler) State() SchedulerState {
	s.mu.Lock()
	state := SchedulerState{
		Enabled:        s.config.Enabled,
		RetentionCount: s.config.RetentionCount,
		Running:        s.running,
		LastRunAt:      cloneTime(s.lastRun),
		NextRunAt:      cloneTime(s.nextRun),
		LastError:      s.lastErr,
	}
	s.mu.Unlock()

	if archives, err := listScheduledArchives(s.dir); err == nil {
		state.ScheduledCount = len(archives)
	}
	return state
}

// armLocked schedules the next run one interval from now. Caller holds mu.
func (s *Scheduler) armLocked() {
	s.disarmLocked()
	next := s.clock.Now().Add(s.interval)
	s.nextRun = &next
	s.timer = s.clock.AfterFunc(s.interval, s.run)
}

// disarmLocked cancels the pending timer and clears the next-run time.
// Caller holds mu.
func (s *Scheduler) disarmLocked() {
	if s.timer != nil {
		s.timer.Stop()
		s.timer = nil
	}
	s.nextRun = nil
}

// run performs one scheduled backup and re-arms when still enabled. Busy
// (a download or compaction snapshot is open) is recorded as the last error
// and retried next interval rather than blocking hub operation. The WaitGroup
// Add happens under mu after the stopped check, so Stop's critical section
// strictly orders against it: Stop can never wait on a zero counter while a
// run proceeds, nor race a concurrent Add/Wait.
func (s *Scheduler) run() {
	s.mu.Lock()
	if s.stopped {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.running = true
	s.timer = nil
	s.nextRun = nil
	s.mu.Unlock()
	defer s.wg.Done()

	err := s.writeScheduled()

	s.mu.Lock()
	defer s.mu.Unlock()
	s.running = false
	now := s.clock.Now()
	s.lastRun = &now
	if err != nil {
		// The full error (with paths) stays in the hub log; the status surface
		// only ever carries a bounded, path-free category (spec 103 FR-08).
		utils.LogErrorf("scheduled backup failed: %v", err)
		if errors.Is(err, ErrBusy) {
			s.lastErr = "A backup is already running."
		} else {
			s.lastErr = "Scheduled backup failed; see the hub log."
		}
	} else {
		s.lastErr = ""
	}
	if s.config.Enabled && !s.stopped {
		s.armLocked()
	}
}

// writeScheduled streams one live archive into the backups directory
// atomically (temp file, sync, rename, directory sync), then prunes to the
// configured retention count.
func (s *Scheduler) writeScheduled() error {
	archive, err := s.service.Prepare()
	if err != nil {
		return err
	}
	defer archive.Close()

	if err := os.MkdirAll(s.dir, 0o750); err != nil {
		return fmt.Errorf("create backups directory: %w", err)
	}
	tmp, err := os.CreateTemp(s.dir, ".scheduled-*")
	if err != nil {
		return fmt.Errorf("create scheduled archive temp file: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()

	if err := archive.StreamTo(tmp); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("write scheduled archive: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return fmt.Errorf("sync scheduled archive: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close scheduled archive: %w", err)
	}

	if _, err := s.publishArchive(tmpPath); err != nil {
		return err
	}
	// The archive is linked under its final name; drop the temp name now so a
	// crash cannot leave a stray .scheduled-* alias of the published file.
	_ = os.Remove(tmpPath)
	if err := syncDirectory(s.dir); err != nil {
		// Published archives are readable without the directory sync; warn and
		// continue like the prune below rather than misreporting the run.
		utils.LogWarnf("sync backups directory after publish failed: %v", err)
	}

	s.mu.Lock()
	retention := s.config.RetentionCount
	s.mu.Unlock()
	// The archive is published; a prune failure must not misreport the run as
	// failed. It is logged and retried after the next successful run.
	if err := pruneScheduledArchives(s.dir, retention); err != nil {
		utils.LogWarnf("prune scheduled archives failed: %v", err)
	}
	return nil
}

// publishArchive atomically publishes the temp archive under its final
// scheduled filename (spec 103 AC-04). It uses a hard link rather than rename:
// link is atomic within the directory and fails when the target exists, so no
// scheduled archive is ever overwritten. Collisions get -2, -3, ... suffixes,
// bounded at 100 attempts.
func (s *Scheduler) publishArchive(tmpPath string) (string, error) {
	version := archiveFilenameVersion(s.service.Version())
	stamp := s.clock.Now().UTC().Format("20060102T150405Z")
	for n := 1; n <= 100; n++ {
		name := fmt.Sprintf("%s%s-%s.tar.gz", ScheduledArchivePrefix, version, stamp)
		if n > 1 {
			name = fmt.Sprintf("%s%s-%s-%d.tar.gz", ScheduledArchivePrefix, version, stamp, n)
		}
		candidate := filepath.Join(s.dir, name)
		err := os.Link(tmpPath, candidate)
		if err == nil {
			return candidate, nil
		}
		if errors.Is(err, os.ErrExist) {
			continue
		}
		return "", fmt.Errorf("publish scheduled archive: %w", err)
	}
	return "", fmt.Errorf("publish scheduled archive: too many filename collisions")
}

// archiveFilenameVersion keeps the version segment free of path separators and
// other unsafe characters, matching the download handler's filename policy.
func archiveFilenameVersion(version string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		default:
			return '_'
		}
	}, version)
}

// listScheduledArchives returns regular files in dir matching the scheduled
// archive pattern, newest first (modification time, then name).
func listScheduledArchives(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, err
	}
	type candidate struct {
		path    string
		modTime time.Time
	}
	var found []candidate
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || !strings.HasPrefix(name, ScheduledArchivePrefix) || !strings.HasSuffix(name, ".tar.gz") {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		found = append(found, candidate{path: filepath.Join(dir, name), modTime: info.ModTime()})
	}
	sort.Slice(found, func(i, j int) bool {
		if found[i].modTime.Equal(found[j].modTime) {
			return found[i].path > found[j].path
		}
		return found[i].modTime.After(found[j].modTime)
	})
	paths := make([]string, len(found))
	for i, item := range found {
		paths[i] = item.path
	}
	return paths, nil
}

// pruneScheduledArchives deletes all but the newest keep archives matching the
// scheduled pattern. Other files are never touched.
func pruneScheduledArchives(dir string, keep int) error {
	if keep < 0 {
		keep = 0
	}
	archives, err := listScheduledArchives(dir)
	if err != nil {
		return fmt.Errorf("list scheduled archives for prune: %w", err)
	}
	if keep >= len(archives) {
		return nil
	}
	for _, path := range archives[keep:] {
		if err := os.Remove(path); err != nil {
			return fmt.Errorf("prune scheduled archive %s: %w", filepath.Base(path), err)
		}
	}
	return nil
}

func cloneTime(value *time.Time) *time.Time {
	if value == nil {
		return nil
	}
	copied := *value
	return &copied
}
