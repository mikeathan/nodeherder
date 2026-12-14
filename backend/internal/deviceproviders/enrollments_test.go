package deviceproviders

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/google/uuid"
	"node-herder/repository"
	"node-herder/utils/storage"
)

func TestEnrollmentRepositoryBackupAndIsolation(t *testing.T) {
	keys := repository.IntegrationKeyring{ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))}}
	dir := t.TempDir()
	r, err := OpenEnrollments(dir, keys)
	if err != nil {
		t.Fatal(err)
	}
	item := Enrollment{ID: uuid.NewString(), Provider: "esphome", Address: "192.168.50.160", Port: 6053, Credential: "private-test-credential", PhysicalID: "private-device-identity"}
	if err := r.Save(item); err != nil {
		t.Fatal(err)
	}
	duplicate := item
	duplicate.ID = uuid.NewString()
	duplicate.Address = "::ffff:192.168.50.160"
	if err := r.Save(duplicate); err == nil {
		t.Fatal("duplicate endpoint accepted")
	}
	items, err := r.List()
	if err != nil || len(items) != 1 || items[0].Credential != item.Credential {
		t.Fatalf("list: %+v %v", items, err)
	}
	public, err := json.Marshal(items)
	if err != nil || bytes.Contains(public, []byte(item.Credential)) || bytes.Contains(public, []byte(item.PhysicalID)) {
		t.Fatal("private enrollment data exposed in JSON")
	}
	var backup bytes.Buffer
	if err := r.Backup(&backup); err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(backup.Bytes(), []byte(item.Credential)) || bytes.Contains(backup.Bytes(), []byte(item.PhysicalID)) {
		t.Fatal("private enrollment data stored unencrypted")
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	restore := t.TempDir()
	if err := os.MkdirAll(filepath.Join(restore, "device-providers"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restore, "device-providers", "integrations.db"), backup.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	wrong := repository.IntegrationKeyring{ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{8}, 32))}}
	if invalid, err := OpenEnrollments(restore, wrong); err == nil {
		_ = invalid.Close()
		t.Fatal("wrong key accepted")
	}
	restored, err := OpenEnrollments(restore, keys)
	if err != nil {
		t.Fatal(err)
	}
	defer restored.Close()
	items, err = restored.List()
	if err != nil || len(items) != 1 || items[0].Credential != item.Credential {
		t.Fatalf("restore: %+v %v", items, err)
	}
	if err := restored.Delete(item.ID); err != nil {
		t.Fatal(err)
	}
	items, err = restored.List()
	if err != nil || len(items) != 0 {
		t.Fatalf("delete: %+v %v", items, err)
	}
}

func TestEnrollmentRepositoryCompactPreservesEnrollments(t *testing.T) {
	keys := repository.IntegrationKeyring{ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))}}
	dir := t.TempDir()
	r, err := OpenEnrollments(dir, keys)
	if err != nil {
		t.Fatal(err)
	}
	item := Enrollment{ID: uuid.NewString(), Provider: "esphome", Name: "Compact fixture", Address: "192.168.50.162", Port: 6053, Credential: "private-test-credential", PhysicalID: "private-device-identity"}
	if err := r.Save(item); err != nil {
		t.Fatal(err)
	}
	result, err := r.Compact()
	if err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if result.Before < result.After || result.After <= 0 {
		t.Fatalf("compact result = %+v", result)
	}
	items, err := r.List()
	if err != nil || len(items) != 1 || items[0].Credential != item.Credential || items[0].PhysicalID != item.PhysicalID {
		t.Fatalf("list after compact = %+v, %v", items, err)
	}
	if err := r.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := OpenEnrollments(dir, keys)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	items, err = reopened.List()
	if err != nil || len(items) != 1 || items[0].Credential != item.Credential {
		t.Fatalf("reopened list = %+v, %v", items, err)
	}
}

func TestEnrollmentRepositoryRejectsUnsupportedRecordVersion(t *testing.T) {
	keys := repository.IntegrationKeyring{ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))}}
	r, err := OpenEnrollments(t.TempDir(), keys)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := r.Close(); err != nil {
			t.Errorf("close enrollment repository: %v", err)
		}
	})

	id := uuid.NewString()
	if err := r.storage.Update(func(tx *repository.IntegrationTx) error {
		return tx.Put("instances", id, enrollmentRecord{
			Version:  enrollmentRecordVersion + 1,
			ID:       id,
			Provider: "esphome",
			Address:  "192.168.50.161",
			Port:     6053,
		})
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.List(); err == nil {
		t.Fatal("a record from a newer schema was accepted")
	}
}

func TestEnrollmentRepositoryCloseRetriesAfterBusy(t *testing.T) {
	keys := repository.IntegrationKeyring{ActiveKeyID: "test", Keys: map[string]string{"test": base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32))}}
	r, err := OpenEnrollments(t.TempDir(), keys)
	if err != nil {
		t.Fatal(err)
	}
	snapshot, err := r.Snapshot()
	if err != nil {
		t.Fatal(err)
	}
	// An open backup snapshot keeps Close busy until the bounded drain window
	// expires. The failed close must remain retryable.
	if err := r.Close(); !errors.Is(err, storage.ErrDatabaseBusy) {
		t.Fatalf("busy close = %v, want ErrDatabaseBusy", err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("retry close: %v", err)
	}
	if err := r.Close(); err != nil {
		t.Fatalf("idempotent close: %v", err)
	}
}
