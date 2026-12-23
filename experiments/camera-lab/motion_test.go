package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func encodeTestJPEG(t *testing.T, fill func(x, y int) color.RGBA) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	for y := 0; y < 180; y++ {
		for x := 0; x < 320; x++ {
			img.SetRGBA(x, y, fill(x, y))
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 85}); err != nil {
		t.Fatalf("encode jpeg: %v", err)
	}
	return buf.Bytes()
}

func TestGridFromJPEGAndDiff(t *testing.T) {
	dark := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{30, 30, 30, 255} })
	brightHalf := encodeTestJPEG(t, func(x, y int) color.RGBA {
		if y >= 90 {
			return color.RGBA{220, 220, 220, 255}
		}
		return color.RGBA{30, 30, 30, 255}
	})
	gridA, width, height, err := gridFromJPEG(dark)
	if err != nil {
		t.Fatalf("decode dark: %v", err)
	}
	if width != 320 || height != 180 || len(gridA) != motionGridWidth*motionGridHeight {
		t.Fatalf("unexpected grid metadata: %dx%d len=%d", width, height, len(gridA))
	}
	gridB, _, _, err := gridFromJPEG(brightHalf)
	if err != nil {
		t.Fatalf("decode bright: %v", err)
	}
	if score := gridDiff(gridA, gridA, 25); score != 0 {
		t.Fatalf("expected zero diff for identical frames, got %f", score)
	}
	score := gridDiff(gridA, gridB, 25)
	if score < 0.35 || score > 0.65 {
		t.Fatalf("expected roughly half the grid to change, got %f", score)
	}
}

func TestGridDiffWithBox(t *testing.T) {
	previous := make([]uint8, motionGridWidth*motionGridHeight)
	current := make([]uint8, len(previous))
	for i := range previous {
		previous[i] = 100
		current[i] = 100
	}
	// Change a block in the lower-right quadrant.
	current[20*motionGridWidth+40] = 200
	current[25*motionGridWidth+55] = 200
	score, box := gridDiffWithBox(previous, current, 25)
	if score <= 0 || box == nil {
		t.Fatalf("expected change and box, got score=%f box=%v", score, box)
	}
	if box[0] < 0.6 || box[1] < 0.5 || box[2] <= box[0] || box[3] <= box[1] {
		t.Fatalf("unexpected box: %v", *box)
	}
}

func TestGridDiffIgnoreMasks(t *testing.T) {
	previous := make([]uint8, motionGridWidth*motionGridHeight)
	current := make([]uint8, len(previous))
	for i := range previous {
		previous[i] = 100
		current[i] = 100
	}
	// Change cells fully inside an ignored normalized region.
	for gy := 4; gy < 8; gy++ {
		for gx := 4; gx < 8; gx++ {
			current[gy*motionGridWidth+gx] = 220
		}
	}
	ignores := []regionRect{{X1: 0.05, Y1: 0.1, X2: 0.15, Y2: 0.25}}
	score, box := gridDiffWithBoxMasked(previous, current, 25, ignores)
	if score != 0 || box != nil {
		t.Fatalf("expected ignored motion to produce no diff, got score=%f box=%v", score, box)
	}
	score, box = gridDiffWithBoxMasked(previous, current, 25, nil)
	if score == 0 || box == nil {
		t.Fatalf("expected unmasked diff, got score=%f box=%v", score, box)
	}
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
	detector := newMotionDetector(cfg)
	events := detector.Events()
	if len(events) != 1 {
		t.Fatalf("expected 1 loaded event, got %d", len(events))
	}
	if events[0].Person.Status != "error" || events[0].Person.Error == "" {
		t.Fatalf("expected queued event reconciled to error, got %+v", events[0].Person)
	}
	if base := newMotionDetector(cfg); base.Status().Events != 1 {
		t.Fatalf("expected restored event count, got %+v", base.Status())
	}
}

func TestApplyPrivacyMasks(t *testing.T) {
	frame := encodeTestJPEG(t, func(x, y int) color.RGBA { return color.RGBA{200, 200, 200, 255} })
	masked := applyPrivacyMasks(frame, []regionRect{{X1: 0.25, Y1: 0.25, X2: 0.75, Y2: 0.75}})
	if bytes.Equal(masked, frame) {
		t.Fatal("expected masked frame to differ")
	}
	img, err := jpeg.Decode(bytes.NewReader(masked))
	if err != nil {
		t.Fatalf("decode masked frame: %v", err)
	}
	r, g, b, _ := img.At(160, 90).RGBA()
	if r>>8 > 10 || g>>8 > 10 || b>>8 > 10 {
		t.Fatalf("expected masked center to be black, got %d/%d/%d", r>>8, g>>8, b>>8)
	}
	r, _, _, _ = img.At(5, 5).RGBA()
	if r>>8 < 100 {
		t.Fatalf("expected unmasked corner to remain bright, got %d", r>>8)
	}
}

func TestCallPersonDetector(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/detect" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
		}
		if got := r.Header.Get("Content-Type"); got != "image/jpeg" {
			t.Fatalf("unexpected content type: %q", got)
		}
		body, _ := io.ReadAll(r.Body)
		if string(body) != "jpeg-bytes" {
			t.Fatalf("unexpected body: %q", body)
		}
		if got := r.Header.Get("X-Motion-BBox"); got != "" && got != "0.5000,0.3000,0.9000,0.7000" {
			t.Fatalf("unexpected ROI header: %q", got)
		}
		if got := r.Header.Get("X-Person-Threshold"); got != "" && got != "0.4000" {
			t.Fatalf("unexpected threshold header: %q", got)
		}
		if got := r.Header.Get("X-Detect-Classes"); got != "" && got != "person,cat" {
			t.Fatalf("unexpected classes header: %q", got)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"model":"yolox-nano-416","inferenceMs":25.2,"imageWidth":640,"imageHeight":360,"topPersonScore":0.61,"passes":2,"persons":[{"confidence":0.88,"bbox":[1,2,3,4]}],"detections":[{"label":"person","confidence":0.88,"bbox":[1,2,3,4]},{"label":"cat","confidence":0.77,"bbox":[5,6,7,8]}]}`))
	}))
	defer server.Close()
	result := callPersonDetector(server.Client(), server.URL, []byte("jpeg-bytes"))
	if result.Status != "done" || !result.Detected || result.Confidence != 0.88 || result.Model != "yolox-nano-416" || result.InferenceMs != 25.2 {
		t.Fatalf("unexpected result: %+v", result)
	}
	if len(result.Boxes) != 1 || result.Boxes[0].BBox != [4]float64{1, 2, 3, 4} {
		t.Fatalf("unexpected boxes: %+v", result.Boxes)
	}
	if result.TopScore != 0.61 || result.Passes != 2 || result.ImageWidth != 640 || result.ImageHeight != 360 {
		t.Fatalf("unexpected diagnostics: %+v", result)
	}
	if len(result.Detections) != 2 || result.Detections[1].Label != "cat" || result.Detections[1].Confidence != 0.77 {
		t.Fatalf("unexpected detections: %+v", result.Detections)
	}
	roi := [4]float64{0.5, 0.3, 0.9, 0.7}
	roiResult := callPersonDetectorWithROI(server.Client(), server.URL, []byte("jpeg-bytes"), &roi, 0.40, []string{"person", "cat"})
	if roiResult.Status != "done" {
		t.Fatalf("unexpected ROI result: %+v", roiResult)
	}
}

func TestCallPersonDetectorFailure(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()
	result := callPersonDetector(server.Client(), server.URL, []byte("x"))
	if result.Status != "error" || result.Detected || result.Error == "" {
		t.Fatalf("expected error result, got %+v", result)
	}
}

func TestMotionEventRetentionAndSnapshot(t *testing.T) {
	detector := newMotionDetector(Config{MotionMaxEvents: 2, StoreEventSnapshots: true})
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
