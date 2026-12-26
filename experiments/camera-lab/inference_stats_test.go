package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestInferencesAreCountedPerConsumer(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"imageWidth":320,"imageHeight":180,"detections":[]}`))
	}))
	defer server.Close()
	detector := newTestMotionDetector(Config{DetectorURL: server.URL, IgnoreRegions: []regionRect{{X2: 0.1, Y2: 0.1}}})
	frame := sceneJPEG(t, -1)
	id, _ := detector.recordEvent(frame, 0.05, time.Now(), 320, 180)
	detector.runPersonDetection(id, frame, nil, false)
	person := []string{"person"}
	detector.shared.Detect(context.Background(), inferencePresence, server.URL, frame, 0.4, person, nil)
	// Live boxes reuse the presence result, so they cost no inference.
	detector.shared.Detect(context.Background(), inferenceOverlay, server.URL, frame, 0.4, person, nil)
	counts := detector.shared.stats.snapshot()
	if counts[inferenceEvent] != 1 || counts[inferencePresence] != 1 || counts[inferenceOverlay] != 0 {
		t.Fatalf("got %v", counts)
	}
	var none *inferenceStats
	none.add(inferencePose)
	if len(none.snapshot()) != 0 {
		t.Fatal("a missing counter must stay empty")
	}
}
