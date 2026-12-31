package main

import (
	"encoding/json"
	"image/color"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func newTestMotionDetector(cfg Config) *motionDetector {
	return newMotionDetector(cfg, newLiveManager(cfg), newSceneActivity(), newSharedDetector())
}

func TestPersistedQueuedDetectionReconciledOnRestart(t *testing.T) {
	dir := t.TempDir()
	store, err := newEventStore(dir, 72*time.Hour, 10, 100*1024*1024, 0)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	event := motionEvent{
		SchemaVersion: eventSchemaVersion,
		ID:            1,
		Time:          time.Now().UTC(),
		Score:         0.05,
		Person:        personResult{Status: "queued"},
	}
	if err := store.SaveEvent(event); err != nil {
		t.Fatalf("save queued event: %v", err)
	}
	cfg := Config{EventDataDir: dir, MotionMaxEvents: 10, EventRetentionHours: 72, EventMaxMediaMB: 100}
	detector := newTestMotionDetector(cfg)
	events := detector.Events()
	if len(events) != 1 {
		t.Fatalf("expected 1 loaded event, got %d", len(events))
	}
	if events[0].Person.Status != "error" || events[0].Person.Error == "" {
		t.Fatalf("expected queued event reconciled to error, got %+v", events[0].Person)
	}
	if base := newTestMotionDetector(cfg); base.Status().Events != 1 {
		t.Fatalf("expected restored event count, got %+v", base.Status())
	}
}

func TestMotionEventRetentionAndSnapshot(t *testing.T) {
	detector := newTestMotionDetector(Config{MotionMaxEvents: 2, StoreEventSnapshots: true})
	frame := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{120, 120, 120, 255} })
	now := time.Now()
	for i := 0; i < 3; i++ {
		detector.recordEvent(frame, 0.5, now.Add(time.Duration(i)*time.Second), 320, 180)
	}
	events := detector.Events()
	if len(events) != 2 {
		t.Fatalf("expected 2 retained events, got %d", len(events))
	}
	if events[0].ID != 3 || events[1].ID != 2 {
		t.Fatalf("expected newest-first IDs 3,2; got %d,%d", events[0].ID, events[1].ID)
	}
	if _, ok := detector.Snapshot(1); ok {
		t.Fatal("evicted event snapshot should be gone")
	}
	snapshot, ok := detector.Snapshot(3)
	if !ok || len(snapshot) != len(frame) {
		t.Fatalf("missing or wrong snapshot: ok=%v len=%d", ok, len(snapshot))
	}
	if detector.Status().Events != 3 || detector.Status().RetainedEvents != 2 {
		t.Fatalf("unexpected status counters: %+v", detector.Status())
	}
}

func sceneJPEG(t *testing.T, subjectX int) []byte {
	return encodeTestJPEG(t, func(x, y int) color.RGBA {
		if subjectX >= 0 && x >= subjectX && x < subjectX+60 && y >= 60 && y < 160 {
			return color.RGBA{230, 230, 230, 255}
		}
		return color.RGBA{60, 60, 60, 255}
	})
}

func TestMotionSamplerExtendsOngoingEvent(t *testing.T) {
	detector := newTestMotionDetector(Config{MotionIntervalMs: 1000, MotionCooldownSeconds: 10, MotionWindowFrames: 4})
	sampler := newMotionSampler(detector, detector.cfg)
	start := time.Now()
	step := func(second, subjectX int) {
		t.Helper()
		if err := sampler.sample(sceneJPEG(t, subjectX), start.Add(time.Duration(second)*time.Second)); err != nil {
			t.Fatalf("sample at %ds: %v", second, err)
		}
	}
	step(0, -1)
	for second := 1; second <= 40; second++ {
		step(second, (second%4)*60)
	}
	events := detector.Events()
	if len(events) != 1 {
		t.Fatalf("40 s of continuous motion should be one event, got %d", len(events))
	}
	if events[0].EndTime != nil {
		t.Fatal("event should still be open while motion continues")
	}
	for second := 41; second <= 60; second++ {
		step(second, -1)
	}
	ended := detector.Events()[0].EndTime
	if ended == nil || ended.Sub(start) < 38*time.Second || ended.Sub(start) > 46*time.Second {
		t.Fatalf("expected the event to end when motion stopped, got %v", ended)
	}
}

func TestDeletingOpenEventStartsNewOne(t *testing.T) {
	detector := newTestMotionDetector(Config{MotionIntervalMs: 1000, MotionCooldownSeconds: 2, MotionWindowFrames: 4})
	sampler := newMotionSampler(detector, detector.cfg)
	start := time.Now()
	for second := 0; second <= 12; second++ {
		if second == 6 {
			detector.ClearEvents()
		}
		if err := sampler.sample(sceneJPEG(t, (second%4)*60), start.Add(time.Duration(second)*time.Second)); err != nil {
			t.Fatalf("sample: %v", err)
		}
	}
	if count := len(detector.Events()); count != 1 {
		t.Fatalf("ongoing motion should open one new event, got %d", count)
	}
}

func TestLaterEmptyFrameKeepsCatDetection(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		detections := []objectDetection{}
		if calls.Add(1) == 1 {
			detections = append(detections, objectDetection{Label: "cat", Confidence: 0.72, BBox: [4]float64{1, 2, 3, 4}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"imageWidth": 320, "imageHeight": 180, "detections": detections})
	}))
	defer server.Close()
	detector := newTestMotionDetector(Config{DetectorURL: server.URL})
	frame := sceneJPEG(t, -1)
	id, _ := detector.recordEvent(frame, 0.05, time.Now(), 320, 180)
	detector.runPersonDetection(id, frame, nil, false)
	detector.runPersonDetection(id, frame, nil, true)
	person := detector.Events()[0].Person
	if len(person.Detections) != 1 || person.Detections[0].Label != "cat" || person.Attempts != 2 || person.Detected {
		t.Fatalf("cat detection was lost: %+v", person)
	}
}

func TestManualCaptureAlwaysKeepsPicture(t *testing.T) {
	detector := newTestMotionDetector(Config{MotionMaxEvents: 5})
	frame := sceneJPEG(t, -1)
	manual, _ := detector.recordEventWithSource(frame, 0, time.Now(), 320, 180, "manual")
	if _, ok := detector.Snapshot(manual); !ok {
		t.Fatal("manual capture has no picture")
	}
	motion, _ := detector.recordEvent(frame, 0.1, time.Now(), 320, 180)
	if _, ok := detector.Snapshot(motion); ok {
		t.Fatal("motion pictures are off")
	}
}

func TestManualCaptureDoesNotStartCooldown(t *testing.T) {
	detector := newTestMotionDetector(Config{MotionCooldownSeconds: 10})
	now := time.Now()
	detector.recordEventWithSource(sceneJPEG(t, -1), 0, now, 320, 180, "manual")
	if !detector.cooldownElapsed(now.Add(time.Second)) {
		t.Fatal("manual capture suppressed motion events")
	}
}

// A delete that lands between a detection and its write must win.
func TestDeletedEventIsNotStoredAgain(t *testing.T) {
	detector := newTestMotionDetector(Config{EventDataDir: t.TempDir(), MotionMaxEvents: 1000, StoreEventSnapshots: true})
	frame := sceneJPEG(t, -1)
	for range 100 {
		id, _ := detector.recordEvent(frame, 0.5, time.Now(), 320, 180)
		var wg sync.WaitGroup
		wg.Go(func() { detector.finishEvent(id, time.Now()) })
		wg.Go(func() { detector.persist(id, frame) })
		detector.DeleteEvent(id)
		wg.Wait()
	}
	if events, err := detector.store.LoadEvents(); err != nil || len(events) != 0 {
		t.Fatalf("%d deleted events came back, err=%v", len(events), err)
	}
	if left, _ := os.ReadDir(detector.store.snapshotsDir); len(left) != 0 {
		t.Fatalf("%d pictures of deleted events are left", len(left))
	}
}

func TestLowDiskEventSaysWhyItHasNoPicture(t *testing.T) {
	detector := newTestMotionDetector(Config{EventDataDir: t.TempDir(), EventMinFreeMB: 1 << 40})
	id, _ := detector.recordEventWithSource(sceneJPEG(t, -1), 0, time.Now(), 320, 180, "manual")
	events := detector.Events()
	if len(events) != 1 || events[0].SnapshotBytes != 0 || events[0].PictureError != "disk space is low" || detector.hasPicture(id) {
		t.Fatalf("got %+v", events)
	}
}

func TestDetectorErrorClearsAfterSuccess(t *testing.T) {
	var broken atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if broken.Load() {
			http.Error(w, "broken", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"imageWidth":320,"imageHeight":180,"detections":[]}`))
	}))
	defer server.Close()
	detector := newTestMotionDetector(Config{DetectorURL: server.URL})
	frame := sceneJPEG(t, -1)
	id, _ := detector.recordEvent(frame, 0.05, time.Now(), 320, 180)
	detector.runPersonDetection(id, frame, nil, false)
	broken.Store(true)
	detector.runPersonDetection(id, frame, nil, true)
	if status := detector.Events()[0].Person.Status; status != "done" {
		t.Fatalf("a failed second look replaced the first result: %s", status)
	}
	if detector.Status().DetectorError == "" {
		t.Fatal("the error is not reported")
	}
	broken.Store(false)
	detector.runPersonDetection(id, frame, nil, true)
	if status := detector.Status(); status.DetectorError != "" || status.DetectorErrors != 1 {
		t.Fatalf("got %+v", status)
	}
}

func TestStreamStaysOpenAlongsideCameraSignals(t *testing.T) {
	now := time.Now()
	detector := newTestMotionDetector(Config{CameraHost: "127.0.0.1", RTSPPort: 1, MotionStreamPath: "/x"})
	loop := &motionLoop{detector: detector, cfg: detector.cfg, sampler: newMotionSampler(detector, detector.cfg)}
	defer loop.closeStream()
	loop.tick(now)
	if loop.frames == nil {
		t.Fatal("local detection needs the stream")
	}
	detector.signals = connectedSignals(modeONVIF, now)
	loop.tick(now)
	if loop.frames == nil {
		t.Fatal("the first delivery check needs a picture")
	}
	loop.frame(sceneJPEG(t, -1), now)
	now = now.Add(time.Second)
	loop.tick(now)
	if loop.frames == nil {
		t.Fatal("local detection must stay on while camera signals are also used")
	}
	quietLater := now.Add(nativeActivityValid - time.Second)
	if detector.activity.Observe(now.Add(-time.Minute), true, 0); !detector.activity.Quiet(now, 0) {
		loop.tick(now)
	}
	if !detector.activity.Quiet(quietLater, time.Second) || detector.activity.Quiet(now.Add(time.Minute), time.Second) {
		t.Fatal("quiet must be reported while the camera watches, and end with it")
	}
	report(detector.signals, now, signalMotion)
	loop.tick(now)
	if loop.frames == nil {
		t.Fatal("an event needs pictures")
	}
}

func TestSilentCameraIsNoticedByComparingPictures(t *testing.T) {
	now := time.Now()
	detector := newTestMotionDetector(Config{CameraHost: "127.0.0.1", RTSPPort: 1, MotionStreamPath: "/x"})
	detector.signals = connectedSignals(modeONVIF, now)
	loop := &motionLoop{detector: detector, cfg: detector.cfg, sampler: newMotionSampler(detector, detector.cfg)}
	defer loop.closeStream()
	look := func(subjectX int, reported bool) {
		t.Helper()
		now = now.Add(deliveryCheckInterval)
		if reported {
			report(detector.signals, now.Add(-10*time.Second), signalMotion)
		}
		loop.sampler.resetBaseline()
		loop.frame(sceneJPEG(t, subjectX), now)
	}
	look(20, false)
	look(200, true)
	look(20, true)
	if misses := detector.signals.Status(now).Misses; misses != 0 {
		t.Fatalf("%d misses although the camera reported", misses)
	}
	look(200, false)
	look(200, false)
	if misses := detector.signals.Status(now).Misses; misses != 1 {
		t.Fatalf("got %d misses, want 1", misses)
	}
	look(20, false)
	look(200, false)
	if detector.signals.FindsMotion(now) {
		t.Fatal("a silent camera is still relied on")
	}
}

func TestWithheldPictureIsNotStoredByALaterDetection(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"imageWidth":320,"imageHeight":180,"detected":true,"confidence":0.9,"detections":[{"label":"person","confidence":0.9,"bbox":[1,1,50,90]}],"boxes":[{"confidence":0.9,"bbox":[1,1,50,90]}]}`))
	}))
	defer server.Close()
	for _, withheld := range []bool{false, true} {
		detector := newTestMotionDetector(Config{DetectorURL: server.URL, StoreEventSnapshots: true})
		id, _ := detector.recordEvent(nil, 0.1, time.Now(), 320, 180)
		if withheld {
			detector.withholdPicture(id)
		}
		detector.runPersonDetection(id, sceneJPEG(t, 20), nil, false)
		if !detector.eventDetected(id) {
			t.Fatal("the fake person was not found")
		}
		if _, stored := detector.Snapshot(id); stored == withheld {
			t.Errorf("withheld=%v stored=%v", withheld, stored)
		}
	}
}
