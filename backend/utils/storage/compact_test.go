package storage

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	bolt "go.etcd.io/bbolt"
)

func TestCompactFileRejectsSymlinkAndKeepsTarget(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.db")
	db, err := bolt.Open(target, 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.db")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if _, err := CompactFile(link); err == nil {
		t.Fatal("compaction followed a symlink")
	}
	if _, err := os.Stat(target); err != nil {
		t.Fatalf("target was removed: %v", err)
	}
}

func TestCompactFileReclaimsSpaceAndKeepsData(t *testing.T) {
	path := filepath.Join(t.TempDir(), "compact-file.db")
	db, err := bolt.Open(path, 0600, nil)
	if err != nil {
		t.Fatal(err)
	}
	payload := bytes.Repeat([]byte("x"), 1024)
	if err := db.Update(func(tx *bolt.Tx) error {
		bucket, err := tx.CreateBucketIfNotExists([]byte("root"))
		if err != nil {
			return err
		}
		for i := 0; i < 2_000; i++ {
			if err := bucket.Put([]byte(fmt.Sprintf("key-%04d", i)), payload); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte("root"))
		for i := 0; i < 1_999; i++ {
			if err := bucket.Delete([]byte(fmt.Sprintf("key-%04d", i))); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	result, err := CompactFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.After >= result.Before || result.After >= before.Size() {
		t.Fatalf("compaction did not shrink: before=%d after=%d", result.Before, result.After)
	}

	reopened, err := bolt.Open(path, 0600, &bolt.Options{ReadOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	if err := reopened.View(func(tx *bolt.Tx) error {
		value := tx.Bucket([]byte("root")).Get([]byte("key-1999"))
		if !bytes.Equal(value, payload) {
			t.Fatalf("retained value = %d bytes", len(value))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
