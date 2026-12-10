package backup

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"node-herder/models/devices"
	"node-herder/repository"
	"node-herder/utils/storage"
)

func createSourceDB(t *testing.T) (string, storage.Snapshotter) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "source.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "root")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set([]byte("key"), []byte("value")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return path, db
}

func mustReadFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func readArchive(t *testing.T, raw []byte) (Manifest, map[string][]byte) {
	t.Helper()
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	reader := tar.NewReader(gz)
	var manifest Manifest
	entries := map[string][]byte{}
	first := true
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(reader)
		if err != nil {
			t.Fatal(err)
		}
		if first {
			first = false
			if header.Name != "manifest.json" {
				t.Fatalf("first entry = %q, want manifest.json", header.Name)
			}
			if err := json.Unmarshal(data, &manifest); err != nil {
				t.Fatal(err)
			}
			continue
		}
		entries[header.Name] = data
	}
	return manifest, entries
}

func TestOfflineArchiveRoundTrip(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	path := filepath.Join(dataDir, "settings.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "settings")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set([]byte("device_settings"), []byte(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(configRoot, "automations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "automations", "a.json"), []byte(`{"id":"a"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	archive, err := Offline("2.2.0", dataDir, configRoot, nil)
	if err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "offline.tar.gz")
	file, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	if err := archive.StreamTo(file); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	archive.Close()

	if err := os.RemoveAll(dataDir); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(configRoot); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(archivePath, RestoreOptions{DataDir: dataDir, ConfigRoot: configRoot}); err != nil {
		t.Fatal(err)
	}
	restored, err := storage.NewBoltKeyValueDatabase(filepath.Join(dataDir, "settings.db"), "settings")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	value, err := restored.Get([]byte("device_settings"))
	if err != nil || string(value) != `{"ok":true}` {
		t.Fatalf("restored settings = %q, %v", value, err)
	}
	if got := mustReadFile(t, filepath.Join(configRoot, "automations", "a.json")); got != `{"id":"a"}` {
		t.Fatalf("restored config = %q", got)
	}
}

func TestServiceWritesManifestSnapshotsAndConfig(t *testing.T) {
	configRoot := t.TempDir()
	if err := os.MkdirAll(filepath.Join(configRoot, "automations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "automations", "a.json"), []byte(`{"id":"a"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	revoked := filepath.Join(t.TempDir(), "revoked-sessions.json")
	if err := os.WriteFile(revoked, []byte(`["session"]`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, snapshotter := createSourceDB(t)
	service := NewService("2.2.0", configRoot,
		Source{Name: "settings.db", Snapshotter: snapshotter},
		Source{Name: "revoked-sessions.json", File: revoked},
	)
	archive, err := service.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := archive.StreamTo(&raw); err != nil {
		t.Fatal(err)
	}
	archive.Close()

	manifest, entries := readArchive(t, raw.Bytes())
	if manifest.ArchiveVersion != ArchiveVersion || manifest.AppVersion != "2.2.0" || manifest.IncludeKeys {
		t.Fatalf("manifest = %+v", manifest)
	}
	if _, ok := entries["data/settings.db"]; !ok {
		t.Fatal("missing database snapshot")
	}
	if string(entries["data/revoked-sessions.json"]) != `["session"]` {
		t.Fatalf("revoked sessions = %q", entries["data/revoked-sessions.json"])
	}
	if string(entries["configs/automations/a.json"]) != `{"id":"a"}` {
		t.Fatalf("config = %q", entries["configs/automations/a.json"])
	}

	// The snapshot is a complete bbolt database.
	copied := filepath.Join(t.TempDir(), "copied.db")
	if err := os.WriteFile(copied, entries["data/settings.db"], 0o600); err != nil {
		t.Fatal(err)
	}
	db, err := storage.NewBoltKeyValueDatabase(copied, "root")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	value, err := db.Get([]byte("key"))
	if err != nil || string(value) != "value" {
		t.Fatalf("snapshot value = %q, %v", value, err)
	}
}

// Spec 106: automation recipes live under DATA_DIR/automations and ride live
// backups as data/automations/*.json entries (marker kept, temp files skipped).
func TestServiceIncludesAutomationsDirectorySource(t *testing.T) {
	automationsDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(automationsDir, "dial.json"), []byte(`{"id":"dial"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(automationsDir, ".migrated"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(automationsDir, ".automation-123.tmp"), []byte("partial"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, snapshotter := createSourceDB(t)
	service := NewService("test", t.TempDir(),
		Source{Name: "settings.db", Snapshotter: snapshotter},
		Source{Name: "automations", File: automationsDir, Optional: true},
	)
	archive, err := service.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := archive.StreamTo(&raw); err != nil {
		t.Fatal(err)
	}
	archive.Close()

	manifest, entries := readArchive(t, raw.Bytes())
	if string(entries["data/automations/dial.json"]) != `{"id":"dial"}` {
		t.Fatalf("automations entry = %q (entries %v)", entries["data/automations/dial.json"], keysOf(entries))
	}
	if _, ok := entries["data/automations/.migrated"]; !ok {
		t.Fatalf("migration marker missing from backup (entries %v)", keysOf(entries))
	}
	if _, ok := entries["data/automations/.automation-123.tmp"]; ok {
		t.Fatal("atomic-write temp file leaked into backup")
	}
	found := false
	for _, source := range manifest.Sources {
		if source == "automations" {
			found = true
		}
	}
	if !found {
		t.Fatalf("manifest sources = %v, want automations listed", manifest.Sources)
	}
}

func TestServiceIsBusyUntilClosed(t *testing.T) {
	_, snapshotter := createSourceDB(t)
	service := NewService("test", t.TempDir(), Source{Name: "settings.db", Snapshotter: snapshotter})
	first, err := service.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Prepare(); !errors.Is(err, ErrBusy) {
		t.Fatalf("second Prepare = %v, want ErrBusy", err)
	}
	first.Close()
	if second, err := service.Prepare(); err != nil {
		t.Fatalf("Prepare after Close = %v", err)
	} else {
		second.Close()
	}
}

type failingSnapshotter struct{ err error }

func (f failingSnapshotter) Snapshot() (storage.Snapshot, error) { return storage.Snapshot{}, f.err }

func TestServiceReleasesLockAfterPreparationFailure(t *testing.T) {
	want := errors.New("snapshot failed")
	service := NewService("test", t.TempDir(), Source{Name: "settings.db", Snapshotter: failingSnapshotter{err: want}})
	if _, err := service.Prepare(); !errors.Is(err, want) {
		t.Fatalf("Prepare error = %v", err)
	}
	// Replace the failure with a working source using a fresh service contract: the lock is
	// released, so a second Prepare reports the same source failure rather than ErrBusy.
	if _, err := service.Prepare(); errors.Is(err, ErrBusy) {
		t.Fatal("failed preparation kept the busy lock")
	}
}

func TestServiceRejectsTraversalSourceName(t *testing.T) {
	service := NewService("test", t.TempDir(), Source{Name: "../escape.db", Snapshotter: failingSnapshotter{}})
	if _, err := service.Prepare(); err == nil || !strings.Contains(err.Error(), "invalid archive source name") {
		t.Fatalf("Prepare error = %v", err)
	}
}

// TestOfflineExcludesBackupsDir proves scheduled/staged archives under
// DATA_DIR/backups are never swallowed into offline archives (review M2).
func TestOfflineExcludesBackupsDir(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	path := filepath.Join(dataDir, "settings.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "settings")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Set([]byte("k"), []byte("v")); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	backupsDir := filepath.Join(dataDir, "backups")
	if err := os.MkdirAll(backupsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"staged-restore.tar.gz", "nodeherder-backup-test.tar.gz"} {
		if err := os.WriteFile(filepath.Join(backupsDir, name), []byte("archive-bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
	}

	archive, err := Offline("test", dataDir, configRoot, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer archive.Close()
	var buf bytes.Buffer
	if err := archive.StreamTo(&buf); err != nil {
		t.Fatal(err)
	}
	_, entries := readArchive(t, buf.Bytes())
	for name := range entries {
		if strings.HasPrefix(name, "data/backups/") {
			t.Fatalf("offline archive must exclude backups subtree, found %q", name)
		}
	}
	if _, ok := entries["data/settings.db"]; !ok {
		t.Fatalf("offline archive missing data/settings.db; entries = %v", keysOf(entries))
	}
}

// TestValidateArchiveRejectsTrailingGzipPadding proves the post-tar gzip drain
// is capped: a padded second member cannot force unbounded decompression.
func TestValidateArchiveRejectsTrailingGzipPadding(t *testing.T) {
	valid := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion},
		map[string][]byte{"data/settings.db": []byte("db")})
	raw, err := os.ReadFile(valid)
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	buf.Write(raw)
	padding := gzip.NewWriter(&buf)
	if _, err := padding.Write(make([]byte, 8192)); err != nil {
		t.Fatal(err)
	}
	if err := padding.Close(); err != nil {
		t.Fatal(err)
	}
	paddedPath := filepath.Join(t.TempDir(), "padded.tar.gz")
	if err := os.WriteFile(paddedPath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}

	previous := maxGzipDrainBytes
	maxGzipDrainBytes = 1024
	defer func() { maxGzipDrainBytes = previous }()

	if _, _, err := ValidateArchive(paddedPath); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("ValidateArchive(padded) error = %v, want drain-cap rejection", err)
	}
}

func TestOfflineSkipsTransientsAndRefusesSymlinkEscape(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	path := filepath.Join(dataDir, "metrics.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dataDir, ".restore-old-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, ".restore-old-1", "metrics.db"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "revoked-sessions.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}

	archive, err := Offline("test", dataDir, configRoot, nil)
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := archive.StreamTo(&raw); err != nil {
		t.Fatal(err)
	}
	archive.Close()
	_, entries := readArchive(t, raw.Bytes())
	if _, ok := entries["data/metrics.db"]; !ok {
		t.Fatal("missing metrics database")
	}
	for name := range entries {
		if strings.Contains(name, ".restore-old-") {
			t.Fatalf("archived transient %q", name)
		}
	}

	outside := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(outside, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(configRoot, "escape.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := Offline("test", dataDir, configRoot, nil); err == nil || !strings.Contains(err.Error(), "points outside") {
		t.Fatalf("Offline error = %v", err)
	}
}

func TestOfflineIncludesManagedKeysWhenRequested(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	keyDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(keyDir, "integration-keyring.json"), []byte(`{"active_key_id":"a"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataDir, "revoked-sessions.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	archive, err := Offline("test", dataDir, configRoot, map[string]string{"keys/integration": keyDir})
	if err != nil {
		t.Fatal(err)
	}
	var raw bytes.Buffer
	if err := archive.StreamTo(&raw); err != nil {
		t.Fatal(err)
	}
	archive.Close()
	manifest, entries := readArchive(t, raw.Bytes())
	if !manifest.IncludeKeys {
		t.Fatal("manifest does not record key inclusion")
	}
	if string(entries["keys/integration/integration-keyring.json"]) != `{"active_key_id":"a"}` {
		t.Fatalf("key entry = %q", entries["keys/integration/integration-keyring.json"])
	}
}

func TestOfflineMissingManagedKeyDirectory(t *testing.T) {
	dataDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "revoked-sessions.json"), []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := Offline("test", dataDir, t.TempDir(), map[string]string{
		"keys/integration": filepath.Join(t.TempDir(), "missing"),
	})
	if err == nil || !strings.Contains(err.Error(), "managed key directory") {
		t.Fatalf("Offline error = %v", err)
	}
}

func TestRestoreValidatesManifestBeforeCreatingStaging(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := filepath.Join(t.TempDir(), "configs")
	archive := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion}, map[string][]byte{
		"data/settings.json": []byte("x"),
	})
	// Rewrite the archive with a data entry first so the manifest is not the first entry.
	source, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(source)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: "data/settings.json", Mode: 0o600, Size: 1, Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	manifestRaw, _ := json.Marshal(Manifest{ArchiveVersion: ArchiveVersion})
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifestRaw)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(manifestRaw); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := source.Close(); err != nil {
		t.Fatal(err)
	}

	if _, err := Restore(archive, RestoreOptions{DataDir: dataDir, ConfigRoot: configRoot}); err == nil {
		t.Fatal("archive without a first manifest was accepted")
	}
	if _, err := os.Stat(configRoot); !os.IsNotExist(err) {
		t.Fatal("configuration directory was created before manifest validation")
	}
	for _, dir := range []string{dataDir} {
		matches, _ := filepath.Glob(filepath.Join(dir, ".restore-staging-*"))
		if len(matches) != 0 {
			t.Fatalf("staging directory left behind: %v", matches)
		}
	}
}

func TestOfflineRefusesRunningDatabase(t *testing.T) {
	dataDir := t.TempDir()
	path := filepath.Join(dataDir, "metrics.db")
	db, err := storage.NewBoltKeyValueDatabase(path, "metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	if _, err := Offline("test", dataDir, t.TempDir(), nil); err == nil || !strings.Contains(err.Error(), "stop the backend") {
		t.Fatalf("Offline error = %v", err)
	}
}

func writeCustomArchive(t *testing.T, manifest Manifest, entries map[string][]byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "custom.tar.gz")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	manifestRaw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(manifestRaw)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(manifestRaw); err != nil {
		t.Fatal(err)
	}
	for name, data := range entries {
		if strings.HasSuffix(name, "/") {
			if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Typeflag: tar.TypeDir}); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRestoreSwapsContentsAndKeepsRollback(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	if err := os.WriteFile(filepath.Join(dataDir, "old-settings.json"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configRoot, "old-config.json"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	archive := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion, AppVersion: "test"}, map[string][]byte{
		"data/settings.json":         []byte("new-settings"),
		"configs/automations/a.json": []byte(`{"id":"a"}`),
	})

	result, err := Restore(archive, RestoreOptions{DataDir: dataDir, ConfigRoot: configRoot})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, filepath.Join(dataDir, "settings.json")); got != "new-settings" {
		t.Fatalf("restored data = %q", got)
	}
	if got := mustReadFile(t, filepath.Join(configRoot, "automations", "a.json")); got != `{"id":"a"}` {
		t.Fatalf("restored config = %q", got)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "old-settings.json")); !os.IsNotExist(err) {
		t.Fatal("old data entry remains in place")
	}
	if result.DataRollback == "" || result.ConfigRollback == "" {
		t.Fatalf("rollback paths = %+v", result)
	}
	if got := mustReadFile(t, filepath.Join(result.DataRollback, "old-settings.json")); got != "old" {
		t.Fatalf("rollback data = %q", got)
	}
	for _, dir := range []string{dataDir, configRoot} {
		matches, _ := filepath.Glob(filepath.Join(dir, ".restore-staging-*"))
		if len(matches) != 0 {
			t.Fatalf("staging directory left behind: %v", matches)
		}
	}
}

// TestLiveArchiveIncludesDevicesDBAndRestoresUnknown proves spec 102 AC-10:
// a live archive carries data/devices.db and restoring it into an empty data
// dir yields devices the file repo loads as unknown (never online).
func TestLiveArchiveIncludesDevicesDBAndRestoresUnknown(t *testing.T) {
	repoDir := t.TempDir()
	devicesRepo, err := repository.NewFileDeviceRepoFromFile(filepath.Join(repoDir, "devices.db"))
	if err != nil {
		t.Fatal(err)
	}
	device, err := devices.CreateNewDevice("0x1", "Test Area 2", "mqtt", nil, map[string]interface{}{
		"id":          "0x1",
		"temperature": 21.5,
		"last_seen":   "2026-12-09T10:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := devicesRepo.Store("0x1", device); err != nil {
		t.Fatal(err)
	}

	service := NewService("test", t.TempDir(), Source{Name: "devices.db", Snapshotter: devicesRepo})
	archive, err := service.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := archive.StreamTo(&buf); err != nil {
		t.Fatal(err)
	}
	archive.Close()
	if err := devicesRepo.Close(); err != nil {
		t.Fatal(err)
	}

	_, entries := readArchive(t, buf.Bytes())
	if _, ok := entries["data/devices.db"]; !ok {
		t.Fatalf("archive missing data/devices.db; entries = %v", keysOf(entries))
	}

	archivePath := filepath.Join(t.TempDir(), "backup.tar.gz")
	if err := os.WriteFile(archivePath, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	if _, err := Restore(archivePath, RestoreOptions{DataDir: dataDir, ConfigRoot: t.TempDir()}); err != nil {
		t.Fatalf("restore: %v", err)
	}

	restored, err := repository.NewFileDeviceRepoFromFile(filepath.Join(dataDir, "devices.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = restored.Close() }()
	loaded, err := restored.FindDevice("0x1")
	if err != nil {
		t.Fatalf("restored device not loaded: %v", err)
	}
	if loaded.GetAvailability() != devices.UnknownAvailability {
		t.Fatalf("restored availability = %q, want unknown", loaded.GetAvailability())
	}
	expose, ok := loaded.GetExpose("temperature")
	if !ok || expose.GetData() != 21.5 {
		t.Fatalf("restored temperature = %v ok=%v, want 21.5", expose, ok)
	}
}

func keysOf(entries map[string][]byte) []string {
	keys := make([]string, 0, len(entries))
	for name := range entries {
		keys = append(keys, name)
	}
	return keys
}

// TestSwapContentsReverseRestoresOriginal covers the rollback primitive used
// when a post-swap restore step fails (spec 103 review M6): swapping forward
// then swapping the rollback dir back must restore the original tree.
func TestSwapContentsReverseRestoresOriginal(t *testing.T) {
	target := t.TempDir()
	stage := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "old.db"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stage, "new.db"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	rollback := filepath.Join(t.TempDir(), "rollback")

	if _, err := swapContents(target, stage, rollback); err != nil {
		t.Fatalf("forward swap: %v", err)
	}
	if got := mustReadFile(t, filepath.Join(target, "new.db")); got != "new" {
		t.Fatalf("after forward swap new.db = %q, want new", got)
	}

	if _, err := swapContents(target, rollback, stage); err != nil {
		t.Fatalf("reverse swap: %v", err)
	}
	if got := mustReadFile(t, filepath.Join(target, "old.db")); got != "old" {
		t.Fatalf("after rollback old.db = %q, want original restored", got)
	}
	if _, err := os.Stat(filepath.Join(target, "new.db")); !os.IsNotExist(err) {
		t.Fatalf("rolled-back new.db should be gone from target, stat err = %v", err)
	}
}

// TestSwapContentsEmptyStageLeavesTargetUntouched is the round-3 regression:
// with production topology (staging dir inside the target) an empty stage must
// report exchanged=false and leave original contents untouched, so Restore
// never records — and rollback never clears — a root that was never swapped.
func TestSwapContentsEmptyStageLeavesTargetUntouched(t *testing.T) {
	target := t.TempDir()
	if err := os.WriteFile(filepath.Join(target, "hub.json"), []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	stage, err := os.MkdirTemp(target, ".restore-staging-")
	if err != nil {
		t.Fatal(err)
	}
	rollback := filepath.Join(t.TempDir(), "rollback")

	exchanged, err := swapContents(target, stage, rollback)
	if err != nil {
		t.Fatal(err)
	}
	if exchanged {
		t.Fatal("empty stage must report exchanged=false")
	}
	if got := mustReadFile(t, filepath.Join(target, "hub.json")); got != "original" {
		t.Fatalf("hub.json = %q, want original untouched", got)
	}
	if _, err := os.Stat(rollback); !os.IsNotExist(err) {
		t.Fatalf("rollback dir should not be created for a no-op swap, stat err = %v", err)
	}
}

// TestRollbackSwappedRootsClearsEmptyOriginalRoot covers review New-M1(1):
// rolling back a swap onto an originally empty root (fresh hub) must clear the
// restored contents, not no-op on the empty recreated rollback dir.
func TestRollbackSwappedRootsClearsEmptyOriginalRoot(t *testing.T) {
	dataTarget := t.TempDir()
	dataStage := t.TempDir()
	configTarget := t.TempDir() // originally empty
	configStage := t.TempDir()
	dataRollback := filepath.Join(t.TempDir(), "data-rollback")
	configRollback := filepath.Join(t.TempDir(), "config-rollback")

	if err := os.WriteFile(filepath.Join(dataTarget, "old.db"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dataStage, "new.db"), []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configStage, "hub.json"), []byte("new-config"), 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := swapContents(dataTarget, dataStage, dataRollback); err != nil {
		t.Fatal(err)
	}
	if _, err := swapContents(configTarget, configStage, configRollback); err != nil {
		t.Fatal(err)
	}
	// Mirror Restore: an unused (empty) rollback dir is removed after swap.
	_ = os.Remove(configRollback)

	err := rollbackSwappedRoots([]swappedRoot{
		{target: dataTarget, stage: dataStage, rollback: dataRollback},
		{target: configTarget, stage: configStage, rollback: configRollback},
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := mustReadFile(t, filepath.Join(dataTarget, "old.db")); got != "old" {
		t.Fatalf("data rollback old.db = %q, want original", got)
	}
	if _, err := os.Stat(filepath.Join(dataTarget, "new.db")); !os.IsNotExist(err) {
		t.Fatalf("data new.db should be rolled back, stat err = %v", err)
	}
	entries, err := os.ReadDir(configTarget)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".restore-") {
			t.Fatalf("empty original config root still holds restored entry %q after rollback", entry.Name())
		}
	}
}

func TestValidateArchiveSharesRestoreSafetyRules(t *testing.T) {
	valid := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion, AppVersion: "3.2.0", CreatedAt: "2026-12-09T00:00:00Z"},
		map[string][]byte{"data/settings.db": []byte("db")})
	manifest, hasKeys, err := ValidateArchive(valid)
	if err != nil {
		t.Fatalf("ValidateArchive(valid) = %v", err)
	}
	if manifest.AppVersion != "3.2.0" || hasKeys {
		t.Fatalf("manifest = %+v hasKeys = %v, want app version and no keys", manifest, hasKeys)
	}

	withKeys := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion, IncludeKeys: true},
		map[string][]byte{"data/settings.db": []byte("db"), "keys/integration/secret": []byte("k")})
	manifest, hasKeys, err = ValidateArchive(withKeys)
	if err != nil {
		t.Fatalf("ValidateArchive(keyed) = %v", err)
	}
	if !manifest.IncludeKeys || !hasKeys {
		t.Fatalf("manifest = %+v hasKeys = %v, want key-bearing archive detected", manifest, hasKeys)
	}

	cases := []struct {
		name     string
		manifest Manifest
		entries  map[string][]byte
		match    string
	}{
		{name: "version", manifest: Manifest{ArchiveVersion: ArchiveVersion + 1}, entries: map[string][]byte{"data/a.json": []byte("x")}, match: "unsupported archive version"},
		{name: "traversal", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"data/../escape": []byte("x")}, match: "escapes the archive root"},
		{name: "no data", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"configs/a.json": []byte("x")}, match: "no data/ entries"},
		{name: "unsupported", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"other/a.json": []byte("x")}, match: "unsupported archive entry"},
		{name: "dir only data", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"data/": nil, "configs/a.json": []byte("x")}, match: "no data/ entries"},
		{name: "root file named data", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"data": []byte("x")}, match: "unsupported archive entry"},
		{name: "root file named configs", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"configs": []byte("x"), "data/a.json": []byte("x")}, match: "unsupported archive entry"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			archive := writeCustomArchive(t, tc.manifest, tc.entries)
			if _, _, err := ValidateArchive(archive); err == nil || !strings.Contains(err.Error(), tc.match) {
				t.Fatalf("ValidateArchive error = %v, want %q", err, tc.match)
			}
		})
	}
}

func TestRestoreRejectsInvalidArchivesWithoutMutation(t *testing.T) {
	cases := []struct {
		name     string
		manifest Manifest
		entries  map[string][]byte
		match    string
	}{
		{name: "version", manifest: Manifest{ArchiveVersion: ArchiveVersion + 1}, entries: map[string][]byte{"data/a.json": []byte("x")}, match: "unsupported archive version"},
		{name: "traversal", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"data/../escape": []byte("x")}, match: "escapes the archive root"},
		{name: "no data", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"configs/a.json": []byte("x")}, match: "no data/ entries"},
		{name: "reserved", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"data/.restore-old-x/a": []byte("x")}, match: "reserved restore name"},
		{name: "symlink", manifest: Manifest{ArchiveVersion: ArchiveVersion}, entries: map[string][]byte{"data/a.json": []byte("x")}, match: "unsupported entry type"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dataDir := t.TempDir()
			configRoot := t.TempDir()
			marker := filepath.Join(dataDir, "keep.json")
			if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
				t.Fatal(err)
			}
			var archive string
			if tc.name == "symlink" {
				archive = writeSymlinkArchive(t, tc.manifest)
			} else {
				archive = writeCustomArchive(t, tc.manifest, tc.entries)
			}
			if _, err := Restore(archive, RestoreOptions{DataDir: dataDir, ConfigRoot: configRoot}); err == nil || !strings.Contains(err.Error(), tc.match) {
				t.Fatalf("Restore error = %v, want %q", err, tc.match)
			}
			if got := mustReadFile(t, marker); got != "keep" {
				t.Fatalf("marker changed to %q", got)
			}
		})
	}
}

func writeSymlinkArchive(t *testing.T, manifest Manifest) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "symlink.tar.gz")
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	raw, _ := json.Marshal(manifest)
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(raw)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "data/link", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRestoreManagedKeys(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	keyDir := t.TempDir()
	archive := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion, IncludeKeys: true}, map[string][]byte{
		"data/settings.json":                        []byte("x"),
		"keys/integration/integration-keyring.json": []byte(`{"active_key_id":"a","keys":{}}`),
	})

	result, err := Restore(archive, RestoreOptions{
		DataDir:    dataDir,
		ConfigRoot: configRoot,
		KeyDirs:    map[string]string{"keys/integration": keyDir},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.KeysRestored {
		t.Fatal("keys were not reported as restored")
	}
	restored := filepath.Join(keyDir, "integration-keyring.json")
	info, err := os.Stat(restored)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("key mode = %o, want 600", info.Mode().Perm())
	}
	if got := mustReadFile(t, restored); got != `{"active_key_id":"a","keys":{}}` {
		t.Fatalf("key content = %q", got)
	}
}

func TestRestoreTruncatedArchiveLeavesContents(t *testing.T) {
	dataDir := t.TempDir()
	configRoot := t.TempDir()
	marker := filepath.Join(dataDir, "keep.json")
	if err := os.WriteFile(marker, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	full := writeCustomArchive(t, Manifest{ArchiveVersion: ArchiveVersion}, map[string][]byte{
		"data/settings.json": bytes.Repeat([]byte("x"), 4096),
	})
	raw, err := os.ReadFile(full)
	if err != nil {
		t.Fatal(err)
	}
	truncated := filepath.Join(t.TempDir(), "truncated.tar.gz")
	if err := os.WriteFile(truncated, raw[:len(raw)/2], 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(truncated, RestoreOptions{DataDir: dataDir, ConfigRoot: configRoot}); err == nil {
		t.Fatal("truncated archive was accepted")
	}
	if got := mustReadFile(t, marker); got != "keep" {
		t.Fatalf("marker changed to %q", got)
	}
}
