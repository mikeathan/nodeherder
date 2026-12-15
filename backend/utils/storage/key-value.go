package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"node-herder/utils"
	"path/filepath"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
	berrors "go.etcd.io/bbolt/errors"
)

// Snapshot is one consistent read view of a database.
//
// Size is the exact number of bytes WriteTo produces, so a streaming archive can size its
// entry before writing. WriteTo may be called at most once and must complete before Close.
// Close is idempotent. A snapshot holds a read transaction open: keeping it past the write
// call prevents page reuse, so callers must close it promptly.
type Snapshot struct {
	Size    int64
	WriteTo func(io.Writer) (int64, error)
	Close   func() error
}

// Snapshotter opens a consistent copy of its database.
type Snapshotter interface {
	Snapshot() (Snapshot, error)
}

// BatchEntry is one key/value pair in a multi-bucket write transaction.
//
// SubBucket is empty for the one-level layout used by the existing repositories. When it
// is set, the value is written under bucketName/subBucket/key, which is the metrics v2
// per-expose layout.
type BatchEntry struct {
	// Bucket is the immediate child bucket name (for example a device ID).
	Bucket string
	// SubBucket is the optional nested bucket name (for example an expose name).
	SubBucket string
	// Key is the ordered timestamp or record key; it must not be empty.
	Key []byte
	// Value is the encoded record.
	Value []byte
}

// KeyValueEntry is one root-level key/value write in an atomic ApplyBatch.
type KeyValueEntry struct {
	Key   []byte
	Value []byte
}

type KeyValueDatabase interface {
	Snapshotter

	Close() error

	Set(key, value []byte) error

	// ApplyBatch applies root-level deletions and writes in one transaction. A
	// failure leaves every key unchanged; entries must have non-empty keys.
	ApplyBatch(entries []KeyValueEntry, deletes [][]byte) error

	// Get returns owned bytes; a missing key is nil, an empty value is non-nil.
	Get(key []byte) ([]byte, error)

	SetBatch(bucketName string, data map[string]any, callback func(key string, value any) ([]byte, []byte, error)) error

	// WriteBatch commits every entry in one write transaction. It is the coalesced path
	// used by the metrics writer and migration; callers must provide stable keys.
	WriteBatch(entries []BatchEntry) error

	ViewInRange(bucketName string, from []byte, to []byte, callback func(key, value []byte) error) error

	// ViewBucketNames lists immediate child buckets of the root bucket. Root values are
	// skipped; migration uses this to find v1 device buckets.
	ViewBucketNames(callback func(name string) error) error

	// ViewNestedRanges scans the inclusive key range of every existing sub-bucket under
	// bucketName in one read transaction, so a multi-expose query observes a single
	// snapshot. Missing sub-buckets are skipped; a missing bucketName returns
	// bbolt's ErrBucketNotFound. Callback slices are borrowed and valid only while the
	// callback runs.
	ViewNestedRanges(bucketName string, subBucketNames []string, from, to []byte, callback func(subBucket string, key, value []byte) error) error

	// ViewNestedBucketNames lists immediate nested bucket names under bucketName. Root
	// values are skipped. A missing bucketName returns nil so callers can treat it as empty.
	ViewNestedBucketNames(bucketName string, callback func(name string) error) error

	// ViewNestedFirstKeys lists every immediate nested bucket under bucketName with its
	// first key (nil when empty) in one read transaction. Root values and missing buckets
	// are skipped.
	ViewNestedFirstKeys(bucketName string, callback func(name string, key []byte) error) error

	// DeleteNestedBefore removes keys lexicographically below cutoff from every
	// bucketName/subBucketName pair. It mirrors DeleteBefore's bounded, ordered deletion.
	DeleteNestedBefore(cutoff []byte, chunkSize int) (int, error)

	// DeleteNestedBeforeFiltered behaves like DeleteNestedBefore but lets the caller skip
	// nested buckets by name, so derived data does not inflate logical reading counts.
	DeleteNestedBeforeFiltered(cutoff []byte, chunkSize int, skip func(name string) bool) (int, error)

	HasDataInRange(bucketName string, from, to []byte) (bool, error)

	DeleteKey(key []byte) error

	// Callback slices are borrowed and valid only while the callback runs.
	GetAll(callback func(key, value []byte) error) error

	Prune(callback func(key []byte) (bool, error)) error

	// DeleteBefore removes keys lexicographically below cutoff in bounded chunks and returns
	// how many were removed. Every bucket is assumed to use one ordered key layout: each
	// transaction deletes at most chunkSize keys, stops at the first key >= cutoff, and the
	// next transaction restarts at the oldest remaining key. A key exactly at a cutoff
	// timestamp sorts after a cutoff prefix and is retained.
	DeleteBefore(cutoff []byte, chunkSize int) (int, error)

	// Compact rewrites the open database file so freed pages leave the file. It blocks
	// new snapshots and waits a bounded interval for open ones, then closes the handle,
	// atomically replaces the file and reopens the same path. Ordinary reads and writes
	// continue while it waits; only the swap takes the exclusive lock. It returns
	// ErrDatabaseBusy if snapshots do not drain. Failures before the rename leave the
	// original file readable; the database is reopened before the error is returned.
	Compact() (CompactionResult, error)
}

type BoltKeyValueDatabase struct {
	db         *bolt.DB
	rootBucket string
	filename   string

	// mu is a lifecycle barrier, not a transaction lock: ordinary reads and writes share
	// RLock and rely on bbolt for concurrency, while Close and Compact take the exclusive
	// lock for the file swap.
	mu     sync.RWMutex
	closed bool

	// lifecycleMu serialises Close and Compact. Snapshot admission uses snapshotMu so a
	// compaction can wait for open snapshots without making ordinary readers queue behind
	// a writer-preferring RWMutex.
	lifecycleMu   sync.Mutex
	snapshotMu    sync.Mutex
	snapshots     int
	snapshotsDone chan struct{}
	compacting    bool
}

// ErrDatabaseBusy reports a maintenance operation that could not drain open snapshots in
// its bounded window, or a snapshot requested while a file swap is in progress.
var ErrDatabaseBusy = errors.New("database is busy")

// compactSnapshotWait bounds how long Compact waits for open snapshots. Tests may shorten
// it; production keeps it long enough for a normal backup stream to finish.
var compactSnapshotWait = 30 * time.Second

// closeSnapshotWait bounds how long Close waits for open snapshots.
var closeSnapshotWait = 5 * time.Second

// errDatabaseClosed reports an operation attempted after Close.
var errDatabaseClosed = errors.New("database is closed")

// errDatabaseUnavailable reports an operation after a failed reopen or a closed handle.
var errDatabaseUnavailable = errors.New("database is unavailable")

func NewBoltKeyValueDatabase(filename string, bucketName string) (KeyValueDatabase, error) {

	dir := filepath.Dir(filename)
	finalDir := utils.EnsureDir(dir)
	if finalDir != dir {
		filename = filepath.Join(finalDir, filepath.Base(filename))
	}

	db, err := bolt.Open(filename, 0600, &bolt.Options{Timeout: 1 * time.Second})
	if err != nil {
		if err == bolt.ErrTimeout {
			utils.LogErrorf("TIMEOUT: Could not acquire lock on database %s. Another instance of nodeherder is likely running.", filename)
			return nil, err
		}
		utils.LogErrorf("opening keyvalue database %s failed. error %v", filename, err.Error())
		return nil, err
	}

	kv := &BoltKeyValueDatabase{
		db:         db,
		rootBucket: bucketName,
		filename:   filename,
	}

	err = kv.initLocked(bucketName)
	if err != nil {
		utils.LogErrorf("error initialising keyvalue database %v", err.Error())
		_ = db.Close()
		return nil, err
	}

	return kv, nil
}

// initLocked creates the root bucket. The caller owns the database handle and, after
// construction, b.mu.
func (b *BoltKeyValueDatabase) initLocked(bucketName string) error {
	tx, err := b.db.Begin(true)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.CreateBucketIfNotExists([]byte(bucketName)); err != nil {
		return err
	}
	return tx.Commit()
}

// openLockedWithTimeout opens filename with a bounded bbolt lock wait and recreates the
// root bucket. It is used after a compaction swap and by lazy recovery.
func (b *BoltKeyValueDatabase) openLockedWithTimeout(timeout time.Duration) error {
	db, err := bolt.Open(b.filename, 0600, &bolt.Options{Timeout: timeout})
	if err != nil {
		b.db = nil
		return fmt.Errorf("reopen %s: %w", b.filename, err)
	}
	b.db = db
	if err := b.initLocked(b.rootBucket); err != nil {
		_ = db.Close()
		b.db = nil
		return fmt.Errorf("reinitialise %s: %w", b.filename, err)
	}
	return nil
}

// withRead runs fn under the shared lifecycle lock. Callbacks must not call another
// database method: the read lock is not reentrant with a waiting writer.
func (b *BoltKeyValueDatabase) withRead(fn func(*bolt.DB) error) error {
	if err := b.ensureAvailable(); err != nil {
		return err
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return errDatabaseClosed
	}
	if b.db == nil {
		return errDatabaseUnavailable
	}
	return fn(b.db)
}

// withWrite runs fn under the shared lifecycle lock. It does not serialise ordinary
// writers; bbolt owns transaction concurrency. Compact and Close take the exclusive lock.
func (b *BoltKeyValueDatabase) withWrite(fn func(*bolt.DB) error) error {
	if err := b.ensureAvailable(); err != nil {
		return err
	}
	b.mu.RLock()
	defer b.mu.RUnlock()
	if b.closed {
		return errDatabaseClosed
	}
	if b.db == nil {
		return errDatabaseUnavailable
	}
	return fn(b.db)
}

// openLockedWithRetry gives a transient bbolt lock a short window to clear after a swap.
// Five 200 ms attempts plus short sleeps keep the exclusive pause around one second.
// The caller holds mu, so ordinary operations are paused only on this recovery path.
func (b *BoltKeyValueDatabase) openLockedWithRetry(attempts int) error {
	var err error
	for i := 0; i < attempts; i++ {
		if err = b.openLockedWithTimeout(200 * time.Millisecond); err == nil {
			return nil
		}
		if i+1 < attempts {
			time.Sleep(50 * time.Millisecond)
		}
	}
	return err
}

// ensureAvailable lazily reopens a handle left nil by a failed post-swap reopen. It does
// not run while Compact/Close own lifecycleMu; a normal operation that loses the race sees
// the closed/unavailable state on its next lock acquisition.
func (b *BoltKeyValueDatabase) ensureAvailable() error {
	b.mu.RLock()
	available := b.db != nil
	closed := b.closed
	b.mu.RUnlock()
	if closed {
		return errDatabaseClosed
	}
	if available {
		return nil
	}
	b.lifecycleMu.Lock()
	defer b.lifecycleMu.Unlock()
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return errDatabaseClosed
	}
	if b.db != nil {
		return nil
	}
	return b.openLockedWithTimeout(200 * time.Millisecond)
}

// update runs one write transaction under the lifecycle read lock.
func (b *BoltKeyValueDatabase) update(fn func(*bolt.Tx) error) error {
	return b.withWrite(func(db *bolt.DB) error { return db.Update(fn) })
}

// view runs one read transaction under the lifecycle read lock.
func (b *BoltKeyValueDatabase) view(fn func(*bolt.Tx) error) error {
	return b.withRead(func(db *bolt.DB) error { return db.View(fn) })
}

// acquireSnapshot admits one read snapshot unless a file swap is in progress. The caller
// must call releaseSnapshot when the snapshot closes.
func (b *BoltKeyValueDatabase) acquireSnapshot() error {
	b.snapshotMu.Lock()
	defer b.snapshotMu.Unlock()
	if b.compacting {
		return ErrDatabaseBusy
	}
	b.snapshots++
	if b.snapshots == 1 {
		b.snapshotsDone = make(chan struct{})
	}
	return nil
}

// releaseSnapshot drops one snapshot and closes the drain channel when none remain.
func (b *BoltKeyValueDatabase) releaseSnapshot() {
	b.snapshotMu.Lock()
	defer b.snapshotMu.Unlock()
	if b.snapshots == 0 {
		return
	}
	b.snapshots--
	if b.snapshots == 0 && b.snapshotsDone != nil {
		close(b.snapshotsDone)
		b.snapshotsDone = nil
	}
}

// beginExclusive blocks new snapshots and waits for existing ones to drain. Ordinary reads
// and writes keep running while it waits; only the subsequent mu.Lock pauses them for the
// swap. It returns ErrDatabaseBusy when the snapshots outlive timeout.
func (b *BoltKeyValueDatabase) beginExclusive(timeout time.Duration) error {
	b.snapshotMu.Lock()
	if b.compacting {
		b.snapshotMu.Unlock()
		return ErrDatabaseBusy
	}
	b.compacting = true
	done := b.snapshotsDone
	b.snapshotMu.Unlock()
	if done == nil {
		return nil
	}
	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		b.snapshotMu.Lock()
		b.compacting = false
		b.snapshotMu.Unlock()
		return ErrDatabaseBusy
	}
}

// endExclusive admits snapshots again after a swap or close.
func (b *BoltKeyValueDatabase) endExclusive() {
	b.snapshotMu.Lock()
	b.compacting = false
	b.snapshotMu.Unlock()
}

// Close releases the file. It is idempotent and waits a bounded time for open snapshots.
func (b *BoltKeyValueDatabase) Close() error {
	b.lifecycleMu.Lock()
	defer b.lifecycleMu.Unlock()
	b.mu.RLock()
	closed := b.closed
	b.mu.RUnlock()
	if closed {
		return nil
	}
	if err := b.beginExclusive(closeSnapshotWait); err != nil {
		return err
	}
	defer b.endExclusive()

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return nil
	}
	if b.db == nil {
		b.closed = true
		return nil
	}
	err := b.db.Close()
	if err != nil {
		// Keep the handle and the open state so a later Close/Compact can retry instead
		// of losing the only reference while the file may still be locked.
		return err
	}
	b.closed = true
	b.db = nil
	return nil
}

// Compact closes the database, rewrites its file and reopens it. It blocks new snapshots
// and waits for open ones without pausing ordinary reads and writes; only the close/swap/
// reopen takes the exclusive lock. A failed rewrite reopens the original before returning.
func (b *BoltKeyValueDatabase) Compact() (CompactionResult, error) {
	b.lifecycleMu.Lock()
	defer b.lifecycleMu.Unlock()
	b.mu.RLock()
	closed := b.closed
	b.mu.RUnlock()
	if closed {
		return CompactionResult{}, errDatabaseClosed
	}
	if err := b.beginExclusive(compactSnapshotWait); err != nil {
		return CompactionResult{}, err
	}
	defer b.endExclusive()

	b.mu.Lock()
	defer b.mu.Unlock()
	if b.closed {
		return CompactionResult{}, errDatabaseClosed
	}
	if b.db == nil {
		// A previous swap reopened the file but the transient lock outlived its retry
		// window. Try once more so an admin can recover without restarting the hub.
		if err := b.openLockedWithRetry(5); err != nil {
			return CompactionResult{}, fmt.Errorf("reopen %s before compaction: %w", b.filename, err)
		}
	}
	if err := b.db.Close(); err != nil {
		b.db = nil
		return CompactionResult{}, fmt.Errorf("close %s for compaction: %w", b.filename, err)
	}
	b.db = nil

	result, compactErr := CompactFile(b.filename)
	reopenErr := b.openLockedWithRetry(5)
	if compactErr != nil {
		if reopenErr != nil {
			return CompactionResult{}, errors.Join(compactErr, reopenErr)
		}
		return CompactionResult{}, compactErr
	}
	if reopenErr != nil {
		return CompactionResult{}, reopenErr
	}
	return result, nil
}

func (b *BoltKeyValueDatabase) Set(key, value []byte) error {

	return b.update(func(tx *bolt.Tx) error {

		bucket, err := tx.CreateBucketIfNotExists([]byte(b.rootBucket))
		if err != nil {
			return bolt.ErrBucketNotFound
		}

		return bucket.Put(key, value)
	})
}

func (b *BoltKeyValueDatabase) SetBatch(bucketName string, data map[string]any, callback func(key string, value any) ([]byte, []byte, error)) error {
	return b.update(func(tx *bolt.Tx) error {

		bucket, err := b.createChildBucket(tx, bucketName)
		if err != nil {
			return err
		}

		for name, value := range data {
			key, buffer, err := callback(name, value)
			if err != nil {
				return err
			}

			err = bucket.Put(key, buffer)
			if err != nil {
				return err
			}
		}

		return nil
	})
}

// ApplyBatch applies root-level key deletions and replacements atomically in one
// transaction. The caller owns encoding and must provide non-empty keys; any error
// rolls back the whole transaction.
func (b *BoltKeyValueDatabase) ApplyBatch(entries []KeyValueEntry, deletes [][]byte) error {
	if len(entries) == 0 && len(deletes) == 0 {
		return nil
	}
	return b.update(func(tx *bolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists([]byte(b.rootBucket))
		if err != nil {
			return err
		}
		for _, key := range deletes {
			if len(key) == 0 {
				return errors.New("batch delete key is required")
			}
			if err := bucket.Delete(key); err != nil {
				return fmt.Errorf("delete batch key: %w", err)
			}
		}
		for _, entry := range entries {
			if len(entry.Key) == 0 {
				return errors.New("batch entry key is required")
			}
			if err := bucket.Put(entry.Key, entry.Value); err != nil {
				return fmt.Errorf("write batch entry: %w", err)
			}
		}
		return nil
	})
}

// WriteBatch commits all entries in one transaction. It is deliberately narrow: callers
// own the key/value encoding, so the storage layer does not need to know metrics,
// observation or spatial schemas.
func (b *BoltKeyValueDatabase) WriteBatch(entries []BatchEntry) error {
	if len(entries) == 0 {
		return nil
	}
	return b.update(func(tx *bolt.Tx) error {
		for _, entry := range entries {
			if len(entry.Key) == 0 {
				return errors.New("batch entry key is required")
			}
			bucket, err := b.createChildBucket(tx, entry.Bucket)
			if err != nil {
				return err
			}
			if entry.SubBucket != "" {
				bucket, err = bucket.CreateBucketIfNotExists([]byte(entry.SubBucket))
				if err != nil {
					return fmt.Errorf("create nested bucket %q: %w", entry.SubBucket, err)
				}
			}
			if err := bucket.Put(entry.Key, entry.Value); err != nil {
				return fmt.Errorf("write batch entry to %q: %w", entry.Bucket, err)
			}
		}
		return nil
	})
}

// ViewBucketNames lists immediate child buckets of the root bucket. Root values such as
// the metrics layout marker are not bucket names and are skipped.
func (b *BoltKeyValueDatabase) ViewBucketNames(callback func(name string) error) error {
	return b.view(func(tx *bolt.Tx) error {
		root := tx.Bucket([]byte(b.rootBucket))
		if root == nil {
			return nil
		}
		return root.ForEach(func(name, value []byte) error {
			if value != nil {
				return nil
			}
			return callback(string(name))
		})
	})
}

// ViewNestedRanges opens one read transaction for all requested sub-buckets so a
// multi-expose query sees a consistent snapshot instead of one transaction per expose.
// A missing device bucket is ErrBucketNotFound; individual missing sub-buckets are
// skipped so a device with no readings for a requested expose yields an empty result.
func (b *BoltKeyValueDatabase) ViewNestedRanges(bucketName string, subBucketNames []string, from, to []byte, callback func(subBucket string, key, value []byte) error) error {
	return b.view(func(tx *bolt.Tx) error {
		bucket, err := b.openChildBucket(tx, bucketName)
		if err != nil {
			return err
		}
		for _, subBucketName := range subBucketNames {
			sub := bucket.Bucket([]byte(subBucketName))
			if sub == nil {
				continue
			}
			cursor := sub.Cursor()
			for key, value := cursor.Seek(from); key != nil && bytes.Compare(key, to) <= 0; key, value = cursor.Next() {
				if value == nil {
					continue
				}
				if err := callback(subBucketName, key, value); err != nil {
					return err
				}
			}
		}
		return nil
	})
}

// ViewNestedBucketNames lists immediate nested bucket names under bucketName. Root
// values are skipped; callers see only real sub-buckets.
func (b *BoltKeyValueDatabase) ViewNestedBucketNames(bucketName string, callback func(name string) error) error {
	return b.view(func(tx *bolt.Tx) error {
		bucket, err := b.openChildBucket(tx, bucketName)
		if errors.Is(err, berrors.ErrBucketNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return bucket.ForEach(func(name, value []byte) error {
			if value != nil {
				return nil
			}
			return callback(string(name))
		})
	})
}

// ViewNestedFirstKeys lists each immediate nested bucket with its first key in one
// snapshot. Keys are copied because bbolt bytes are borrowed; an empty bucket reports nil.
func (b *BoltKeyValueDatabase) ViewNestedFirstKeys(bucketName string, callback func(name string, key []byte) error) error {
	return b.view(func(tx *bolt.Tx) error {
		bucket, err := b.openChildBucket(tx, bucketName)
		if errors.Is(err, berrors.ErrBucketNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		return bucket.ForEach(func(name, value []byte) error {
			if value != nil {
				return nil
			}
			sub := bucket.Bucket(name)
			if sub == nil {
				return nil
			}
			key, _ := sub.Cursor().First()
			return callback(string(name), bytes.Clone(key))
		})
	})
}

// DeleteNestedBefore deletes v2 readings in bounded chunks. It visits every device/expose
// bucket but stops each bucket at its first retained key, so a retained tail is never
// scanned. Only nested buckets are touched; direct v1 keys are left to DeleteBefore.
func (b *BoltKeyValueDatabase) DeleteNestedBefore(cutoff []byte, chunkSize int) (int, error) {
	return b.DeleteNestedBeforeFiltered(cutoff, chunkSize, nil)
}

// DeleteNestedBeforeFiltered deletes nested readings in bounded chunks, skipping any
// sub-bucket whose name matches skip. Deletion stops at each bucket's first retained key,
// so a live tail is never scanned.
func (b *BoltKeyValueDatabase) DeleteNestedBeforeFiltered(cutoff []byte, chunkSize int, skip func(name string) bool) (int, error) {
	if len(cutoff) == 0 {
		return 0, errors.New("prune cutoff is required")
	}
	if chunkSize <= 0 {
		return 0, fmt.Errorf("prune chunk size %d must be positive", chunkSize)
	}
	deleted := 0
	for {
		removed, err := b.deleteNestedChunk(cutoff, chunkSize, skip)
		deleted += removed
		if err != nil {
			return deleted, err
		}
		if removed < chunkSize {
			return deleted, nil
		}
	}
}

func (b *BoltKeyValueDatabase) deleteNestedChunk(cutoff []byte, chunkSize int, skip func(name string) bool) (int, error) {
	removed := 0
	err := b.update(func(tx *bolt.Tx) error {
		root := tx.Bucket([]byte(b.rootBucket))
		if root == nil {
			return berrors.ErrBucketNotFound
		}
		err := root.ForEach(func(name, value []byte) error {
			if value != nil {
				return nil
			}
			device := root.Bucket(name)
			if device == nil {
				return nil
			}
			return device.ForEach(func(subName, subValue []byte) error {
				if subValue != nil {
					return nil
				}
				if skip != nil && skip(string(subName)) {
					return nil
				}
				sub := device.Bucket(subName)
				if sub == nil {
					return nil
				}
				cursor := sub.Cursor()
				for key, entry := cursor.First(); key != nil; key, entry = cursor.Next() {
					if removed == chunkSize {
						return errChunkFull
					}
					if entry == nil {
						continue
					}
					if bytes.Compare(key, cutoff) >= 0 {
						return nil
					}
					if err := cursor.Delete(); err != nil {
						return fmt.Errorf("prune nested bucket %q/%q: %w", name, subName, err)
					}
					removed++
				}
				if removed == chunkSize {
					return errChunkFull
				}
				return nil
			})
		})
		if errors.Is(err, errChunkFull) {
			return nil
		}
		return err
	})
	return removed, err
}

func (b *BoltKeyValueDatabase) Get(key []byte) ([]byte, error) {
	var value []byte
	err := b.view(func(tx *bolt.Tx) error {

		bucket := tx.Bucket([]byte(b.rootBucket))
		if bucket == nil {
			return bolt.ErrBucketNotFound
		}

		// Values belong to the transaction; callers need independently owned bytes.
		value = bytes.Clone(bucket.Get(key))
		return nil
	})

	return value, err
}

func (b *BoltKeyValueDatabase) DeleteKey(key []byte) error {
	return b.update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(b.rootBucket))
		if bucket == nil {
			return bolt.ErrBucketNotFound
		}
		return bucket.Delete(key)
	})
}

func (b *BoltKeyValueDatabase) GetAll(callback func(key, value []byte) error) error {
	return b.view(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(b.rootBucket))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(key, value []byte) error {
			if value == nil {
				return nil // skip nested buckets
			}
			return callback(key, value)
		})
	})
}

func (b *BoltKeyValueDatabase) ViewInRange(bucketName string, from, to []byte, callback func(key, value []byte) error) error {
	return b.view(func(tx *bolt.Tx) error {
		bucket, err := b.openChildBucket(tx, bucketName)
		if err != nil {
			return err
		}

		cursor := bucket.Cursor()
		if cursor == nil {
			return fmt.Errorf("bucket cursor not found")
		}

		for key, data := cursor.Seek(from); key != nil && bytes.Compare(key, to) <= 0; key, data = cursor.Next() {

			err = callback(key, data)
			if err != nil {
				return err
			}

		}

		return nil
	})
}

func (b *BoltKeyValueDatabase) HasDataInRange(bucketName string, from, to []byte) (bool, error) {
	var result bool
	err := b.view(func(tx *bolt.Tx) error {

		bucket, err := b.openChildBucket(tx, bucketName)
		if err != nil {
			return err
		}

		cursor := bucket.Cursor()
		for key, _ := cursor.Seek(from); key != nil && bytes.Compare(key, to) <= 0; cursor.Next() {
			result = true

			// err = callback(key, data)
			// if err != nil {
			// 	return err
			// }

			break
		}
		return nil
	})

	return result, err
}

// Prune owns one write transaction. Predicates must not start another database
// operation; returning an error rolls back every deletion in this pass.
func (b *BoltKeyValueDatabase) Prune(callback func(key []byte) (bool, error)) error {
	return b.update(func(tx *bolt.Tx) error {
		root := tx.Bucket([]byte(b.rootBucket))
		if root == nil {
			return bolt.ErrBucketNotFound
		}
		return root.ForEach(func(name, value []byte) error {
			if value != nil {
				return nil
			}
			bucket := root.Bucket(name)
			cursor := bucket.Cursor()
			for key, value := cursor.First(); key != nil; key, value = cursor.Next() {
				if value == nil {
					continue
				}
				remove, err := callback(key)
				if err != nil {
					return err
				}
				if remove {
					if err := cursor.Delete(); err != nil {
						return fmt.Errorf("prune bucket %q: %w", name, err)
					}
				}
			}
			return nil
		})
	})
}

// errChunkFull ends one delete transaction without failing it once the chunk budget is met.
var errChunkFull = errors.New("prune chunk full")

// DeleteBefore removes keys sorted before cutoff in write transactions of at most chunkSize
// deletions. Buckets are key-ordered, so a transaction stops at the first retained key
// instead of scanning that bucket's live tail. It returns the total deleted count.
func (b *BoltKeyValueDatabase) DeleteBefore(cutoff []byte, chunkSize int) (int, error) {
	if len(cutoff) == 0 {
		return 0, errors.New("prune cutoff is required")
	}
	if chunkSize <= 0 {
		return 0, fmt.Errorf("prune chunk size %d must be positive", chunkSize)
	}

	deleted := 0
	for {
		removed, err := b.deleteChunk(cutoff, chunkSize)
		deleted += removed
		if err != nil {
			return deleted, err
		}
		// A short sweep proves no bucket holds another key below the cutoff.
		if removed < chunkSize {
			return deleted, nil
		}
	}
}

// deleteChunk owns one write transaction. It stops as soon as the chunk budget is spent;
// the sentinel is swallowed inside the Update callback so bbolt commits, not rolls back,
// the batches already deleted.
func (b *BoltKeyValueDatabase) deleteChunk(cutoff []byte, chunkSize int) (int, error) {
	removed := 0
	err := b.update(func(tx *bolt.Tx) error {
		root := tx.Bucket([]byte(b.rootBucket))
		if root == nil {
			return berrors.ErrBucketNotFound
		}
		err := root.ForEach(func(name, value []byte) error {
			if value != nil {
				return nil
			}
			bucket := root.Bucket(name)
			cursor := bucket.Cursor()
			for key, entry := cursor.First(); key != nil; key, entry = cursor.Next() {
				if removed == chunkSize {
					return errChunkFull
				}
				if entry == nil {
					continue
				}
				if bytes.Compare(key, cutoff) >= 0 {
					return nil
				}
				if err := cursor.Delete(); err != nil {
					return fmt.Errorf("prune bucket %q: %w", name, err)
				}
				removed++
			}
			if removed == chunkSize {
				return errChunkFull
			}
			return nil
		})
		if errors.Is(err, errChunkFull) {
			return nil
		}
		return err
	})
	return removed, err
}

// Snapshot opens a read transaction and returns its exact streamed size. The transaction
// stays open until Snapshot.Close; it is admitted through the snapshot gate so Compact can
// drain it without blocking ordinary readers. A swap in progress returns ErrDatabaseBusy.
func (b *BoltKeyValueDatabase) Snapshot() (Snapshot, error) {
	if err := b.ensureAvailable(); err != nil {
		return Snapshot{}, err
	}
	if err := b.acquireSnapshot(); err != nil {
		return Snapshot{}, err
	}
	b.mu.RLock()
	if b.closed {
		b.mu.RUnlock()
		b.releaseSnapshot()
		return Snapshot{}, errDatabaseClosed
	}
	if b.db == nil {
		b.mu.RUnlock()
		b.releaseSnapshot()
		return Snapshot{}, errDatabaseUnavailable
	}
	tx, err := b.db.Begin(false)
	if err != nil {
		b.mu.RUnlock()
		b.releaseSnapshot()
		return Snapshot{}, err
	}
	size := tx.Size()
	closed := false
	closeSnapshot := func() error {
		if closed {
			return nil
		}
		closed = true
		err := tx.Rollback()
		b.mu.RUnlock()
		b.releaseSnapshot()
		return err
	}
	return Snapshot{
		Size: size,
		WriteTo: func(w io.Writer) (int64, error) {
			return tx.WriteTo(w)
		},
		Close: closeSnapshot,
	}, nil
}

func (b *BoltKeyValueDatabase) openChildBucket(tx *bolt.Tx, bucketName string) (*bolt.Bucket, error) {

	root := tx.Bucket([]byte(b.rootBucket))
	if root == nil {
		return nil, bolt.ErrBucketNotFound
	}
	bucket := root.Bucket([]byte(bucketName))
	if bucket == nil {
		return nil, bolt.ErrBucketNotFound
	}

	return bucket, nil
}

func (b *BoltKeyValueDatabase) createChildBucket(tx *bolt.Tx, bucketName string) (*bolt.Bucket, error) {
	bucket, err := tx.CreateBucketIfNotExists([]byte(b.rootBucket))
	if err != nil {
		return nil, bolt.ErrBucketNotFound
	}

	bucket, err = bucket.CreateBucketIfNotExists([]byte(bucketName))
	if err != nil {
		return nil, fmt.Errorf("error creating bucket: %s", bucketName)
	}

	return bucket, nil
}
