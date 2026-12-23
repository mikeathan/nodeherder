package main

import (
	"errors"
	"image/color"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestEventSchemaMigrationAndCorruptFile(t *testing.T) {
	dir := t.TempDir()
	store, err := newEventStore(dir, 72*time.Hour, 10, 100*1024*1024, 0)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	legacy := `{"id":1,"time":"2026-12-23T10:00:00Z","score":0.05,"person":{"status":"done"}}`
	if err := os.WriteFile(filepath.Join(dir, "events", "1.json"), []byte(legacy), 0o600); err != nil {
		t.Fatalf("write legacy event: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "events", "bad.json"), []byte("not json"), 0o600); err != nil {
		t.Fatalf("write corrupt event: %v", err)
	}
	events, err := store.LoadEvents()
	if err != nil {
		t.Fatalf("load events: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected corrupt file skipped and 1 legacy event loaded, got %d", len(events))
	}
	got := events[0]
	if got.SchemaVersion != eventSchemaVersion || got.Type != "motion" || got.Source != "motion" {
		t.Fatalf("legacy event was not migrated: %+v", got)
	}
	stats := store.Stats()
	if stats.Events != 1 || stats.RetentionH != 72 || stats.MaxEvents != 10 {
		t.Fatalf("unexpected stats: %+v", stats)
	}
}

func TestEventPersistenceRetentionAndDelete(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		EventDataDir:         dir,
		EventRetentionHours:  1,
		MotionMaxEvents:      2,
		EventMaxMediaMB:      1,
		StoreEventSnapshots:  true,
		MotionBurstFrames:    3,
		MotionBurstWindowMs:  3500,
		MotionWindowFrames:   4,
		EventPersonThreshold: 0.40,
	}
	detector := newTestMotionDetector(cfg)
	frame := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{100, 100, 100, 255} })
	now := time.Now()

	// Expired event is removed by retention cleanup.
	detector.recordEvent(frame, 0.05, now.Add(-2*time.Hour), 320, 180)
	// Two recent events are kept.
	detector.recordEvent(frame, 0.06, now.Add(-30*time.Minute), 320, 180)
	detector.recordEvent(frame, 0.07, now.Add(-10*time.Minute), 320, 180)

	events := detector.Events()
	if len(events) != 2 {
		t.Fatalf("expected 2 persisted events, got %d", len(events))
	}
	if events[0].ID != 3 || events[1].ID != 2 {
		t.Fatalf("unexpected event IDs: %+v", events)
	}
	snapshot, ok := detector.Snapshot(3)
	if !ok || len(snapshot) != len(frame) {
		t.Fatalf("expected persisted snapshot, ok=%v len=%d", ok, len(snapshot))
	}
	if _, err := os.Stat(filepath.Join(dir, "events", "3.json")); err != nil {
		t.Fatalf("missing event metadata file: %v", err)
	}
	if info, err := os.Stat(filepath.Join(dir, "snapshots", "3.jpg")); err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("unexpected snapshot file: info=%v err=%v", info, err)
	}

	// Reopen from disk: events and snapshots survive restart.
	reloaded := newTestMotionDetector(cfg)
	reloadedEvents := reloaded.Events()
	if len(reloadedEvents) != 2 || reloadedEvents[0].ID != 3 {
		t.Fatalf("unexpected reloaded events: %+v", reloadedEvents)
	}
	if data, ok := reloaded.Snapshot(2); !ok || len(data) != len(frame) {
		t.Fatalf("expected reloaded snapshot 2, ok=%v", ok)
	}

	// Count limit: adding a third recent event evicts the oldest (id=2).
	reloaded.recordEvent(frame, 0.08, now, 320, 180)
	after := reloaded.Events()
	if len(after) != 2 || after[0].ID != 4 || after[1].ID != 3 {
		t.Fatalf("unexpected events after max limit: %+v", after)
	}
	if _, err := os.Stat(filepath.Join(dir, "events", "2.json")); !os.IsNotExist(err) {
		t.Fatalf("expected evicted event file removed, err=%v", err)
	}

	// Single delete and clear all remove metadata + snapshots.
	if !reloaded.DeleteEvent(4) {
		t.Fatal("expected event 4 to exist")
	}
	if _, ok := reloaded.Snapshot(4); ok {
		t.Fatal("expected deleted snapshot to be gone")
	}
	if removed := reloaded.ClearEvents(); removed != 1 {
		t.Fatalf("expected 1 cleared event, got %d", removed)
	}
	empty := newTestMotionDetector(cfg)
	if len(empty.Events()) != 0 {
		t.Fatalf("expected no events after clear, got %d", len(empty.Events()))
	}
}

func TestEventPersistenceWithoutSnapshotsByDefault(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{
		EventDataDir:         dir,
		EventRetentionHours:  1,
		MotionMaxEvents:      10,
		EventMaxMediaMB:      1,
		MotionBurstFrames:    3,
		MotionBurstWindowMs:  3500,
		MotionWindowFrames:   4,
		EventPersonThreshold: 0.40,
	}
	detector := newTestMotionDetector(cfg)
	frame := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{100, 100, 100, 255} })
	id, _ := detector.recordEventWithSource(frame, 0.05, time.Now(), 320, 180, "motion")
	events := detector.Events()
	if len(events) != 1 || events[0].ID != id || events[0].SnapshotBytes != 0 {
		t.Fatalf("expected metadata-only event, got %+v", events)
	}
	if _, ok := detector.Snapshot(id); ok {
		t.Fatal("expected no snapshot when storeEventSnapshots is off")
	}
	if _, err := os.Stat(filepath.Join(dir, "snapshots", "1.jpg")); !os.IsNotExist(err) {
		t.Fatalf("snapshot file should not be written, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "events", "1.json")); err != nil {
		t.Fatalf("event metadata should be persisted: %v", err)
	}
}

func TestLowDiskRefusesNewPicturesAndKeepsHistory(t *testing.T) {
	now := time.Now().UTC()
	store, err := newEventStore(t.TempDir(), 72*time.Hour, 10, 100*1024*1024, 0)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	for id := int64(1); id <= 3; id++ {
		if err := store.SaveEvent(motionEvent{ID: id, Time: now.Add(time.Duration(id) * time.Second)}); err != nil {
			t.Fatalf("save event: %v", err)
		}
	}
	if err := store.SaveSnapshot(2, make([]byte, 1024)); err != nil {
		t.Fatalf("save snapshot without a limit: %v", err)
	}
	store.UpdateLimits(72*time.Hour, 10, 100*1024*1024, 1<<62) // never reachable
	if err := store.SaveSnapshot(3, make([]byte, 1024)); !errors.Is(err, errLowDisk) {
		t.Fatalf("got %v", err)
	}
	if err := store.SaveSnapshot(2, make([]byte, 2048)); err != nil {
		t.Fatalf("an existing picture may be replaced: %v", err)
	}
	if removed, err := store.Cleanup(now); err != nil || len(removed) != 0 {
		t.Fatalf("low disk removed %v err=%v", removed, err)
	}
	if stats := store.Stats(); stats.Events != 3 || stats.MediaMB != 2.0/1024 || !stats.LowDisk {
		t.Fatalf("unexpected stats: %+v", stats)
	}
	store.UpdateLimits(72*time.Hour, 10, 100*1024*1024, 0)
	if stats := store.Stats(); stats.LowDisk {
		t.Fatal("zero must turn the limit off")
	}
}
