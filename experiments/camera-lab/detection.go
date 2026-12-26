package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

// sharedDetectionMaxAge is just under the 1 Hz polling of its consumers, so a
// consumer never sees the same inference twice.
const sharedDetectionMaxAge = 900 * time.Millisecond

// sharedDetector lets consumers that only need "what is in view now" (presence,
// live boxes) reuse one inference instead of each running the model.
type sharedDetector struct {
	client *http.Client
	stats  *inferenceStats

	callMu    sync.Mutex // serializes inference so concurrent callers share it
	mu        sync.Mutex
	latest    personResult
	latestAt  time.Time
	threshold float64
	classes   []string
}

func newSharedDetector() *sharedDetector {
	return &sharedDetector{client: &http.Client{Timeout: 8 * time.Second}, stats: newInferenceStats()}
}

// Detect returns detections at or above threshold for the classes, reusing a
// recent inference when it covers the request. A new inference is counted for
// consumer.
func (s *sharedDetector) Detect(ctx context.Context, consumer, baseURL string, image []byte, threshold float64, classes, alsoWanted []string) personResult {
	s.callMu.Lock()
	defer s.callMu.Unlock()
	if result, ok := s.recent(time.Now(), threshold, classes); ok {
		return result
	}
	requested := slices.Clone(classes)
	for _, class := range alsoWanted {
		if !slices.Contains(requested, class) {
			requested = append(requested, class)
		}
	}
	s.stats.add(consumer)
	result := callPersonDetectorRequest(ctx, s.client, baseURL, image, nil, threshold, requested)
	s.Store(time.Now(), result, threshold, requested)
	return filterDetections(result, threshold, classes)
}

// Store publishes a full-frame, unmasked result for reuse.
func (s *sharedDetector) Store(now time.Time, result personResult, threshold float64, classes []string) {
	if result.Status != "done" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.latest, s.latestAt, s.threshold, s.classes = result, now, threshold, slices.Clone(classes)
}

func (s *sharedDetector) recent(now time.Time, threshold float64, classes []string) (personResult, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.latestAt.IsZero() || now.Sub(s.latestAt) >= sharedDetectionMaxAge || s.threshold > threshold {
		return personResult{}, false
	}
	for _, class := range classes {
		if !slices.Contains(s.classes, class) {
			return personResult{}, false
		}
	}
	return filterDetections(s.latest, threshold, classes), true
}

func filterDetections(result personResult, threshold float64, classes []string) personResult {
	kept := make([]objectDetection, 0, len(result.Detections))
	for _, detection := range result.Detections {
		if detection.Confidence >= threshold && slices.Contains(classes, detection.Label) {
			kept = append(kept, detection)
		}
	}
	result.setDetections(kept)
	return result
}

// setDetections replaces the detections and the person summary derived from them.
func (r *personResult) setDetections(detections []objectDetection) {
	r.Detections = detections
	r.Boxes = make([]personBox, 0)
	r.Confidence = 0
	for _, detection := range detections {
		if detection.Label == "person" {
			r.Boxes = append(r.Boxes, personBox{Confidence: detection.Confidence, BBox: detection.BBox})
			r.Confidence = max(r.Confidence, detection.Confidence)
		}
	}
	r.Detected = len(r.Boxes) > 0
}

// only returns the result as if label were the person looked for.
func (r personResult) only(label string) personResult {
	r.Boxes, r.Confidence = nil, 0
	for _, detection := range r.Detections {
		if detection.Label == label {
			r.Boxes = append(r.Boxes, personBox{Confidence: detection.Confidence, BBox: detection.BBox})
			r.Confidence = max(r.Confidence, detection.Confidence)
		}
	}
	r.Detected = len(r.Boxes) > 0
	return r
}

// labelConfidence returns the best confidence for a label; "" matches any label.
func (r personResult) labelConfidence(label string) float64 {
	best := 0.0
	for _, detection := range r.Detections {
		if label == "" || detection.Label == label {
			best = max(best, detection.Confidence)
		}
	}
	return best
}

// mergeDetections combines attempts for one event. Each label keeps the attempt
// that saw it best, so a later empty frame cannot erase a cat or person. The
// second result reports whether next is the better snapshot: a better view of a
// person or, when no person was seen, of any other object.
func mergeDetections(previous, next personResult) (personResult, bool) {
	merged := next
	if next.Status != "done" && (previous.Status == "done" || len(previous.Detections) > 0) {
		merged = previous
	}
	merged.Attempts = previous.Attempts + 1
	merged.TopScore = max(previous.TopScore, next.TopScore)
	var detections []objectDetection
	for _, detection := range previous.Detections {
		if previous.labelConfidence(detection.Label) >= next.labelConfidence(detection.Label) {
			detections = append(detections, detection)
		}
	}
	for _, detection := range next.Detections {
		if next.labelConfidence(detection.Label) > previous.labelConfidence(detection.Label) {
			detections = append(detections, detection)
		}
	}
	merged.setDetections(detections)
	label := ""
	if merged.Detected {
		label = "person"
	}
	return merged, next.labelConfidence(label) > previous.labelConfidence(label)
}

func summarizeDetections(detections []objectDetection) string {
	counts := map[string]int{}
	var order []string
	for _, detection := range detections {
		if counts[detection.Label] == 0 {
			order = append(order, detection.Label)
		}
		counts[detection.Label]++
	}
	if len(order) == 0 {
		return "none"
	}
	parts := make([]string, 0, len(order))
	for _, label := range order {
		parts = append(parts, fmt.Sprintf("%s:%d", label, counts[label]))
	}
	return strings.Join(parts, ",")
}

func callPersonDetector(client *http.Client, baseURL string, image []byte) personResult {
	return callPersonDetectorContext(context.Background(), client, baseURL, image)
}

func callPersonDetectorWithROI(client *http.Client, baseURL string, image []byte, bbox *[4]float64, threshold float64, classes []string) personResult {
	return callPersonDetectorRequest(context.Background(), client, baseURL, image, bbox, threshold, classes)
}

func callPersonDetectorContext(ctx context.Context, client *http.Client, baseURL string, image []byte) personResult {
	return callPersonDetectorRequest(ctx, client, baseURL, image, nil, 0, nil)
}

func callPersonDetectorRequest(ctx context.Context, client *http.Client, baseURL string, image []byte, bbox *[4]float64, threshold float64, classes []string) personResult {
	url := strings.TrimRight(baseURL, "/") + "/detect"
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(image))
	if err != nil {
		return personResult{Status: "error", Error: redactSecrets(err.Error())}
	}
	req.Header.Set("Content-Type", "image/jpeg")
	if bbox != nil {
		req.Header.Set("X-Motion-BBox", fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", bbox[0], bbox[1], bbox[2], bbox[3]))
	}
	if threshold > 0 {
		req.Header.Set("X-Person-Threshold", fmt.Sprintf("%.4f", threshold))
	}
	if len(classes) > 0 {
		req.Header.Set("X-Detect-Classes", strings.Join(classes, ","))
	}
	resp, err := client.Do(req)
	if err != nil {
		return personResult{Status: "error", Error: "detector unreachable"}
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return personResult{Status: "error", Error: "detector read failed"}
	}
	if resp.StatusCode != http.StatusOK {
		message := fmt.Sprintf("detector returned HTTP %d", resp.StatusCode)
		var errorBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &errorBody) == nil && errorBody.Error != "" {
			message += ": " + errorBody.Error
		}
		return personResult{Status: "error", Error: redactSecrets(message)}
	}
	var parsed struct {
		Model          string            `json:"model"`
		InferenceMs    float64           `json:"inferenceMs"`
		ImageWidth     int               `json:"imageWidth"`
		ImageHeight    int               `json:"imageHeight"`
		Threshold      float64           `json:"threshold"`
		TopPersonScore float64           `json:"topPersonScore"`
		Passes         int               `json:"passes"`
		Persons        []personBox       `json:"persons"`
		Detections     []objectDetection `json:"detections"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return personResult{Status: "error", Error: "detector returned invalid JSON"}
	}
	detections := parsed.Detections
	if len(detections) == 0 && len(parsed.Persons) > 0 {
		for _, person := range parsed.Persons {
			detections = append(detections, objectDetection{Label: "person", Confidence: person.Confidence, BBox: person.BBox})
		}
	}
	result := personResult{
		Status:      "done",
		Model:       parsed.Model,
		InferenceMs: parsed.InferenceMs,
		ImageWidth:  parsed.ImageWidth,
		ImageHeight: parsed.ImageHeight,
		TopScore:    parsed.TopPersonScore,
		Passes:      parsed.Passes,
		Threshold:   parsed.Threshold,
	}
	result.setDetections(detections)
	return result
}
