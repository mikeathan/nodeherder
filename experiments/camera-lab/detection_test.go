package main

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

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

func detectionResult(detections ...objectDetection) personResult {
	result := personResult{Status: "done"}
	result.setDetections(detections)
	return result
}

func TestMergeDetections(t *testing.T) {
	cat := objectDetection{Label: "cat", Confidence: 0.7}
	betterCat := objectDetection{Label: "cat", Confidence: 0.8}
	person := objectDetection{Label: "person", Confidence: 0.6}
	tests := []struct {
		name           string
		previous, next personResult
		labels         int
		detected       bool
		better         bool
	}{
		{"empty keeps cat", detectionResult(cat), detectionResult(), 1, false, false},
		{"error keeps cat", detectionResult(cat), personResult{Status: "error"}, 1, false, false},
		{"person joins cat", detectionResult(cat), detectionResult(person), 2, true, true},
		{"cat does not replace person view", detectionResult(person), detectionResult(betterCat), 2, true, false},
		{"better cat", detectionResult(cat), detectionResult(betterCat), 1, false, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			merged, better := mergeDetections(test.previous, test.next)
			if len(merged.Detections) != test.labels || merged.Detected != test.detected || better != test.better || merged.Status != "done" {
				t.Fatalf("better=%v merged=%+v", better, merged)
			}
		})
	}
}

func TestSharedDetectorReusesInference(t *testing.T) {
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		_, _ = w.Write([]byte(`{"detections":[{"label":"person","confidence":0.42},{"label":"cat","confidence":0.8}]}`))
	}))
	defer server.Close()
	shared := newSharedDetector()
	ctx := context.Background()
	presence := shared.Detect(ctx, inferencePresence, server.URL, nil, 0.40, []string{"person"}, []string{"person", "cat"})
	if !presence.Detected || len(presence.Detections) != 1 {
		t.Fatalf("presence should see only the person: %+v", presence)
	}
	boxes := shared.Detect(ctx, inferencePresence, server.URL, nil, 0.45, []string{"person", "cat"}, nil)
	if boxes.Detected || len(boxes.Detections) != 1 || boxes.Detections[0].Label != "cat" {
		t.Fatalf("higher threshold should keep only the cat: %+v", boxes)
	}
	if calls.Load() != 1 {
		t.Fatalf("expected one shared inference, got %d", calls.Load())
	}
	shared.Detect(ctx, inferencePresence, server.URL, nil, 0.30, []string{"person"}, nil)
	if calls.Load() != 2 {
		t.Fatal("a lower threshold needs a new inference")
	}
	if _, ok := shared.recent(time.Now().Add(time.Second), 0.5, []string{"person"}); ok {
		t.Fatal("expired result was reused")
	}
}
