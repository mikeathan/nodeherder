package compaction_test

import (
	"bytes"
	"fmt"
	"node-herder/internal/storage/compaction"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDatabaseReclaimsFreedPages(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	data := make(map[string]any, 2000)
	for i := 0; i < 2000; i++ {
		data[fmt.Sprintf("%04d", i)] = bytes.Repeat([]byte("x"), 512)
	}
	if err := db.SetBatch("device", data, func(k string, _ any) ([]byte, []byte, error) {
		return []byte(k), bytes.Repeat([]byte("x"), 512), nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := db.DeleteBefore([]byte{0xff}, 500); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}

	result, err := compaction.Database(path)
	if err != nil {
		t.Fatal(err)
	}
	if result.Before != before.Size() {
		t.Fatalf("reported before %d, want %d", result.Before, before.Size())
	}
	if result.After >= result.Before {
		t.Fatalf("compaction did not shrink the file: %d -> %d", result.Before, result.After)
	}

	reopened, err := storage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	count := 0
	if err := reopened.ViewInRange("device", []byte(""), []byte{0xff}, func(_, _ []byte) error {
		count++
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("compacted database retained %d rows", count)
	}
}

func TestDatabaseRefusesLockedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "locked.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()

	_, err = compaction.Database(path)
	if err == nil {
		t.Fatal("compacted a locked database")
	}
	if !strings.Contains(err.Error(), "stop the backend") {
		t.Fatalf("error lacks the stop-the-backend hint: %v", err)
	}
	if _, statErr := os.Stat(path + ".compact-tmp"); !os.IsNotExist(statErr) {
		t.Fatal("left a temporary database after a locked failure")
	}
}

func TestDirectorySkipsRestoreRollbackCopies(t *testing.T) {
	dir := t.TempDir()
	old := filepath.Join(dir, ".restore-old-1")
	if err := os.MkdirAll(old, 0o755); err != nil {
		t.Fatal(err)
	}
	paths := []string{filepath.Join(dir, "settings.db"), filepath.Join(old, "settings.db")}
	for _, path := range paths {
		db, err := storage.NewBoltKeyValueDatabase(path, "root")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	before, err := os.Stat(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	results, err := compaction.Directory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || filepath.Base(results[0].Path) != "settings.db" || strings.Contains(results[0].Path, ".restore-") {
		t.Fatalf("compacted %+v, want only the live database", results)
	}
	after, err := os.Stat(paths[1])
	if err != nil {
		t.Fatal(err)
	}
	if !after.ModTime().Equal(before.ModTime()) {
		t.Fatal("rollback copy was modified")
	}
}

func TestDatabaseRefusesSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "settings.db")
	db, err := storage.NewBoltKeyValueDatabase(target, "root")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(t.TempDir(), "linked.db")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := compaction.Database(link); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("Database error = %v", err)
	}
}

func TestDirectoryHandlesNestedDatabasesAndLeftovers(t *testing.T) {
	dir := t.TempDir()
	nested := filepath.Join(dir, "device-providers")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(dir, "settings.db"), filepath.Join(nested, "integrations.db")} {
		db, err := storage.NewBoltKeyValueDatabase(path, "root")
		if err != nil {
			t.Fatal(err)
		}
		if err := db.Set([]byte("key"), bytes.Repeat([]byte("y"), 4096)); err != nil {
			t.Fatal(err)
		}
		if err := db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// A crashed earlier run leaves a temporary file; it must be replaced, not reused.
	if err := os.WriteFile(filepath.Join(dir, "settings.db.compact-tmp"), []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	results, err := compaction.Directory(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("compacted %d databases, want 2", len(results))
	}
	for _, result := range results {
		if result.After > result.Before {
			t.Fatalf("%s grew: %d -> %d", result.Path, result.Before, result.After)
		}
	}
}
