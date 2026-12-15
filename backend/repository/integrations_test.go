package repository

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	bolt "go.etcd.io/bbolt"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testIntegrationKeys(id string) IntegrationKeyring {
	return IntegrationKeyring{ActiveKeyID: id, Keys: map[string]string{"a": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{1}, 32)), "b": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{2}, 32))}}
}
func TestIntegrationRepository(t *testing.T) {
	dir := t.TempDir()
	r, e := OpenIntegrationRepository(dir, testIntegrationKeys("a"))
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.Update(func(tx *IntegrationTx) error {
		return tx.Put("instances", "one", map[string]string{"postcode": "PRIVATE_POSTCODE"})
	}); e != nil {
		t.Fatal(e)
	}
	if e = r.Update(func(tx *IntegrationTx) error {
		if e := tx.Put("instances", "two", map[string]string{"secret": "hidden"}); e != nil {
			return e
		}
		return errors.New("abort")
	}); e == nil {
		t.Fatal("no rollback")
	}
	e = r.View(func(tx *IntegrationTx) error {
		var v map[string]string
		ok, e := tx.Get("instances", "two", &v)
		if ok {
			t.Fatal("rollback leaked")
		}
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	var backup bytes.Buffer
	if e = r.Backup(&backup); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(backup.Bytes(), []byte("PRIVATE_POSTCODE")) {
		t.Fatal("plaintext backup")
	}
	if e = r.Close(); e != nil {
		t.Fatal(e)
	}
	r, e = OpenIntegrationRepository(dir, testIntegrationKeys("b"))
	if e != nil {
		t.Fatal(e)
	}
	if n, e := r.Rotate(1); e != nil || n != 1 {
		t.Fatal(n, e)
	}
	r.Close()
	keys := testIntegrationKeys("b")
	delete(keys.Keys, "a")
	r, e = OpenIntegrationRepository(dir, keys)
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	if e = r.View(func(tx *IntegrationTx) error {
		var v map[string]string
		ok, e := tx.Get("instances", "one", &v)
		if !ok || v["postcode"] != "PRIVATE_POSTCODE" {
			t.Fatal("restart lost record")
		}
		return e
	}); e != nil {
		t.Fatal(e)
	}
	restore := t.TempDir()
	if e = os.WriteFile(filepath.Join(restore, "integrations.db"), backup.Bytes(), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e = OpenIntegrationRepository(restore, keys); e == nil {
		t.Fatal("missing old key accepted")
	}
}
func TestIntegrationRepositorySchemaAndAAD(t *testing.T) {
	dir := t.TempDir()
	r, e := OpenIntegrationRepository(dir, testIntegrationKeys("a"))
	if e != nil {
		t.Fatal(e)
	}
	if e = r.Update(func(tx *IntegrationTx) error { return tx.Put("instances", "one", map[string]string{"token": "secret"}) }); e != nil {
		t.Fatal(e)
	}
	if e = r.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("instances"))
		return b.Put([]byte("two"), b.Get([]byte("one")))
	}); e != nil {
		t.Fatal(e)
	}
	if e = r.View(func(tx *IntegrationTx) error { var v any; _, e := tx.Get("instances", "two", &v); return e }); e == nil {
		t.Fatal("record relocation accepted")
	}
	r.Close()
	newer := t.TempDir()
	db, e := bolt.Open(filepath.Join(newer, "integrations.db"), 0600, nil)
	if e != nil {
		t.Fatal(e)
	}
	e = db.Update(func(tx *bolt.Tx) error {
		b, e := tx.CreateBucket([]byte("metadata"))
		if e != nil {
			return e
		}
		return b.Put([]byte("schema"), []byte("99"))
	})
	db.Close()
	if e != nil {
		t.Fatal(e)
	}
	if _, e = OpenIntegrationRepository(newer, testIntegrationKeys("a")); e == nil {
		t.Fatal("new schema accepted")
	}
}

func TestIntegrationRepositoryCompactPreservesDataAndDrainsSnapshots(t *testing.T) {
	dir := t.TempDir()
	keys := testIntegrationKeys("a")
	r, err := OpenIntegrationRepository(dir, keys)
	if err != nil {
		t.Fatal(err)
	}
	large := map[string]string{"token": string(bytes.Repeat([]byte("p"), 32*1024))}
	if err := r.Update(func(tx *IntegrationTx) error { return tx.Put("instances", "one", large) }); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(func(tx *IntegrationTx) error {
		return tx.Put("instances", "one", map[string]string{"postcode": "PRIVATE_POSTCODE"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(func(tx *IntegrationTx) error { return tx.Put("instances", "two", large) }); err != nil {
		t.Fatal(err)
	}
	if err := r.Update(func(tx *IntegrationTx) error { return tx.Delete("instances", "two") }); err != nil {
		t.Fatal(err)
	}

	previousWait := integrationCompactSnapshotWait
	integrationCompactSnapshotWait = 20 * time.Millisecond
	t.Cleanup(func() { integrationCompactSnapshotWait = previousWait })

	snapshot, err := r.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.Compact(); !errors.Is(err, storage.ErrDatabaseBusy) {
		t.Fatalf("compact with open snapshot = %v, want busy", err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}

	// Ordinary readers and writers continue around the swap; race checks cover the gate.
	done := make(chan error, 1)
	go func() {
		for i := 0; i < 50; i++ {
			if err := r.View(func(tx *IntegrationTx) error {
				var value map[string]string
				_, err := tx.Get("instances", "one", &value)
				return err
			}); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	result, err := r.Compact()
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("concurrent view: %v", err)
	}
	if result.Before <= result.After || result.After <= 0 {
		t.Fatalf("compaction result = %+v, want shrinking regular file", result)
	}
	if filepath.Clean(result.Path) != filepath.Join(dir, "integrations.db") {
		t.Fatalf("compacted path = %q", result.Path)
	}

	var value map[string]string
	if err := r.View(func(tx *IntegrationTx) error {
		ok, err := tx.Get("instances", "one", &value)
		if !ok && err == nil {
			return errors.New("missing record")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if value["postcode"] != "PRIVATE_POSTCODE" {
		t.Fatalf("record after compact = %+v", value)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Compact(); !errors.Is(err, ErrIntegrationDatabaseClosed) {
		t.Fatalf("compact after close = %v, want closed", err)
	}
	reopened, err := OpenIntegrationRepository(dir, keys)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	if err := reopened.View(func(tx *IntegrationTx) error {
		var got map[string]string
		ok, err := tx.Get("instances", "one", &got)
		if !ok && err == nil {
			return errors.New("missing reopened record")
		}
		if got["postcode"] != "PRIVATE_POSTCODE" {
			return errors.New("changed reopened record")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestIntegrationRepositoryPreservesOpaqueNumbers(t *testing.T) {
	r, e := OpenIntegrationRepository(t.TempDir(), testIntegrationKeys("a"))
	if e != nil {
		t.Fatal(e)
	}
	defer r.Close()
	input := map[string]any{"state": map[string]any{"opaque": json.Number("9007199254740993")}}
	if e = r.Update(func(tx *IntegrationTx) error { return tx.Put("operations", "opaque", input) }); e != nil {
		t.Fatal(e)
	}
	if e = r.View(func(tx *IntegrationTx) error {
		var decoded map[string]any
		if _, e := tx.Get("operations", "opaque", &decoded); e != nil {
			return e
		}
		n, ok := decoded["state"].(map[string]any)["opaque"].(json.Number)
		if !ok || n.String() != "9007199254740993" {
			t.Fatal("opaque number rounded", n)
		}
		return nil
	}); e != nil {
		t.Fatal(e)
	}
}

func TestIntegrationRepositoryRecoversAfterFailedReopen(t *testing.T) {
	dir := t.TempDir()
	r, err := OpenIntegrationRepository(dir, testIntegrationKeys("a"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if err := r.Update(func(tx *IntegrationTx) error {
		return tx.Put("instances", "one", map[string]string{"postcode": "RECOVERED"})
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "integrations.db")
	// Simulate a compaction swap whose post-swap reopen failed and left db nil.
	r.mu.Lock()
	if err := r.db.Close(); err != nil {
		r.mu.Unlock()
		t.Fatal(err)
	}
	r.db = nil
	r.mu.Unlock()

	// Hold the bbolt file lock so the lazy reopen fails, then release it and
	// prove a later ordinary operation recovers without restarting the hub.
	blocker, err := bolt.Open(path, 0600, &bolt.Options{Timeout: time.Second})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.View(func(tx *IntegrationTx) error { return nil }); err == nil {
		_ = blocker.Close()
		t.Fatal("view succeeded while reopen was blocked")
	}
	if err := blocker.Close(); err != nil {
		t.Fatal(err)
	}
	var got map[string]string
	if err := r.View(func(tx *IntegrationTx) error {
		ok, err := tx.Get("instances", "one", &got)
		if !ok && err == nil {
			return errors.New("missing recovered record")
		}
		return err
	}); err != nil {
		t.Fatalf("recovered view: %v", err)
	}
	if got["postcode"] != "RECOVERED" {
		t.Fatalf("recovered record = %+v", got)
	}
	snapshot, err := r.Snapshot()
	if err != nil {
		t.Fatalf("recovered snapshot: %v", err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
}
