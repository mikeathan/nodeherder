package spatialhistory

import (
	"errors"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"node-herder/models/devices"
	"node-herder/utils"
)

func target(slot int, x, y float64) devices.SpatialTarget {
	return devices.SpatialTarget{ID: slot, Active: true, X: &devices.SpatialAxis{Value: x, Unit: "mm"}, Y: &devices.SpatialAxis{Value: y, Unit: "mm"}}
}

func TestRecorderRecordsMovementAndIgnoresStillnessAndDuplicates(t *testing.T) {
	store := newTestStore(t)
	recorder := NewRecorder(store, func(string) bool { return true }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)

	recorder.handle(job{device: "radar", at: base, targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}})
	// Duplicate slot at nearly the same place must not create a second point.
	recorder.handle(job{device: "radar", at: base.Add(2 * time.Second), targets: []rawTarget{
		{slot: 1, x: 1040, y: 2000, active: true},
		{slot: 2, x: 1060, y: 2010, active: true},
	}})
	recorder.handle(job{device: "radar", at: base.Add(4 * time.Second), targets: []rawTarget{{slot: 1, x: 1450, y: 2000, active: true}}})
	recorder.handle(job{device: "radar", at: base.Add(6 * time.Second), targets: []rawTarget{{slot: 1, x: 1490, y: 2000, active: true}}})
	recorder.handle(job{device: "radar", at: base.Add(8 * time.Second), targets: nil})

	sessions, err := recorder.Service().Sessions("radar", base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(sessions) != 1 || sessions[0].Points != 2 {
		t.Fatalf("sessions = %+v", sessions)
	}
	points, err := recorder.Service().Points("radar", sessions[0].ID, base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(points) != 2 || points[1].X != 1450 || points[1].Y != 2000 {
		t.Fatalf("points = %+v", points)
	}
	cells, err := recorder.Service().Heatmap("radar", base, base.Add(time.Hour), 250)
	if err != nil || len(cells) == 0 {
		t.Fatalf("cells = %+v err=%v", cells, err)
	}
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestRecorderPurgeBeforeFlushesBuffersAndPrunesOldChunks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spatial.db")
	store, err := NewStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	recorder := NewRecorder(store, func(string) bool { return true }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)
	old := base.Add(-2 * time.Hour)
	// This point stays in the recorder's in-memory buffer until the purge flushes it.
	recorder.handle(job{device: "radar", at: old, targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}})
	recorder.Start()
	if err := recorder.PurgeBefore(base.Add(-time.Hour)); err != nil {
		t.Fatalf("PurgeBefore: %v", err)
	}
	if err := recorder.PurgeBefore(base.Add(-time.Hour)); err != nil {
		t.Fatalf("repeated PurgeBefore: %v", err)
	}
	recorder.Close()

	reopened, err := NewStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	chunks, err := reopened.Chunks("radar", old.Add(-time.Minute), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 0 {
		t.Fatalf("pre-cutoff buffered chunk survived purge: %+v", chunks)
	}
}

func TestRecorderFollowsHistoryGate(t *testing.T) {
	store := newTestStore(t)
	enabled := false
	recorder := NewRecorder(store, func(string) bool { return enabled }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)
	recorder.handle(job{device: "radar", at: base, targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}})
	sessions, err := recorder.Service().Sessions("radar", base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil || len(sessions) != 0 {
		t.Fatalf("disabled history recorded: %+v err=%v", sessions, err)
	}
	enabled = true
	recorder.handle(job{device: "radar", at: base.Add(time.Second), targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}, active: true})
	recorder.handle(job{device: "radar", at: base.Add(2 * time.Second), targets: nil})
	sessions, err = recorder.Service().Sessions("radar", base.Add(-time.Hour), base.Add(time.Hour))
	if err != nil || len(sessions) != 1 || sessions[0].Points != 1 {
		t.Fatalf("enabled history missed: %+v err=%v", sessions, err)
	}
	_ = store.Close()
}

type failingSaveRepository struct {
	Repository
	failSave  atomic.Bool
	pruneCall atomic.Int32
}

func (r *failingSaveRepository) SaveChunk(device string, chunk Chunk) error {
	if r.failSave.Load() {
		return errors.New("injected save failure")
	}
	return r.Repository.SaveChunk(device, chunk)
}

func (r *failingSaveRepository) Prune(before time.Time) error {
	r.pruneCall.Add(1)
	return r.Repository.Prune(before)
}

func TestRecorderPurgeBeforeFailsWhenFlushFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spatial.db")
	store, err := NewStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	repo := &failingSaveRepository{Repository: store}
	repo.failSave.Store(true)
	recorder := NewRecorder(repo, func(string) bool { return true }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)
	old := base.Add(-2 * time.Hour)
	recorder.handle(job{device: "radar", at: old, targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}})
	recorder.Start()
	if err := recorder.PurgeBefore(base.Add(-time.Hour)); err == nil {
		t.Fatal("purge acknowledged despite failed flush")
	}
	if calls := repo.pruneCall.Load(); calls != 0 {
		t.Fatalf("prune called %d times after failed flush, want 0", calls)
	}
	repo.failSave.Store(false)
	if err := recorder.PurgeBefore(base.Add(-time.Hour)); err != nil {
		t.Fatalf("retry purge: %v", err)
	}
	if calls := repo.pruneCall.Load(); calls != 1 {
		t.Fatalf("prune calls = %d, want 1", calls)
	}
	recorder.Close()
	reopened, err := NewStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	chunks, err := reopened.Chunks("radar", old.Add(-time.Minute), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 0 {
		t.Fatalf("pre-cutoff buffered chunk survived purge: %+v", chunks)
	}
}

func observedSpatialFrame(at time.Time, x float64) *devices.SpatialFrame {
	return &devices.SpatialFrame{
		Id: "radar",
		At: at,
		Targets: []devices.SpatialTarget{{
			ID:     1,
			Active: true,
			X:      &devices.SpatialAxis{Value: x, Unit: "mm"},
			Y:      &devices.SpatialAxis{Value: 2000, Unit: "mm"},
		}},
	}
}

func TestRecorderPurgeBeforeOrdersQueuedFramesBeforePrune(t *testing.T) {
	path := filepath.Join(t.TempDir(), "spatial.db")
	store, err := NewStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	recorder := NewRecorder(store, func(string) bool { return true }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)
	old := base.Add(-2 * time.Hour)
	// Queue frames before starting the worker; PurgeBefore joins the same FIFO
	// behind them, so none can be applied after the prune acknowledgement.
	for i := 0; i < 50; i++ {
		recorder.Observe(observedSpatialFrame(old.Add(time.Duration(i)*2*time.Second), 1000+float64(i)*1000))
	}
	recorder.Start()
	if err := recorder.PurgeBefore(base.Add(-time.Hour)); err != nil {
		t.Fatalf("PurgeBefore: %v", err)
	}
	recorder.Close()

	reopened, err := NewStoreAt(path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reopened.Close() }()
	chunks, err := reopened.Chunks("radar", old.Add(-time.Minute), base)
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 0 {
		t.Fatalf("pre-cutoff queued frames reappeared after purge: %d chunks", len(chunks))
	}
}

func TestRecorderCloseSessionRetainsBufferUntilFlushSucceeds(t *testing.T) {
	store := newTestStore(t)
	repo := &failingSaveRepository{Repository: store}
	repo.failSave.Store(true)
	recorder := NewRecorder(repo, func(string) bool { return true }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)
	recorder.handle(job{device: "radar", at: base, targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}})
	recorder.handle(job{device: "radar", at: base.Add(time.Second), disabled: true})
	state := recorder.sources["radar"]
	if state == nil || !state.disabled || len(state.buffer) != 1 {
		t.Fatalf("failed disabled close dropped state: %+v", state)
	}
	// New points are not accepted while the disabled buffer is still pending.
	recorder.handle(job{device: "radar", at: base.Add(2 * time.Second), targets: []rawTarget{{slot: 1, x: 5000, y: 2000, active: true}}})
	if len(state.buffer) != 1 {
		t.Fatalf("disabled pending session accepted a new point: %+v", state.buffer)
	}
	repo.failSave.Store(false)
	recorder.handle(job{device: "radar", at: base.Add(3 * time.Second), disabled: true})
	if recorder.sources["radar"] != nil {
		t.Fatalf("successful retry kept disabled session: %+v", recorder.sources["radar"])
	}
	chunks, err := store.Chunks("radar", base.Add(-time.Minute), base.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 1 || len(chunks[0].Points) != 1 {
		t.Fatalf("retained buffer was not persisted: %+v", chunks)
	}
	recorder.Close()
}

func TestRecorderFailedNormalCloseStartsFreshSession(t *testing.T) {
	store := newTestStore(t)
	repo := &failingSaveRepository{Repository: store}
	repo.failSave.Store(true)
	recorder := NewRecorder(repo, func(string) bool { return true }, utils.NewRealClock())
	base := time.Now().UTC().Truncate(time.Second)
	recorder.handle(job{device: "radar", at: base, targets: []rawTarget{{slot: 1, x: 1000, y: 2000, active: true}}})
	recorder.handle(job{device: "radar", at: base.Add(time.Second), targets: nil})
	pending := recorder.sources["radar"]
	if pending == nil || !pending.pendingClose || len(pending.buffer) != 1 {
		t.Fatalf("failed normal close dropped pending session: %+v", pending)
	}
	repo.failSave.Store(false)
	recorder.handle(job{device: "radar", at: base.Add(3 * time.Second), targets: []rawTarget{{slot: 1, x: 5000, y: 2000, active: true}}})
	fresh := recorder.sources["radar"]
	if fresh == nil || fresh == pending || fresh.pendingClose || fresh.session == pending.session || len(fresh.buffer) != 1 {
		t.Fatalf("new frame merged into closed session: old=%+v fresh=%+v", pending, fresh)
	}
	recorder.handle(job{device: "radar", at: base.Add(4 * time.Second), targets: nil})
	chunks, err := store.Chunks("radar", base.Add(-time.Minute), base.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(chunks) != 2 || chunks[0].Session == chunks[1].Session || len(chunks[0].Points) != 1 || len(chunks[1].Points) != 1 {
		t.Fatalf("session boundary not preserved: %+v", chunks)
	}
	recorder.Close()
}
