package storage

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBoltKeyValueDatabase_GetOwnsBytes(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "owned.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	want := bytes.Repeat([]byte("value"), 16384)
	if err := db.Set([]byte("key"), want); err != nil {
		t.Fatal(err)
	}
	first, err := db.Get([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := db.Get([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	if &first[0] == &second[0] {
		t.Fatal("Get returned borrowed database bytes")
	}
	first[0] = 'X'
	if !bytes.Equal(second, want) {
		t.Fatal("independent reads share mutable bytes")
	}
	for _, value := range [][]byte{nil, {}} {
		if err := db.Set([]byte("empty"), value); err != nil {
			t.Fatal(err)
		}
		got, err := db.Get([]byte("empty"))
		if err != nil || got == nil || len(got) != 0 {
			t.Fatalf("empty value = %v, %v", got, err)
		}
	}
	missing, err := db.Get([]byte("absent"))
	if err != nil || missing != nil {
		t.Fatalf("missing value = %v, %v", missing, err)
	}
}

func TestBoltKeyValueDatabase_PruneWithConcurrentWrites(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "concurrent.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	// Do not defer Close until workers finish: a broken lock order would hang cleanup.
	data := make(map[string]any, 1000)
	for i := 0; i < 1000; i++ {
		data[fmt.Sprintf("%04d", i)] = "value"
	}
	if err := db.SetBatch("device", data, func(k string, _ any) ([]byte, []byte, error) {
		return []byte(k), []byte("value"), nil
	}); err != nil {
		t.Fatal(err)
	}
	start, writerStarted := make(chan struct{}), make(chan struct{})
	writeDone, pruneDone := make(chan error, 1), make(chan error, 1)
	go func() { <-start; close(writerStarted); writeDone <- db.Set([]byte("other"), []byte("write")) }()
	go func() {
		first := true
		pruneDone <- db.Prune(func([]byte) (bool, error) {
			if first {
				first = false
				close(start)
				<-writerStarted
			}
			runtime.Gosched()
			return true, nil
		})
	}()
	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	for _, done := range []chan error{pruneDone, writeDone} {
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-deadline.C:
			t.Fatal("prune and write did not finish")
		}
	}
	defer func() { _ = db.Close() }()
	count := 0
	if err := db.ViewInRange("device", []byte("0000"), []byte("9999"), func(_, _ []byte) error { count++; return nil }); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("prune skipped %d adjacent keys", count)
	}
}

func TestBoltKeyValueDatabase_DeleteBeforeStopsAtCutoff(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "cutoff.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	data := map[string]any{}
	for _, key := range []string{"a", "b", "c", "d", "e"} {
		data[key] = key
	}
	if err := db.SetBatch("device", data, func(k string, _ any) ([]byte, []byte, error) {
		return []byte(k), []byte("value"), nil
	}); err != nil {
		t.Fatal(err)
	}
	deleted, err := db.DeleteBefore([]byte("d"), 2)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 3 {
		t.Fatalf("deleted %d keys, want 3", deleted)
	}
	var retained []string
	if err := db.ViewInRange("device", []byte(""), []byte("z"), func(key, _ []byte) error {
		retained = append(retained, string(key))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(retained, ",") != "d,e" {
		t.Fatalf("retained %v, want [d e]", retained)
	}
}

func TestBoltKeyValueDatabase_DeleteBeforeChunkingAndBoundary(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "boundary.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	keys := []string{"a", "b", "c", "cutoff", "cutoff_1", "z"}
	data := map[string]any{}
	for _, key := range keys {
		data[key] = "value"
	}
	if err := db.SetBatch("device", data, func(k string, _ any) ([]byte, []byte, error) {
		return []byte(k), []byte("value"), nil
	}); err != nil {
		t.Fatal(err)
	}
	// "cutoff" itself is below the prefix "cutoff_" and is removed; "cutoff_1" shares the
	// prefix and must be retained, mirroring a reading exactly at the cutoff timestamp.
	deleted, err := db.DeleteBefore([]byte("cutoff_"), 2)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 4 {
		t.Fatalf("deleted %d keys, want 4", deleted)
	}
	var retained []string
	if err := db.ViewInRange("device", []byte(""), []byte("z"), func(key, _ []byte) error {
		retained = append(retained, string(key))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(retained, ",") != "cutoff_1,z" {
		t.Fatalf("retained %v, want [cutoff_1 z]", retained)
	}
}

func TestBoltKeyValueDatabase_DeleteBeforeRejectsInvalidArguments(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "args.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.DeleteBefore(nil, 1); err == nil {
		t.Fatal("empty cutoff was accepted")
	}
	if _, err := db.DeleteBefore([]byte("z"), 0); err == nil {
		t.Fatal("zero chunk size was accepted")
	}
}

func TestBoltKeyValueDatabase_SnapshotSizeAndStream(t *testing.T) {
	path := filepath.Join(t.TempDir(), "snapshot.db")
	db, err := NewBoltKeyValueDatabase(path, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.SetBatch("device", map[string]any{"a": "one", "b": "two"}, func(k string, _ any) ([]byte, []byte, error) {
		return []byte(k), []byte(k + "-value"), nil
	}); err != nil {
		t.Fatal(err)
	}
	snapshot, err := db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.Size <= 0 {
		t.Fatalf("snapshot size = %d", snapshot.Size)
	}
	var buffer bytes.Buffer
	written, err := snapshot.WriteTo(&buffer)
	if err != nil {
		t.Fatal(err)
	}
	if written != snapshot.Size || int64(buffer.Len()) != snapshot.Size {
		t.Fatalf("wrote %d bytes for size %d (buffer %d)", written, snapshot.Size, buffer.Len())
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatalf("second close: %v", err)
	}

	// The stream is a complete bbolt file and can be reopened independently.
	copied := filepath.Join(t.TempDir(), "copied.db")
	if err := os.WriteFile(copied, buffer.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	copyDB, err := NewBoltKeyValueDatabase(copied, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = copyDB.Close() }()
	value, err := copyDB.Get([]byte("a"))
	if err != nil {
		t.Fatal(err)
	}
	if value != nil {
		t.Fatalf("root bucket unexpectedly contains %q", value)
	}
	var copiedValue string
	if err := copyDB.ViewInRange("device", []byte("a"), []byte("a"), func(_, data []byte) error {
		copiedValue = string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if copiedValue != "a-value" {
		t.Fatalf("copied value = %q", copiedValue)
	}
}

func TestBoltKeyValueDatabase_PruneFailureRollsBack(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "rollback.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.SetBatch("device", map[string]any{"a": 1, "b": 2}, func(k string, _ any) ([]byte, []byte, error) {
		return []byte(k), []byte("value"), nil
	}); err != nil {
		t.Fatal(err)
	}
	want := errors.New("predicate failed")
	if err := db.Prune(func(k []byte) (bool, error) {
		if string(k) == "b" {
			return false, want
		}
		return true, nil
	}); !errors.Is(err, want) {
		t.Fatalf("prune error = %v", err)
	}
	count := 0
	if err := db.ViewInRange("device", []byte("a"), []byte("b"), func(_, _ []byte) error { count++; return nil }); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("rollback retained %d keys, want 2", count)
	}
}

func TestBoltKeyValueDatabase_DeleteKey(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "kvtest")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := NewBoltKeyValueDatabase(dbPath, "test_bucket")
	if err != nil {
		t.Fatalf("Failed to create DB: %v", err)
	}
	defer func() { _ = db.Close() }()

	key := []byte("test-key")
	value := []byte("test-value")

	err = db.Set(key, value)
	if err != nil {
		t.Fatalf("Set failed: %v", err)
	}

	val, err := db.Get(key)
	if err != nil {
		t.Fatalf("Get failed: %v", err)
	}
	if string(val) != string(value) {
		t.Fatalf("Expected value %s, got %s", string(value), string(val))
	}

	err = db.DeleteKey(key)
	if err != nil {
		t.Fatalf("DeleteKey failed: %v", err)
	}

	val, err = db.Get(key)
	if err != nil {
		t.Fatalf("Get after delete failed: %v", err)
	}
	if val != nil {
		t.Fatalf("Expected nil value after deletion, got %s", string(val))
	}

	err = db.DeleteKey([]byte("non-existent-key"))
	if err != nil {
		t.Fatalf("DeleteKey with non-existent key failed: %v", err)
	}
}

func TestBoltKeyValueDatabase_GetAll(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "kvtest")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := NewBoltKeyValueDatabase(dbPath, "test_bucket")
	if err != nil {
		t.Fatalf("Failed to create DB: %v", err)
	}
	defer func() { _ = db.Close() }()

	data := map[string]string{
		"key1": "val1",
		"key2": "val2",
		"key3": "val3",
	}

	for k, v := range data {
		if err := db.Set([]byte(k), []byte(v)); err != nil {
			t.Fatalf("Set failed for %s: %v", k, err)
		}
	}

	foundData := make(map[string]string)
	err = db.GetAll(func(k, v []byte) error {
		foundData[string(k)] = string(v)
		return nil
	})
	if err != nil {
		t.Fatalf("GetAll failed: %v", err)
	}

	if len(foundData) != len(data) {
		t.Fatalf("Expected %d keys, got %d", len(data), len(foundData))
	}

	for k, v := range data {
		if foundData[k] != v {
			t.Errorf("Expected value %s for key %s, got %s", v, k, foundData[k])
		}
	}
}

func TestBoltKeyValueDatabase_Prune(t *testing.T) {
	tempDir, err := os.MkdirTemp("", "kvtest")
	if err != nil {
		t.Fatalf("Failed to create temp dir: %v", err)
	}
	defer os.RemoveAll(tempDir)

	dbPath := filepath.Join(tempDir, "test.db")
	db, err := NewBoltKeyValueDatabase(dbPath, "test_bucket")
	if err != nil {
		t.Fatalf("Failed to create DB: %v", err)
	}
	defer func() { _ = db.Close() }()

	err = db.SetBatch("sub1", map[string]any{"k1": "v1", "k2": "v2"}, func(k string, v any) ([]byte, []byte, error) {
		return []byte(k), []byte(v.(string)), nil
	})
	if err != nil {
		t.Fatalf("SetBatch failed: %v", err)
	}

	err = db.Prune(func(key []byte) (bool, error) {
		if string(key) == "k1" {
			return true, nil
		}
		return false, nil
	})
	if err != nil {
		t.Fatalf("Prune failed: %v", err)
	}

	exists, err := db.HasDataInRange("sub1", []byte("k1"), []byte("k1"))
	if err != nil {
		t.Fatalf("HasDataInRange failed: %v", err)
	}
	if exists {
		t.Errorf("Expected k1 to be pruned from sub1, but it still exists")
	}

	exists, err = db.HasDataInRange("sub1", []byte("k2"), []byte("k2"))
	if err != nil {
		t.Fatalf("HasDataInRange failed for k2: %v", err)
	}
	if !exists {
		t.Errorf("Expected k2 to still exist in sub1")
	}
}

func TestInitializationFailureReleasesDatabase(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "test.db")
	if db, err := NewBoltKeyValueDatabase(filename, ""); err == nil {
		_ = db.Close()
		t.Fatal("empty bucket name should fail initialization")
	}
	db, err := NewBoltKeyValueDatabase(filename, "valid")
	if err != nil {
		t.Fatalf("failed initialization did not release database lock: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

// Synthetic database created with Bolt v1.3.1 before the driver replacement.
func copyLegacyBoltFixture(t *testing.T) string {
	t.Helper()
	const data = "H4sIAAAAAAAA/+zdvWoUURQH8LOTL4yJpBRswhRWEVSsAqKgCD6DSNjduQlDvmRnNySELXwSCx/AJ7Cx9wUsLK2MlViL2Rs/AgEDxhX392v+98K9M2fZ+pyJbDrn0buFo+Lb4v5oPxO/ms05l7PI+frz+y+XPnTeBAAAAAAAAAAAAAAAAAAAAHBurZxn9f9PnTpfnDp/cv/F3bdXP1759OqCywUAAAAAAAAAAAAAAAAAAID/0kk//9KY6wAAAAAAAAAAAAAAAAAAAIBJdvJ9/2LMdQAAAAAAAAAAAAAAAAAAAMAkm85Z/DQBYDki5iNiISJaEXE9n7sXEVtpo909uLGZDvJqr701SM2gc+usNxTHzxhZiojFPG0g399O/V7dvXP7Yn8mAAAAAAAAAAAAAAAAAAAA/NNmchYxdZytiLgZEbMRMcz7lxExFxHP8/5aK+Jy7ubv9OpqI5319NO9//MR8eD7rcc767tPDss6pbTWrqpeappytcxzAaq0V3dTuVKu9+q0U20drO20t1O5Wj6q9/uDXlrOB4ZPR4vmd2tYjIiHP+YPjG4flnV1/nevlGn/2W6TmnL1cDjsp6a/1hl0N1N/+g/9OwAAAAAAAAAAAAAAAAAAAEyK2ZxL+fv/Rd5Pja0iAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAPj7vgYAAP//83mKIQAAAgA="
	r, err := gzip.NewReader(base64.NewDecoder(base64.StdEncoding, strings.NewReader(data)))
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	decoded, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	filename := filepath.Join(t.TempDir(), "legacy.db")
	if err := os.WriteFile(filename, decoded, 0600); err != nil {
		t.Fatal(err)
	}
	return filename
}

func TestBoltKeyValueDatabase_LegacyReadWriteReopen(t *testing.T) {
	filename := copyLegacyBoltFixture(t)
	for pass := 0; pass < 2; pass++ {
		db, err := NewBoltKeyValueDatabase(filename, "test_bucket")
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = db.Close() })
		value, err := db.Get([]byte("legacy-key"))
		if err != nil || string(value) != "legacy-value" {
			t.Fatalf("legacy root value: %q, %v", value, err)
		}
		found := false
		err = db.ViewInRange("sub1", []byte("legacy-metric"), []byte("legacy-metric"), func(k, v []byte) error {
			found = string(k) == "legacy-metric" && string(v) == "42"
			return nil
		})
		if err != nil || !found {
			t.Fatalf("legacy nested value: found=%v, err=%v", found, err)
		}
		if pass == 0 {
			if err := db.Set([]byte("new-key"), []byte("new-value")); err != nil {
				t.Fatal(err)
			}
			if err := db.SetBatch("sub1", map[string]any{"new-metric": "43"}, func(k string, v any) ([]byte, []byte, error) {
				return []byte(k), []byte(v.(string)), nil
			}); err != nil {
				t.Fatal(err)
			}
		} else {
			v, err := db.Get([]byte("new-key"))
			if err != nil || string(v) != "new-value" {
				t.Fatalf("new root value after reopen: %q, %v", v, err)
			}
			foundNew := false
			err = db.ViewInRange("sub1", []byte("new-metric"), []byte("new-metric"), func(k, v []byte) error {
				foundNew = string(k) == "new-metric" && string(v) == "43"
				return nil
			})
			if err != nil || !foundNew {
				t.Fatalf("new nested value after reopen: found=%v, err=%v", foundNew, err)
			}
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestBoltKeyValueDatabase_WriteBatchAndNestedReads(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "batch.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	entries := []BatchEntry{
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x00, 0x01}, Value: []byte("cold")},
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x00, 0x02}, Value: []byte("warm")},
		{Bucket: "device", SubBucket: "humidity", Key: []byte{0x00, 0x02}, Value: []byte("dry")},
		{Bucket: "device", Key: []byte("legacy"), Value: []byte("v1")},
	}
	if err := db.WriteBatch(entries); err != nil {
		t.Fatal(err)
	}

	var nested []string
	if err := db.ViewNestedRanges("device", []string{"humidity", "temperature", "missing"}, []byte{0x00, 0x01}, []byte{0x00, 0x02}, func(subBucket string, key, value []byte) error {
		nested = append(nested, subBucket+":"+string(key)+"="+string(value))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(nested) != 3 || nested[0] != "humidity:\x00\x02=dry" ||
		nested[1] != "temperature:\x00\x01=cold" || nested[2] != "temperature:\x00\x02=warm" {
		t.Fatalf("nested ranges = %q", nested)
	}

	// A missing device bucket remains distinguishable from a missing expose.
	if err := db.ViewNestedRanges("missing-device", []string{"temperature"}, []byte{0x00}, []byte{0xff}, func(string, []byte, []byte) error {
		return nil
	}); err == nil {
		t.Fatal("missing device bucket returned nil error")
	}

	var buckets []string
	if err := db.ViewBucketNames(func(name string) error {
		buckets = append(buckets, name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(buckets) != 1 || buckets[0] != "device" {
		t.Fatalf("bucket names = %v, want [device]", buckets)
	}

	var legacy []byte
	if err := db.ViewInRange("device", []byte("legacy"), []byte("legacy"), func(_, value []byte) error {
		legacy = append([]byte(nil), value...)
		return nil
	}); err != nil || string(legacy) != "v1" {
		t.Fatalf("legacy value = %q, %v", legacy, err)
	}
}

func TestBoltKeyValueDatabase_DeleteNestedBeforeKeepsDirectKeys(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "nested-prune.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	entries := []BatchEntry{
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x01}, Value: []byte("old")},
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x03}, Value: []byte("keep")},
		{Bucket: "device", Key: []byte("legacy"), Value: []byte("keep-direct")},
	}
	if err := db.WriteBatch(entries); err != nil {
		t.Fatal(err)
	}

	deleted, err := db.DeleteNestedBefore([]byte{0x03}, 1)
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1", deleted)
	}
	var retained string
	if err := db.ViewNestedRanges("device", []string{"temperature"}, []byte{0x00}, []byte{0xff}, func(_ string, key, value []byte) error {
		retained += string(key) + "=" + string(value) + ";"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if retained != "\x03=keep;" {
		t.Fatalf("retained nested values = %q", retained)
	}
	var direct []byte
	if err := db.ViewInRange("device", []byte("legacy"), []byte("legacy"), func(_, value []byte) error {
		direct = append([]byte(nil), value...)
		return nil
	}); err != nil || string(direct) != "keep-direct" {
		t.Fatalf("direct key = %q, %v", direct, err)
	}
}

func TestBoltKeyValueDatabase_DeleteNestedBeforeRejectsInvalidArguments(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "nested-args.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := db.DeleteNestedBefore(nil, 1); err == nil {
		t.Fatal("empty cutoff was accepted")
	}
	if _, err := db.DeleteNestedBefore([]byte{1}, 0); err == nil {
		t.Fatal("zero chunk size was accepted")
	}
}

func TestBoltKeyValueDatabase_NestedBucketNamesAndFirstKeys(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "nested-names.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	entries := []BatchEntry{
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x02}, Value: []byte("b")},
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x01}, Value: []byte("a")},
		{Bucket: "device", SubBucket: "humidity", Key: []byte{0x05}, Value: []byte("c")},
		{Bucket: "device", Key: []byte("direct"), Value: []byte("d")},
	}
	if err := db.WriteBatch(entries); err != nil {
		t.Fatal(err)
	}
	var names []string
	if err := db.ViewNestedBucketNames("device", func(name string) error {
		names = append(names, name)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "humidity" || names[1] != "temperature" {
		t.Fatalf("nested names = %v", names)
	}
	firsts := make(map[string]string)
	if err := db.ViewNestedFirstKeys("device", func(name string, key []byte) error {
		firsts[name] = string(key)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if firsts["temperature"] != "\x01" || firsts["humidity"] != "\x05" {
		t.Fatalf("first keys = %v", firsts)
	}
}

func TestBoltKeyValueDatabase_DeleteNestedBeforeFilteredSkipsBuckets(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "nested-filter.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	entries := []BatchEntry{
		{Bucket: "device", SubBucket: "temperature", Key: []byte{0x01}, Value: []byte("old-raw")},
		{Bucket: "device", SubBucket: "\x00r1m\x00temperature", Key: []byte{0x01}, Value: []byte("old-rollup")},
	}
	if err := db.WriteBatch(entries); err != nil {
		t.Fatal(err)
	}
	deleted, err := db.DeleteNestedBeforeFiltered([]byte{0x02}, 10, func(name string) bool {
		return len(name) > 0 && name[0] == 0
	})
	if err != nil {
		t.Fatal(err)
	}
	if deleted != 1 {
		t.Fatalf("deleted = %d, want 1 raw row", deleted)
	}
	var retained []string
	if err := db.ViewNestedRanges("device", []string{"\x00r1m\x00temperature"}, []byte{0x00}, []byte{0xff}, func(_ string, key, value []byte) error {
		retained = append(retained, string(value))
		return nil
	}); err != nil || len(retained) != 1 || retained[0] != "old-rollup" {
		t.Fatalf("rollup row = %v, %v", retained, err)
	}
}

func TestBoltKeyValueDatabase_CompactReclaimsSpaceAndPreservesData(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "compact.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	payload := bytes.Repeat([]byte("x"), 1024)
	for i := 0; i < 2_000; i++ {
		key := []byte(fmt.Sprintf("key-%04d", i))
		if err := db.Set(key, payload); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 1_999; i++ {
		if err := db.DeleteKey([]byte(fmt.Sprintf("key-%04d", i))); err != nil {
			t.Fatal(err)
		}
	}

	result, err := db.Compact()
	if err != nil {
		t.Fatal(err)
	}
	if result.After >= result.Before {
		t.Fatalf("compaction did not shrink the file: %d -> %d", result.Before, result.After)
	}
	value, err := db.Get([]byte("key-1999"))
	if err != nil || !bytes.Equal(value, payload) {
		t.Fatalf("retained value = %d bytes, %v", len(value), err)
	}
	if err := db.Set([]byte("after-compact"), []byte("ok")); err != nil {
		t.Fatalf("write after compaction: %v", err)
	}
	if value, err := db.Get([]byte("after-compact")); err != nil || string(value) != "ok" {
		t.Fatalf("read after compaction = %q, %v", value, err)
	}
}

// waitForCompactingGate proves a compaction goroutine reached the snapshot gate before
// the test makes its negative assertion.
func waitForCompactingGate(t *testing.T, db *BoltKeyValueDatabase) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		db.snapshotMu.Lock()
		compacting := db.compacting
		db.snapshotMu.Unlock()
		if compacting {
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("compaction did not reach the snapshot gate")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestBoltKeyValueDatabase_CompactWaitsForSnapshot(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "compact-snapshot.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	snapshot, err := db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, compactErr := db.Compact()
		done <- compactErr
	}()
	waitForCompactingGate(t, db.(*BoltKeyValueDatabase))
	select {
	case err := <-done:
		t.Fatalf("compaction completed while a snapshot was open: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("compaction did not resume after the snapshot closed")
	}
}

func TestBoltKeyValueDatabase_CompactDoesNotBlockReadsWhileSnapshotOpen(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "compact-progress.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	// Grow the file and free pages before the snapshot so the concurrent write below does
	// not need bbolt's mmap growth path, which itself waits for read transactions.
	payload := bytes.Repeat([]byte("x"), 1024)
	for i := 0; i < 500; i++ {
		if err := db.Set([]byte(fmt.Sprintf("grow-%03d", i)), payload); err != nil {
			t.Fatal(err)
		}
	}
	for i := 0; i < 500; i++ {
		if err := db.DeleteKey([]byte(fmt.Sprintf("grow-%03d", i))); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, err := db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, compactErr := db.Compact()
		done <- compactErr
	}()
	// Compact must wait for the snapshot without making ordinary reads/writes queue behind
	// a writer-preferring lock.
	waitForCompactingGate(t, db.(*BoltKeyValueDatabase))
	read := make(chan error, 1)
	go func() {
		_, getErr := db.Get([]byte("key"))
		read <- getErr
	}()
	select {
	case err := <-read:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("read blocked while compaction waited for a snapshot")
	}
	write := make(chan error, 1)
	go func() { write <- db.Set([]byte("key"), []byte("during-wait")) }()
	select {
	case err := <-write:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(500 * time.Millisecond):
		t.Fatal("write blocked while compaction waited for a snapshot")
	}

	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("compaction did not resume after the snapshot closed")
	}
}

func TestBoltKeyValueDatabase_CompactReturnsBusyForStalledSnapshot(t *testing.T) {
	oldWait := compactSnapshotWait
	compactSnapshotWait = 20 * time.Millisecond
	defer func() { compactSnapshotWait = oldWait }()

	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "compact-busy.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	snapshot, err := db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Compact(); !errors.Is(err, ErrDatabaseBusy) {
		t.Fatalf("Compact with a stalled snapshot = %v, want %v", err, ErrDatabaseBusy)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Compact(); err != nil {
		t.Fatalf("Compact after the snapshot closed: %v", err)
	}
}

func TestBoltKeyValueDatabase_ReopensUnavailableHandle(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "reopen.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	boltDB := db.(*BoltKeyValueDatabase)
	boltDB.mu.Lock()
	if err := boltDB.db.Close(); err != nil {
		boltDB.mu.Unlock()
		t.Fatal(err)
	}
	boltDB.db = nil
	boltDB.mu.Unlock()

	if err := db.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatalf("operation did not reopen the unavailable handle: %v", err)
	}
	if value, err := db.Get([]byte("key")); err != nil || string(value) != "value" {
		t.Fatalf("read after lazy reopen = %q, %v", value, err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestBoltKeyValueDatabase_CloseReturnsBusyForStalledSnapshot(t *testing.T) {
	oldWait := closeSnapshotWait
	closeSnapshotWait = 20 * time.Millisecond
	defer func() { closeSnapshotWait = oldWait }()

	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "close-busy.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := db.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); !errors.Is(err, ErrDatabaseBusy) {
		t.Fatalf("Close with a stalled snapshot = %v, want %v", err, ErrDatabaseBusy)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("Close after the snapshot closed: %v", err)
	}
}

func TestBoltKeyValueDatabase_OperationsAfterCloseAreRejected(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "closed.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Set([]byte("key"), []byte("value")); !errors.Is(err, errDatabaseClosed) {
		t.Fatalf("Set after Close = %v, want %v", err, errDatabaseClosed)
	}
	if _, err := db.Get([]byte("key")); !errors.Is(err, errDatabaseClosed) {
		t.Fatalf("Get after Close = %v, want %v", err, errDatabaseClosed)
	}
	if _, err := db.Snapshot(); !errors.Is(err, errDatabaseClosed) {
		t.Fatalf("Snapshot after Close = %v, want %v", err, errDatabaseClosed)
	}
	if _, err := db.Compact(); !errors.Is(err, errDatabaseClosed) {
		t.Fatalf("Compact after Close = %v, want %v", err, errDatabaseClosed)
	}
}

func TestBoltKeyValueDatabaseApplyBatchIsAtomic(t *testing.T) {
	db, err := NewBoltKeyValueDatabase(filepath.Join(t.TempDir(), "apply-batch.db"), "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if err := db.Set([]byte("old"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	err = db.ApplyBatch([]KeyValueEntry{{Key: []byte("new"), Value: []byte("next")}, {Key: nil, Value: []byte("bad")}}, [][]byte{[]byte("old")})
	if err == nil {
		t.Fatal("invalid batch entry accepted")
	}
	if old, err := db.Get([]byte("old")); err != nil || string(old) != "value" {
		t.Fatalf("failed batch deleted old key: %q err=%v", old, err)
	}
	if next, err := db.Get([]byte("new")); err != nil || next != nil {
		t.Fatalf("failed batch wrote new key: %q err=%v", next, err)
	}
	if err := db.ApplyBatch([]KeyValueEntry{{Key: []byte("new"), Value: []byte("next")}}, [][]byte{[]byte("old")}); err != nil {
		t.Fatal(err)
	}
	if old, _ := db.Get([]byte("old")); old != nil {
		t.Fatalf("applied batch left deleted key: %q", old)
	}
	if next, err := db.Get([]byte("new")); err != nil || string(next) != "next" {
		t.Fatalf("applied batch missing new key: %q err=%v", next, err)
	}
}
