package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"node-herder/internal/backup"
	"node-herder/internal/deviceproviders"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// writeBootArchive builds a minimal valid spec-089 archive carrying one data
// file and one config file, for staged-restore boot tests.
func writeBootArchive(t *testing.T, path string) {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	manifest, err := json.Marshal(backup.Manifest{
		ArchiveVersion: backup.ArchiveVersion,
		AppVersion:     "test",
		CreatedAt:      "2026-12-09T00:00:00Z",
		Sources:        []string{"settings.db"},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeEntry := func(name string, data []byte) {
		t.Helper()
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writeEntry("manifest.json", manifest)
	writeEntry("data/settings.db", []byte("restored-db"))
	writeEntry("configs/hub.json", []byte("restored-config"))
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
}

func setupBootDirs(t *testing.T) (dataDir, configsDir string) {
	t.Helper()
	dataDir = t.TempDir()
	configsDir = t.TempDir()
	t.Setenv("DATA_DIR", dataDir)
	t.Setenv("CONFIGS_DIR", configsDir)
	// Managed keyring env must not point restore at host dirs during tests.
	t.Setenv("INTEGRATION_KEYRING_DIR", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", "")
	t.Setenv("INTEGRATION_KEYRING_FILE", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_FILE", "")
	return dataDir, configsDir
}

func TestApplyStagedRestoreSwapsContentsAndRemovesStagedFile(t *testing.T) {
	dataDir, configsDir := setupBootDirs(t)
	// A real bbolt file: Restore verifies existing databases are stopped/readable.
	oldDB, err := storage.NewBoltKeyValueDatabase(filepath.Join(dataDir, "settings.db"), "settings")
	if err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Set([]byte("key"), []byte("old-db")); err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}
	stagedPath := backup.StagedRestorePath(dataDir)
	writeBootArchive(t, stagedPath)

	applyStagedRestore()

	if got := mustReadBootFile(t, filepath.Join(dataDir, "settings.db")); got != "restored-db" {
		t.Fatalf("data/settings.db = %q, want restored contents", got)
	}
	if got := mustReadBootFile(t, filepath.Join(configsDir, "hub.json")); got != "restored-config" {
		t.Fatalf("configs/hub.json = %q, want restored contents", got)
	}
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("applied staged file should be gone, stat err = %v", err)
	}
	// Previous contents are kept for manual rollback.
	entries, err := os.ReadDir(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	foundRollback := false
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".restore-old-") {
			foundRollback = true
		}
	}
	if !foundRollback {
		t.Fatalf("expected a .restore-old-* rollback directory in %s", dataDir)
	}
}

// TestRunRestorePreservesStagedRestore covers spec 103 AC-13: a CLI restore
// takes precedence for its boot, but the browser-staged archive must survive
// (the data swap moves backups/ into the rollback tree) and apply next boot.
func TestRunRestorePreservesStagedRestore(t *testing.T) {
	dataDir, configsDir := setupBootDirs(t)
	oldDB, err := storage.NewBoltKeyValueDatabase(filepath.Join(dataDir, "settings.db"), "settings")
	if err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Set([]byte("key"), []byte("old-db")); err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}

	archivePath := filepath.Join(t.TempDir(), "cli-restore.tar.gz")
	writeBootArchive(t, archivePath)
	stagedPath := backup.StagedRestorePath(dataDir)
	writeBootArchive(t, stagedPath)
	stagedBefore, err := os.ReadFile(stagedPath)
	if err != nil {
		t.Fatal(err)
	}

	if code := runRestore(archivePath); code != 0 {
		t.Fatalf("runRestore code = %d, want 0", code)
	}

	if got := mustReadBootFile(t, filepath.Join(dataDir, "settings.db")); got != "restored-db" {
		t.Fatalf("CLI restore data = %q, want restored contents", got)
	}
	if got := mustReadBootFile(t, filepath.Join(configsDir, "hub.json")); got != "restored-config" {
		t.Fatalf("CLI restore config = %q, want restored contents", got)
	}
	stagedAfter, err := os.ReadFile(stagedPath)
	if err != nil {
		t.Fatalf("staged restore must survive CLI restore for the next boot: %v", err)
	}
	if string(stagedAfter) != string(stagedBefore) {
		t.Fatal("preserved staged archive content changed across CLI restore")
	}
}

// TestRunRestoreOfStagedFileItselfAppliesOnce covers review N2: CLI-restoring
// the staged archive's own path applies it now and must not stage it again.
func TestRunRestoreOfStagedFileItselfAppliesOnce(t *testing.T) {
	dataDir, _ := setupBootDirs(t)
	oldDB, err := storage.NewBoltKeyValueDatabase(filepath.Join(dataDir, "settings.db"), "settings")
	if err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Set([]byte("key"), []byte("old-db")); err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}
	stagedPath := backup.StagedRestorePath(dataDir)
	writeBootArchive(t, stagedPath)

	if code := runRestore(stagedPath); code != 0 {
		t.Fatalf("runRestore(staged) code = %d, want 0", code)
	}
	if got := mustReadBootFile(t, filepath.Join(dataDir, "settings.db")); got != "restored-db" {
		t.Fatalf("data/settings.db = %q, want restored contents applied", got)
	}
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("staged file must not remain at the boot path after CLI-applying it, stat err = %v", err)
	}
}

func TestApplyStagedRestoreFailureQuarantinesAndKeepsData(t *testing.T) {
	dataDir, _ := setupBootDirs(t)
	oldDB, err := storage.NewBoltKeyValueDatabase(filepath.Join(dataDir, "settings.db"), "settings")
	if err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Set([]byte("key"), []byte("old-db")); err != nil {
		t.Fatal(err)
	}
	if err := oldDB.Close(); err != nil {
		t.Fatal(err)
	}
	stagedPath := backup.StagedRestorePath(dataDir)
	if err := os.MkdirAll(filepath.Dir(stagedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedPath, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}

	applyStagedRestore()

	reopened, err := storage.NewBoltKeyValueDatabase(filepath.Join(dataDir, "settings.db"), "settings")
	if err != nil {
		t.Fatal(err)
	}
	value, err := reopened.Get([]byte("key"))
	if err != nil {
		t.Fatal(err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatal(err)
	}
	if string(value) != "old-db" {
		t.Fatalf("data/settings.db key = %q, want original untouched", value)
	}
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("failed staged file should be quarantined away, stat err = %v", err)
	}
	failed, err := filepath.Glob(filepath.Join(backup.BackupsDir(dataDir), backup.StagedRestoreFailedPrefix+"*.tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	if len(failed) != 1 {
		t.Fatalf("quarantined failed restores = %v, want exactly 1", failed)
	}
}

// TestApplyStagedRestoreFailureReturnsNonFatal documents spec 103 AC-11: a
// validation failure before any swap quarantines the file and startup
// continues (fatal is reserved for unrecoverable rollback failures).
func TestApplyStagedRestoreFailureReturnsNonFatal(t *testing.T) {
	dataDir, _ := setupBootDirs(t)
	stagedPath := backup.StagedRestorePath(dataDir)
	if err := os.MkdirAll(filepath.Dir(stagedPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedPath, []byte("not an archive"), 0o600); err != nil {
		t.Fatal(err)
	}

	if fatal := applyStagedRestore(); fatal {
		t.Fatal("pre-swap validation failure must be non-fatal (spec 103 AC-11)")
	}
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("failed staged file should be quarantined away, stat err = %v", err)
	}
}

func TestApplyStagedRestoreWithoutStagedFileIsNoOp(t *testing.T) {
	dataDir, _ := setupBootDirs(t)
	applyStagedRestore()
	if _, err := os.Stat(filepath.Join(dataDir, "settings.db")); !os.IsNotExist(err) {
		t.Fatalf("no-op boot restore should not create data, stat err = %v", err)
	}
}

func mustReadBootFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestBackupKeyDirsIncludeDefaultProviderKeyring(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	t.Setenv("APPDATA", config)
	t.Setenv("INTEGRATION_KEYRING_FILE", "")
	t.Setenv("INTEGRATION_KEYRING_DIR", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_FILE", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", "")

	directory, err := deviceproviders.DefaultDeviceProviderKeyringDir()
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := managedKeyDirs()
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs[backup.KeyDeviceProviderPrefix]; got != directory {
		t.Fatalf("managed dir = %q, want %q", got, directory)
	}
	dirs, err = backupKeyDirs()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := dirs[backup.KeyDeviceProviderPrefix]; ok {
		t.Fatal("an absent default keyring must not be scheduled for backup")
	}
	if err := os.MkdirAll(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(directory, "device-provider-keyring.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirs, err = backupKeyDirs()
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs[backup.KeyDeviceProviderPrefix]; got != directory {
		t.Fatalf("backup dir = %q, want %q", got, directory)
	}

	explicit := filepath.Join(config, "explicit")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", explicit)
	dirs, err = backupKeyDirs()
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs[backup.KeyDeviceProviderPrefix]; got != explicit {
		t.Fatalf("explicit dir = %q, want %q", got, explicit)
	}
}

func TestBackupKeyDirsMigratesLegacyProviderKeyring(t *testing.T) {
	config := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", config)
	t.Setenv("HOME", config)
	t.Setenv("APPDATA", config)
	t.Setenv("INTEGRATION_KEYRING_FILE", "")
	t.Setenv("INTEGRATION_KEYRING_DIR", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_FILE", "")
	t.Setenv("DEVICE_PROVIDER_KEYRING_DIR", "")

	directory, err := deviceproviders.DefaultDeviceProviderKeyringDir()
	if err != nil {
		t.Fatal(err)
	}
	legacy := filepath.Join(filepath.Dir(directory), "device-provider-keyring.json")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacy, []byte("legacy-key"), 0o600); err != nil {
		t.Fatal(err)
	}
	dirs, err := backupKeyDirs()
	if err != nil {
		t.Fatal(err)
	}
	if got := dirs[backup.KeyDeviceProviderPrefix]; got != directory {
		t.Fatalf("backup dir = %q, want %q", got, directory)
	}
	content, err := os.ReadFile(filepath.Join(directory, "device-provider-keyring.json"))
	if err != nil || string(content) != "legacy-key" {
		t.Fatalf("migrated keyring = %q, %v", content, err)
	}
	if _, err := os.Stat(legacy); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("legacy keyring was not removed after migration")
	}
}
