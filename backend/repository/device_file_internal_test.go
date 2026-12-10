package repository

import (
	"errors"
	"node-herder/models/devices"
	"node-herder/utils/storage"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// flakyKV is a storage.KeyValueDatabase double whose Set fails a programmed
// number of times before succeeding, to prove flush retry (spec 102 AC-06).
type flakyKV struct {
	storage.KeyValueDatabase

	mu       sync.Mutex
	failNext int
	data     map[string][]byte
}

func (f *flakyKV) Set(key, value []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failNext > 0 {
		f.failNext--
		return errors.New("transient write failure")
	}
	f.data[string(key)] = append([]byte(nil), value...)
	return nil
}

func (f *flakyKV) DeleteKey([]byte) error                     { return nil }
func (f *flakyKV) GetAll(func(key, value []byte) error) error { return nil }
func (f *flakyKV) Close() error                               { return nil }
func (f *flakyKV) Snapshot() (storage.Snapshot, error) {
	return storage.Snapshot{}, nil
}

func TestFileDeviceRepoFlushRetriesAfterTransientFailure(t *testing.T) {
	repo, err := NewFileDeviceRepoFromFile(filepath.Join(t.TempDir(), "devices.db"), WithDeviceFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Close(); err != nil {
		t.Fatal(err)
	}
	fake := &flakyKV{failNext: 1, data: map[string][]byte{}}
	repo.db = fake
	defer func() { _ = repo.Close() }()

	device, err := devices.CreateNewDevice("0x1", "Test Area 2", "mqtt", nil, map[string]interface{}{
		"id":          "0x1",
		"temperature": 21.5,
		"last_seen":   "2026-12-09T10:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Store("0x1", device); err != nil {
		t.Fatalf("store must not fail on persistence: %v", err)
	}

	if err := repo.FlushPending(); err == nil {
		t.Fatal("first flush against failing db should error")
	}
	if repo.FlushFailures() != 1 {
		t.Fatalf("FlushFailures = %d, want 1", repo.FlushFailures())
	}
	if err := repo.FlushPending(); err != nil {
		t.Fatalf("retry flush should succeed: %v", err)
	}
	fake.mu.Lock()
	defer fake.mu.Unlock()
	saved, ok := fake.data["0x1"]
	if !ok {
		t.Fatal("retried flush did not persist the snapshot")
	}
	if !strings.Contains(string(saved), "21.5") {
		t.Fatalf("persisted snapshot = %s, want temperature value", saved)
	}
}

// gateKV performs each DB op only after the test sends a token, so a test can
// intercept the exact window between the pending swap and the bbolt write
// (review M1 crash windows). Ops are recorded in order for assertions.
type gateKV struct {
	storage.KeyValueDatabase

	entered chan struct{}
	proceed chan struct{}
	mu      sync.Mutex
	data    map[string][]byte
	ops     []string
}

func (g *gateKV) Set(key, value []byte) error {
	g.entered <- struct{}{}
	<-g.proceed
	g.mu.Lock()
	defer g.mu.Unlock()
	g.data[string(key)] = append([]byte(nil), value...)
	g.ops = append(g.ops, "set:"+string(key))
	return nil
}

func (g *gateKV) DeleteKey(key []byte) error {
	g.entered <- struct{}{}
	<-g.proceed
	g.mu.Lock()
	defer g.mu.Unlock()
	g.ops = append(g.ops, "delete:"+string(key))
	return nil
}

func (g *gateKV) GetAll(func(key, value []byte) error) error { return nil }
func (g *gateKV) Close() error                               { return nil }
func (g *gateKV) Snapshot() (storage.Snapshot, error) {
	return storage.Snapshot{}, nil
}

func newGatedRepo(t *testing.T) (*FileDeviceRepo, *gateKV) {
	t.Helper()
	repo, err := NewFileDeviceRepoFromFile(filepath.Join(t.TempDir(), "devices.db"), WithDeviceFlushInterval(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if err := repo.db.Close(); err != nil {
		t.Fatal(err)
	}
	fake := &gateKV{
		entered: make(chan struct{}, 16),
		proceed: make(chan struct{}),
		data:    map[string][]byte{},
	}
	repo.db = fake
	return repo, fake
}

func waitGate(t *testing.T, fake *gateKV) {
	t.Helper()
	select {
	case <-fake.entered:
	case <-time.After(5 * time.Second):
		t.Fatal("flush never reached a database operation")
	}
}

func allowGate(fake *gateKV) { fake.proceed <- struct{}{} }

func makeRepoDevice(t *testing.T, id string, temperature float64) *devices.Device {
	t.Helper()
	device, err := devices.CreateNewDevice(id, "Test Area 2", "mqtt", nil, map[string]interface{}{
		"id":          id,
		"temperature": temperature,
		"last_seen":   "2026-12-09T10:00:00Z",
	})
	if err != nil {
		t.Fatal(err)
	}
	return device
}

// TestFileDeviceRepoRemoveDuringInFlightFlush covers review M1's commit
// window: the flush holds mu across its DB write, so a Remove that lands while
// the write is blocked must skip that write (the generation has changed).
func TestFileDeviceRepoRemoveDuringInFlightFlush(t *testing.T) {
	repo, fake := newGatedRepo(t)
	if _, err := repo.Store("0x1", makeRepoDevice(t, "0x1", 21.5)); err != nil {
		t.Fatal(err)
	}

	flushed := make(chan error, 1)
	go func() { flushed <- repo.FlushPending() }()
	waitGate(t, fake) // flush is inside Set, holding mu

	// Remove cannot take mu until the flush finishes; when it does, the
	// tombstone must be scheduled for the next flush.
	removeDone := make(chan error, 1)
	go func() { removeDone <- repo.Remove("0x1") }()
	allowGate(fake)
	if err := <-flushed; err != nil {
		t.Fatal(err)
	}
	if err := <-removeDone; err != nil {
		t.Fatal(err)
	}

	// Replay (crash before the next ticker): the tombstone must be applied.
	fake.mu.Lock()
	opsBeforeReplay := len(fake.ops)
	fake.mu.Unlock()
	replayDone := make(chan error, 1)
	go func() { replayDone <- repo.FlushPending() }()
	for {
		select {
		case <-fake.entered:
			allowGate(fake)
		case err := <-replayDone:
			if err != nil {
				t.Fatal(err)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			if !strings.Contains(strings.Join(fake.ops[opsBeforeReplay:], ","), "delete:0x1") {
				t.Fatalf("remove during in-flight flush must produce a delete on replay; replay ops = %v", fake.ops[opsBeforeReplay:])
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("replay flush did not finish")
		}
	}
}

// TestFileDeviceRepoReAddDuringInFlightFlush covers the symmetric M1 window:
// a re-add landing while a tombstone is inside DeleteKey must skip that delete
// and persist the re-added value on replay.
func TestFileDeviceRepoReAddDuringInFlightFlush(t *testing.T) {
	repo, fake := newGatedRepo(t)
	if err := repo.Remove("0x1"); err != nil {
		t.Fatal(err)
	}

	flushed := make(chan error, 1)
	go func() { flushed <- repo.FlushPending() }()
	waitGate(t, fake) // flush is inside DeleteKey, holding mu

	storeDone := make(chan error, 1)
	go func() {
		_, err := repo.Store("0x1", makeRepoDevice(t, "0x1", 22.5))
		storeDone <- err
	}()
	allowGate(fake)
	if err := <-flushed; err != nil {
		t.Fatal(err)
	}
	if err := <-storeDone; err != nil {
		t.Fatal(err)
	}

	// Replay: the re-added snapshot must be written, never deleted.
	fake.mu.Lock()
	opsBeforeReplay := len(fake.ops)
	fake.mu.Unlock()
	replayDone := make(chan error, 1)
	go func() { replayDone <- repo.FlushPending() }()
	for {
		select {
		case <-fake.entered:
			allowGate(fake)
		case err := <-replayDone:
			if err != nil {
				t.Fatal(err)
			}
			fake.mu.Lock()
			defer fake.mu.Unlock()
			replayOps := strings.Join(fake.ops[opsBeforeReplay:], ",")
			if strings.Contains(replayOps, "delete:0x1") {
				t.Fatalf("re-added device must not be deleted by an earlier tombstone; replay ops = %v", replayOps)
			}
			if !strings.Contains(string(fake.data["0x1"]), "22.5") {
				t.Fatalf("persisted re-added snapshot = %s, want 22.5", fake.data["0x1"])
			}
			return
		case <-time.After(5 * time.Second):
			t.Fatal("replay flush did not finish")
		}
	}
}
