package storage

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"node-herder/utils"
	"path/filepath"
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

type KeyValueDatabase interface {
	Snapshotter

	Close() error

	Set(key, value []byte) error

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

	// GetNested returns owned bytes for bucketName/subBucket/key. A missing bucket or key
	// returns nil bytes and nil error.
	GetNested(bucketName, subBucketName string, key []byte) ([]byte, error)

	// ViewNestedRange scans the inclusive key range in bucketName/subBucketName.
	ViewNestedRange(bucketName, subBucketName string, from, to []byte, callback func(key, value []byte) error) error

	// DeleteNestedBefore removes keys lexicographically below cutoff from every
	// bucketName/subBucketName pair. It mirrors DeleteBefore's bounded, ordered deletion.
	DeleteNestedBefore(cutoff []byte, chunkSize int) (int, error)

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
}

type BoltKeyValueDatabase struct {
	db         *bolt.DB
	rootBucket string
}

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
	}

	err = kv.init(bucketName)
	if err != nil {
		utils.LogErrorf("error initialising keyvalue database %v", err.Error())
		_ = db.Close()
		return nil, err
	}

	return kv, nil
}

func (b *BoltKeyValueDatabase) init(bucketName string) error {

	tx, err := b.db.Begin(true)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.CreateBucketIfNotExists([]byte(bucketName)); err != nil {
		return err
	}
	err = tx.Commit()
	if err != nil {
		return err
	}

	return nil
}

func (b *BoltKeyValueDatabase) Close() error {
	err := b.db.Close()
	if err != nil {
		return err
	}
	return nil
}

func (b *BoltKeyValueDatabase) Set(key, value []byte) error {

	return b.db.Update(func(tx *bolt.Tx) error {

		bucket, err := tx.CreateBucketIfNotExists([]byte(b.rootBucket))
		if err != nil {
			return bolt.ErrBucketNotFound
		}

		return bucket.Put(key, value)
	})
}

func (b *BoltKeyValueDatabase) SetBatch(bucketName string, data map[string]any, callback func(key string, value any) ([]byte, []byte, error)) error {
	return b.db.Update(func(tx *bolt.Tx) error {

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

// WriteBatch commits all entries in one transaction. It is deliberately narrow: callers
// own the key/value encoding, so the storage layer does not need to know metrics,
// observation or spatial schemas.
func (b *BoltKeyValueDatabase) WriteBatch(entries []BatchEntry) error {
	if len(entries) == 0 {
		return nil
	}
	return b.db.Update(func(tx *bolt.Tx) error {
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
	return b.db.View(func(tx *bolt.Tx) error {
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

// GetNested returns an owned copy of bucketName/subBucketName/key. A missing bucket is an
// empty result, not an error, so migration and optional queries can treat it as no data.
func (b *BoltKeyValueDatabase) GetNested(bucketName, subBucketName string, key []byte) ([]byte, error) {
	var value []byte
	err := b.db.View(func(tx *bolt.Tx) error {
		bucket, err := b.openChildBucket(tx, bucketName)
		if err != nil {
			if errors.Is(err, berrors.ErrBucketNotFound) || errors.Is(err, bolt.ErrBucketNotFound) {
				return nil
			}
			return err
		}
		sub := bucket.Bucket([]byte(subBucketName))
		if sub == nil {
			return nil
		}
		value = bytes.Clone(sub.Get(key))
		return nil
	})
	return value, err
}

// ViewNestedRange scans an inclusive range inside one nested bucket.
func (b *BoltKeyValueDatabase) ViewNestedRange(bucketName, subBucketName string, from, to []byte, callback func(key, value []byte) error) error {
	return b.db.View(func(tx *bolt.Tx) error {
		bucket, err := b.openChildBucket(tx, bucketName)
		if err != nil {
			return err
		}
		sub := bucket.Bucket([]byte(subBucketName))
		if sub == nil {
			return berrors.ErrBucketNotFound
		}
		cursor := sub.Cursor()
		for key, value := cursor.Seek(from); key != nil && bytes.Compare(key, to) <= 0; key, value = cursor.Next() {
			if value == nil {
				continue
			}
			if err := callback(key, value); err != nil {
				return err
			}
		}
		return nil
	})
}

// DeleteNestedBefore deletes v2 readings in bounded chunks. It visits every device/expose
// bucket but stops each bucket at its first retained key, so a retained tail is never
// scanned. Only nested buckets are touched; direct v1 keys are left to DeleteBefore.
func (b *BoltKeyValueDatabase) DeleteNestedBefore(cutoff []byte, chunkSize int) (int, error) {
	if len(cutoff) == 0 {
		return 0, errors.New("prune cutoff is required")
	}
	if chunkSize <= 0 {
		return 0, fmt.Errorf("prune chunk size %d must be positive", chunkSize)
	}
	deleted := 0
	for {
		removed, err := b.deleteNestedChunk(cutoff, chunkSize)
		deleted += removed
		if err != nil {
			return deleted, err
		}
		if removed < chunkSize {
			return deleted, nil
		}
	}
}

func (b *BoltKeyValueDatabase) deleteNestedChunk(cutoff []byte, chunkSize int) (int, error) {
	removed := 0
	err := b.db.Update(func(tx *bolt.Tx) error {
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
	err := b.db.View(func(tx *bolt.Tx) error {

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
	return b.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(b.rootBucket))
		if bucket == nil {
			return bolt.ErrBucketNotFound
		}
		return bucket.Delete(key)
	})
}

func (b *BoltKeyValueDatabase) GetAll(callback func(key, value []byte) error) error {
	return b.db.View(func(tx *bolt.Tx) error {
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
	return b.db.View(func(tx *bolt.Tx) error {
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
	err := b.db.View(func(tx *bolt.Tx) error {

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
	return b.db.Update(func(tx *bolt.Tx) error {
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
	err := b.db.Update(func(tx *bolt.Tx) error {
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
// stays open until Snapshot.Close, so files are not compacted or renamed while it is used.
func (b *BoltKeyValueDatabase) Snapshot() (Snapshot, error) {
	tx, err := b.db.Begin(false)
	if err != nil {
		return Snapshot{}, err
	}
	size := tx.Size()
	closed := false
	closeSnapshot := func() error {
		if closed {
			return nil
		}
		closed = true
		return tx.Rollback()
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
