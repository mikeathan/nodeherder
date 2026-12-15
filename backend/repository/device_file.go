package repository

import (
	"encoding/json"
	"errors"
	"fmt"
	"node-herder/models/devices"
	"node-herder/utils"
	"node-herder/utils/storage"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
)

// devicesBaseFilename is the bbolt file holding persisted device snapshots in DATA_DIR.
const devicesBaseFilename = "devices.db"

// devicesBucketName is the root bucket whose keys are store keys (device IDs)
// and whose values are marshaled Device snapshots.
const devicesBucketName = "devices"

// defaultDeviceFlushInterval is the coalescing window for snapshot writes. An
// unclean shutdown loses at most this window of updates, mirroring the metrics
// buffered writer's durability note (spec 094 PERF-02).
const defaultDeviceFlushInterval = time.Second

// FileDeviceRepo is a devices.Repository backed by bbolt device snapshots
// (spec 102, FEAT-04). The in-memory map is delegated to MemoryDeviceRepo;
// Store additionally schedules a coalesced write so disk I/O never runs on the
// per-device lane. Records load in the constructor with availability forced to
// unknown: restored values are last-known, never confirmed live state (NH-02).
// The zero value is not usable; construct via NewFileDeviceRepo or
// NewFileDeviceRepoFromFile.
type FileDeviceRepo struct {
	*MemoryDeviceRepo

	db            storage.KeyValueDatabase
	flushInterval time.Duration

	// mu guards pending and removed. A key is in at most one of the two maps:
	// storing clears a tombstone, removing drops any pending snapshot.
	mu      sync.Mutex
	pending map[string][]byte
	removed map[string]bool

	// flushMu serialises whole flushes (swap + write + requeue). Without it a
	// ticker flush and a Snapshot flush can interleave so a stale Set lands
	// after a tombstone Delete and resurrects a removed device (spec 102 AC-07).
	flushMu sync.Mutex

	// generations tracks the latest state version per device ID. Writers bump
	// it under mu; a flush captures it at swap time and skips any DB op whose
	// generation no longer matches, so a blocked older write/delete cannot
	// commit after a newer Store/Remove landed (unclean-shutdown crash window).
	generations map[string]uint64

	failures atomic.Int64

	stopCh    chan struct{}
	doneCh    chan struct{}
	closeOnce sync.Once
}

// FileDeviceRepoOption customises a FileDeviceRepo at construction.
type FileDeviceRepoOption func(*FileDeviceRepo)

// WithDeviceFlushInterval sets the coalescing window for snapshot writes. A
// non-positive interval disables the background flush loop (explicit
// FlushPending and Close still write), which tests use for determinism.
func WithDeviceFlushInterval(interval time.Duration) FileDeviceRepoOption {
	return func(r *FileDeviceRepo) { r.flushInterval = interval }
}

// NewFileDeviceRepo opens the production devices.db under DATA_DIR.
func NewFileDeviceRepo(options ...FileDeviceRepoOption) (*FileDeviceRepo, error) {
	return NewFileDeviceRepoFromFile(filepath.Join(utils.GetDataDir(), devicesBaseFilename), options...)
}

// NewFileDeviceRepoFromFile opens the devices database at filename, loads every
// persisted snapshot into memory (availability forced to unknown, corrupt
// records skipped and logged), and starts the coalesced flush loop. An
// unopenable database is an error so startup fails fast like the other stores.
func NewFileDeviceRepoFromFile(filename string, options ...FileDeviceRepoOption) (*FileDeviceRepo, error) {
	kvdb, err := storage.NewBoltKeyValueDatabase(filename, devicesBucketName)
	if err != nil {
		return nil, err
	}

	repo := &FileDeviceRepo{
		MemoryDeviceRepo: NewMemoryDeviceRepo().(*MemoryDeviceRepo),
		db:               kvdb,
		flushInterval:    defaultDeviceFlushInterval,
		pending:          map[string][]byte{},
		removed:          map[string]bool{},
		generations:      map[string]uint64{},
		stopCh:           make(chan struct{}),
		doneCh:           make(chan struct{}),
	}
	for _, option := range options {
		option(repo)
	}

	skipped := 0
	loadErr := kvdb.GetAll(func(key, value []byte) error {
		device := &devices.Device{}
		if err := json.Unmarshal(value, device); err != nil {
			skipped++
			return nil
		}
		// Semantically corrupt records (JSON null, an embedded id that does not
		// match its key, no exposes, nil exposes, or an expose whose embedded
		// name differs from its map key) are skipped like syntactically corrupt
		// ones rather than served as ghosts that would panic consumers
		// dereferencing expose data.
		if len(device.Exposes) == 0 || (device.Id != "" && device.Id != string(key)) {
			skipped++
			return nil
		}
		for name, expose := range device.Exposes {
			if expose == nil || expose.Name != name {
				skipped++
				return nil
			}
			// Entity.UnmarshalJSON already repairs null data for legitimately
			// nil-valued exposes; this guards any other decode path.
			if expose.Data == nil {
				expose.Data = devices.NewEntityData(nil, name)
			}
		}
		if device.Id == "" {
			device.Id = string(key)
		}
		device.SetAvailability(devices.UnknownAvailability)
		_, _ = repo.MemoryDeviceRepo.Store(string(key), device)
		return nil
	})
	if loadErr != nil {
		_ = kvdb.Close()
		return nil, fmt.Errorf("load persisted devices: %w", loadErr)
	}
	if skipped > 0 {
		utils.LogWarnf("skipped %d corrupt persisted device record(s) in %s", skipped, filename)
	}

	if repo.flushInterval > 0 {
		go repo.flushLoop()
	} else {
		close(repo.doneCh)
	}
	return repo, nil
}

// Store records the device in memory first, then schedules a coalesced
// snapshot write. Marshal or later flush failures are counted and logged, never
// returned: persistence must not fail the reporting lane (spec 102 AC-06).
func (r *FileDeviceRepo) Store(key string, device *devices.Device) (bool, error) {
	if device == nil {
		return false, fmt.Errorf("device is required")
	}
	isNew, err := r.MemoryDeviceRepo.Store(key, device)
	if err != nil {
		return isNew, err
	}
	buf, marshalErr := json.Marshal(device)
	if marshalErr != nil {
		r.failures.Add(1)
		utils.LogErrorf("marshal device %s for persistence failed: %v", key, marshalErr)
		return isNew, nil
	}
	r.mu.Lock()
	r.pending[key] = buf
	delete(r.removed, key)
	r.generations[key]++
	r.mu.Unlock()
	return isNew, nil
}

// Remove drops the device from memory and tombstones any pending snapshot so a
// coalesced write cannot resurrect it after restart (spec 102 AC-07).
func (r *FileDeviceRepo) Remove(key string) error {
	if err := r.MemoryDeviceRepo.Remove(key); err != nil {
		return err
	}
	r.mu.Lock()
	delete(r.pending, key)
	r.removed[key] = true
	r.generations[key]++
	r.mu.Unlock()
	return nil
}

// FlushPending writes every scheduled snapshot and tombstone now, one bbolt
// transaction per record (each record is atomic; across devices a crash may
// keep a mix of ages, which last-known semantics allow). Failed entries are
// requeued unless a newer snapshot superseded them, and the joined error is
// returned for callers that care (Close, Snapshot); the flush loop only counts.
func (r *FileDeviceRepo) FlushPending() error {
	r.flushMu.Lock()
	defer r.flushMu.Unlock()

	r.mu.Lock()
	pending := r.pending
	r.pending = map[string][]byte{}
	removed := r.removed
	r.removed = map[string]bool{}
	// Capture the generation of each captured operation. A writer that lands
	// after the swap bumps it, fencing this flush's DB operation.
	setGenerations := make(map[string]uint64, len(pending))
	for key := range pending {
		setGenerations[key] = r.generations[key]
	}
	deleteGenerations := make(map[string]uint64, len(removed))
	for key := range removed {
		deleteGenerations[key] = r.generations[key]
	}
	r.mu.Unlock()

	var errs []error
	for key, buf := range pending {
		// Hold mu across the re-check AND the bbolt write. Store/Remove also
		// take mu, so no newer state can land between validating the captured
		// snapshot and committing it: a Remove/re-add can never be overwritten
		// by an in-flight stale Set, even if the process crashes right after
		// (spec 102 AC-07). The KV has no callback into the repo, so locking
		// here cannot deadlock.
		r.mu.Lock()
		_, replaced := r.pending[key]
		removed := r.removed[key]
		staleGeneration := r.generations[key] != setGenerations[key]
		if removed || replaced || staleGeneration {
			// A newer state landed after the swap: skip this older write. If
			// no newer snapshot was queued (a generation-only bump such as a
			// re-add), keep ours so the latest value is not lost.
			if !removed && !replaced {
				if _, newer := r.pending[key]; !newer {
					r.pending[key] = buf
				}
			}
			r.mu.Unlock()
			continue
		}
		err := r.db.Set([]byte(key), buf)
		if err != nil {
			r.failures.Add(1)
			errs = append(errs, fmt.Errorf("persist device %s: %w", key, err))
			if _, newer := r.pending[key]; !newer && !r.removed[key] {
				r.pending[key] = buf
			}
		}
		r.mu.Unlock()
	}
	for key := range removed {
		// Same critical section for tombstones: a re-added device's pending
		// snapshot lands under mu before an older DeleteKey can commit.
		r.mu.Lock()
		_, reAdded := r.pending[key]
		staleGeneration := r.generations[key] != deleteGenerations[key]
		if reAdded || staleGeneration {
			if !reAdded && !r.removed[key] {
				r.removed[key] = true
			}
			r.mu.Unlock()
			continue
		}
		if err := r.db.DeleteKey([]byte(key)); err != nil {
			r.failures.Add(1)
			errs = append(errs, fmt.Errorf("delete persisted device %s: %w", key, err))
			if _, superseded := r.pending[key]; !superseded {
				r.removed[key] = true
			}
		}
		r.mu.Unlock()
	}
	return errors.Join(errs...)
}

// FlushFailures returns the running count of failed snapshot writes (marshal
// and flush). It is the observability surface for persistence health; the
// latest snapshot per device retries at the next flush.
func (r *FileDeviceRepo) FlushFailures() int64 {
	return r.failures.Load()
}

// Snapshot flushes scheduled writes, then opens a consistent read view of the
// devices database for backup. The flush is best-effort: a failure leaves the
// snapshot at most one coalescing window stale, which last-known state allows.
func (r *FileDeviceRepo) Snapshot() (storage.Snapshot, error) {
	if err := r.FlushPending(); err != nil {
		utils.LogWarnf("flush before device snapshot failed: %v", err)
	}
	return r.db.Snapshot()
}

// Compact flushes pending device snapshots and rewrites the open devices database in
// place. The key-value lifecycle gate serialises the swap with concurrent writes and
// snapshots; pending records that arrive later still write to the reopened handle.
func (r *FileDeviceRepo) Compact() (storage.CompactionResult, error) {
	if err := r.FlushPending(); err != nil {
		return storage.CompactionResult{}, fmt.Errorf("flush devices before compaction: %w", err)
	}
	return r.db.Compact()
}

// Close stops the flush loop, writes any pending snapshots and closes the
// database. It is idempotent. Stores after Close still update memory (the lane
// must not fail on disk state) but their snapshots can no longer persist.
func (r *FileDeviceRepo) Close() error {
	var closeErr error
	r.closeOnce.Do(func() {
		close(r.stopCh)
		<-r.doneCh
		if err := r.FlushPending(); err != nil {
			closeErr = errors.Join(closeErr, err)
		}
		closeErr = errors.Join(closeErr, r.db.Close())
		closeErr = errors.Join(closeErr, r.MemoryDeviceRepo.Close())
	})
	return closeErr
}

// flushLoop owns the coalescing ticker. It exits when stopCh closes; Close
// waits for doneCh before the final flush so no tick races the db close.
func (r *FileDeviceRepo) flushLoop() {
	defer close(r.doneCh)
	ticker := time.NewTicker(r.flushInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			if err := r.FlushPending(); err != nil {
				utils.LogErrorf("device snapshot flush failed: %v", err)
			}
		case <-r.stopCh:
			return
		}
	}
}
