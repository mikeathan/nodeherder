package repository_test

import (
	"node-herder/models/devices"
	"node-herder/repository"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// newFileRepoDevice builds a device with one numeric expose holding temperature.
func newFileRepoDevice(t *testing.T, id, name string, temperature float64) *devices.Device {
	t.Helper()
	device, err := devices.CreateNewDevice(id, name, "mqtt", nil, map[string]interface{}{
		"id":          id,
		"temperature": temperature,
		"last_seen":   "2026-12-09T10:00:00Z",
	})
	if err != nil {
		t.Fatalf("create device: %v", err)
	}
	return device
}

func openFileRepo(t *testing.T, filename string) *repository.FileDeviceRepo {
	t.Helper()
	repo, err := repository.NewFileDeviceRepoFromFile(filename, repository.WithDeviceFlushInterval(time.Hour))
	if err != nil {
		t.Fatalf("open file device repo: %v", err)
	}
	return repo
}

func TestFileDeviceRepoRestartRoundTrip(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")

	repo := openFileRepo(t, filename)
	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()

	loaded, err := reopened.FindDevice("0x1")
	if err != nil {
		t.Fatalf("find restored device: %v", err)
	}
	if loaded.GetAvailability() != devices.UnknownAvailability {
		t.Fatalf("restored availability = %q, want unknown (never persisted online)", loaded.GetAvailability())
	}
	if loaded.LastSeen != "2026-12-09T10:00:00Z" {
		t.Fatalf("restored last_seen = %q, want pre-shutdown value", loaded.LastSeen)
	}
	expose, ok := loaded.GetExpose("temperature")
	if !ok {
		t.Fatal("restored device missing temperature expose")
	}
	if got, want := expose.GetData(), 21.5; got != want {
		t.Fatalf("restored temperature = %v, want %v", got, want)
	}
}

func TestFileDeviceRepoLatestSnapshotWins(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)

	device := newFileRepoDevice(t, "0x1", "Test Area 2", 20.0)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store first: %v", err)
	}
	device = newFileRepoDevice(t, "0x1", "Test Area 2", 22.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store second: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	loaded, err := reopened.FindDevice("0x1")
	if err != nil {
		t.Fatalf("find restored device: %v", err)
	}
	expose, _ := loaded.GetExpose("temperature")
	if got := expose.GetData(); got != 22.5 {
		t.Fatalf("restored temperature = %v, want latest coalesced 22.5", got)
	}
}

func TestFileDeviceRepoRemoveTombstonesPendingWrite(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)

	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := repo.Remove("0x1"); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	if _, err := reopened.FindDevice("0x1"); err == nil {
		t.Fatal("removed device reappeared after restart")
	}
}

func TestFileDeviceRepoSkipsCorruptRecord(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)
	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	kvdb, err := storage.NewBoltKeyValueDatabase(filename, "devices")
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if err := kvdb.Set([]byte("0xbad"), []byte("not json")); err != nil {
		t.Fatalf("seed corrupt record: %v", err)
	}
	if err := kvdb.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	if _, err := reopened.FindDevice("0x1"); err != nil {
		t.Fatalf("valid device should load beside corrupt record: %v", err)
	}
	if _, err := reopened.FindDevice("0xbad"); err == nil {
		t.Fatal("corrupt record should be skipped, not served")
	}
}

func TestFileDeviceRepoFlushFailureDoesNotBreakStore(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// Storing after close still updates memory (the lane must never fail on disk)
	// while the failed flush is counted rather than returned.
	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store after close returned error: %v", err)
	}
	if _, err := repo.FindDevice("0x1"); err != nil {
		t.Fatalf("in-memory store after close: %v", err)
	}
	if err := repo.FlushPending(); err == nil {
		t.Fatal("flush against closed db should report an error")
	}
	if repo.FlushFailures() == 0 {
		t.Fatal("flush failure should be counted")
	}
}

func TestFileDeviceRepoUnopenableDatabaseFailsFast(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "blocker")
	if err := os.WriteFile(blocker, []byte("not a dir"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := repository.NewFileDeviceRepoFromFile(filepath.Join(blocker, "devices.db")); err == nil {
		t.Fatal("unopenable devices.db should fail fast (spec 102 AC-11)")
	}
}

func TestFileDeviceRepoStoreNilRejected(t *testing.T) {
	repo := openFileRepo(t, filepath.Join(t.TempDir(), "devices.db"))
	defer func() { _ = repo.Close() }()
	if _, err := repo.Store("0x1", nil); err == nil {
		t.Fatal("Store(nil) should error")
	}
	if _, err := repo.FindDevice("0x1"); err == nil {
		t.Fatal("nil device must not be inserted into the in-memory map")
	}
}

func TestFileDeviceRepoSkipsSemanticallyCorruptRecords(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)
	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	kvdb, err := storage.NewBoltKeyValueDatabase(filename, "devices")
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	// JSON null, an id/key mismatch, and a record with no expose map are all
	// syntactically valid JSON but semantically corrupt ghost devices.
	for key, value := range map[string]string{
		"0xnull":      "null",
		"0xmismatch":  `{"id":"0xother","friendly_name":"Ghost","exposes":{}}`,
		"0xempty":     `{"id":"0xempty","friendly_name":"Ghost"}`,
		"0xnilentity": `{"id":"0xnilentity","friendly_name":"Ghost","exposes":{"temperature":null}}`,
		"0xnildata":   `{"id":"0xnildata","friendly_name":"Ghost","exposes":{"temperature":{"name":"temperature","data":null}}}`,
		"0xnoexposes": `{"id":"0xnoexposes","friendly_name":"Ghost","exposes":{}}`,
		"0xbadname":   `{"id":"0xbadname","friendly_name":"Ghost","exposes":{"temperature":{"name":"humidity","data":1}}}`,
	} {
		if err := kvdb.Set([]byte(key), []byte(value)); err != nil {
			t.Fatalf("seed corrupt record %s: %v", key, err)
		}
	}
	if err := kvdb.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	if _, err := reopened.FindDevice("0x1"); err != nil {
		t.Fatalf("valid device should load: %v", err)
	}
	for _, key := range []string{"0xnull", "0xmismatch", "0xother", "0xempty", "0xnilentity", "0xnoexposes", "0xbadname"} {
		if _, err := reopened.FindDevice(key); err == nil {
			t.Fatalf("semantically corrupt record %s should be skipped", key)
		}
	}
	// A null data value is how never-reported exposes legitimately marshal;
	// the record loads with an allocated (empty) EntityData holder.
	repaired, err := reopened.FindDevice("0xnildata")
	if err != nil {
		t.Fatalf("nil-data record should load repaired: %v", err)
	}
	expose, ok := repaired.GetExpose("temperature")
	if !ok || expose.Data == nil {
		t.Fatalf("repaired expose = %+v ok=%v, want allocated Data", expose, ok)
	}
}

func TestFileDeviceRepoReloadsNilValuedExpose(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)

	// Placeholder shape: expose exists, value never reported (nil).
	entity, err := devices.CreateEntityFromExpose(devices.BridgeExpose{
		Type: "numeric", Access: devices.ReadBridgeAccessMode, Name: "power", Property: "power",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	device := devices.NewDevice("0x1")
	device.FriendlyName = "Plug"
	device.Exposes["power"] = entity
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	loaded, err := reopened.FindDevice("0x1")
	if err != nil {
		t.Fatalf("nil-valued device should reload, not be skipped: %v", err)
	}
	expose, ok := loaded.GetExpose("power")
	if !ok || expose.Data == nil {
		t.Fatalf("reloaded expose = %+v ok=%v, want allocated Data holder", expose, ok)
	}
	if got := expose.GetData(); got != nil {
		t.Fatalf("reloaded expose value = %v, want nil (never reported)", got)
	}
}

// Concurrent flushes (ticker vs backup Snapshot) racing Store/Remove must
// never resurrect a removed device or deadlock (review M4; run with -race).
func TestFileDeviceRepoConcurrentFlushStoreRemove(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)
	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)

	var wg sync.WaitGroup
	for worker := 0; worker < 4; worker++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				_, _ = repo.Store("0x1", device)
				_ = repo.FlushPending()
				snapshot, err := repo.Snapshot()
				if err == nil {
					_ = snapshot.Close()
				}
				_ = repo.Remove("0x1")
				_ = repo.FlushPending()
			}
		}()
	}
	wg.Wait()

	// Final serialized remove: after this the device must stay deleted.
	if err := repo.Remove("0x1"); err != nil {
		t.Fatalf("final remove: %v", err)
	}
	if err := repo.FlushPending(); err != nil {
		t.Fatalf("final flush: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	if _, err := reopened.FindDevice("0x1"); err == nil {
		t.Fatal("removed device reappeared after concurrent flush/remove and restart")
	}
}

func TestFileDeviceRepoCompactFlushesAndPreservesDevices(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)
	device := newFileRepoDevice(t, "0x1", "Test Area 2", 21.5)
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Compact(); err != nil {
		t.Fatalf("Compact: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatal(err)
	}
	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	if _, err := reopened.FindDevice("0x1"); err != nil {
		t.Fatalf("device after compact = %v", err)
	}
}

func TestFileDeviceRepoFirmwareSnapshotRoundTrip(t *testing.T) {
	filename := filepath.Join(t.TempDir(), "devices.db")
	repo := openFileRepo(t, filename)

	device := newFileRepoDevice(t, "0xfw", "Firmware Light", 21.5)
	device.ApplyBridgeFirmware(true, "Acme", "Bulb")
	available := true
	device.SetFirmwareCheck(devices.FirmwareCheck{
		Status: devices.FirmwareCheckStatusIdle, CheckedAt: "2026-12-29T10:05:00Z", UpdateAvailable: &available,
		Source: "https://example.test/fw.ota", ReleaseNotes: "Fixes something",
	})
	if _, changed := device.MergeFirmwareReport(map[string]any{
		"state": "available", "installed_version": "1.0.0", "latest_version": "1.1.0",
	}, time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)); !changed {
		t.Fatal("expected firmware report change")
	}
	if _, err := repo.Store("0xfw", device); err != nil {
		t.Fatalf("store: %v", err)
	}
	if err := repo.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened := openFileRepo(t, filename)
	defer func() { _ = reopened.Close() }()
	loaded, err := reopened.FindDevice("0xfw")
	if err != nil {
		t.Fatalf("find restored device: %v", err)
	}
	summary := loaded.GetFirmware()
	if summary == nil || summary.Version != devices.FirmwareSchemaVersion || !summary.OTASupported ||
		summary.Manufacturer != "Acme" || summary.Model != "Bulb" || summary.State != devices.FirmwareStateAvailable ||
		summary.InstalledVersion != "1.0.0" || summary.LatestVersion != "1.1.0" ||
		summary.ReportReceivedAt != "2026-12-29T10:00:00Z" || summary.Check == nil ||
		summary.Check.UpdateAvailable == nil || !*summary.Check.UpdateAvailable ||
		summary.Check.Source != "https://example.test/fw.ota" || summary.Check.ReleaseNotes != "Fixes something" {
		t.Fatalf("restored firmware summary = %+v", summary)
	}

	// A legacy snapshot saved before this feature remains readable as unknown.
	legacy := newFileRepoDevice(t, "0xold", "Legacy Light", 19.0)
	if _, err := reopened.Store("0xold", legacy); err != nil {
		t.Fatalf("store legacy: %v", err)
	}
	old, err := reopened.FindDevice("0xold")
	if err != nil {
		t.Fatalf("find legacy: %v", err)
	}
	if old.GetFirmware() != nil {
		t.Fatalf("legacy device fabricated firmware: %+v", old.GetFirmware())
	}
}
