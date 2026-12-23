package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

const (
	motionGridWidth  = 64
	motionGridHeight = 36
)

type motionEvent struct {
	SchemaVersion int          `json:"schemaVersion"`
	ID            int64        `json:"id"`
	CameraID      string       `json:"cameraId,omitempty"`
	CameraName    string       `json:"cameraName,omitempty"`
	Type          string       `json:"type,omitempty"`
	Source        string       `json:"source,omitempty"`
	Time          time.Time    `json:"time"`
	Score         float64      `json:"score"`
	Width         int          `json:"width,omitempty"`
	Height        int          `json:"height,omitempty"`
	SnapshotBytes int          `json:"snapshotBytes,omitempty"`
	Person        personResult `json:"person"`
}

type personBox struct {
	Confidence float64    `json:"confidence"`
	BBox       [4]float64 `json:"bbox"`
}

type personResult struct {
	Status      string            `json:"status"`
	Detected    bool              `json:"detected"`
	Confidence  float64           `json:"confidence,omitempty"`
	Boxes       []personBox       `json:"boxes,omitempty"`
	Detections  []objectDetection `json:"detections,omitempty"`
	Model       string            `json:"model,omitempty"`
	InferenceMs float64           `json:"inferenceMs,omitempty"`
	ImageWidth  int               `json:"imageWidth,omitempty"`
	ImageHeight int               `json:"imageHeight,omitempty"`
	TopScore    float64           `json:"topScore,omitempty"`
	Attempts    int               `json:"attempts,omitempty"`
	Passes      int               `json:"passes,omitempty"`
	Threshold   float64           `json:"threshold,omitempty"`
	Error       string            `json:"error,omitempty"`
}

type objectDetection struct {
	Label      string     `json:"label"`
	Confidence float64    `json:"confidence"`
	BBox       [4]float64 `json:"bbox"`
}

type savedMotionEvent struct {
	event    motionEvent
	snapshot []byte
}

type motionStatus struct {
	Running            bool       `json:"running"`
	State              string     `json:"state"`
	Error              string     `json:"error,omitempty"`
	StreamPath         string     `json:"streamPath"`
	IntervalMs         int        `json:"intervalMs"`
	Threshold          float64    `json:"threshold"`
	PixelDelta         int        `json:"pixelDelta"`
	CooldownSeconds    int        `json:"cooldownSeconds"`
	Samples            uint64     `json:"samples"`
	Events             uint64     `json:"events"`
	RetainedEvents     int        `json:"retainedEvents"`
	LastScore          float64    `json:"lastScore"`
	LastSampleAt       *time.Time `json:"lastSampleAt,omitempty"`
	LastEventAt        *time.Time `json:"lastEventAt,omitempty"`
	CPUPercent         float64    `json:"cpuPercent"`
	RSSMB              float64    `json:"rssMB"`
	Goroutines         int        `json:"goroutines"`
	DetectorDropped    uint64     `json:"detectorDropped"`
	DetectorErrors     uint64     `json:"detectorErrors"`
	DetectorInferences uint64     `json:"detectorInferences"`
	DetectorPersonHits uint64     `json:"detectorPersonHits"`
	DetectorLastMs     float64    `json:"detectorLastMs"`
	EventDataDir       string     `json:"eventDataDir,omitempty"`
	StoreSnapshots     bool       `json:"storeSnapshots"`
	RetentionHours     int        `json:"retentionHours"`
	MaxEvents          int        `json:"maxEvents"`
	MediaQuotaMB       int        `json:"mediaQuotaMB"`
	StorageEvents      int        `json:"storageEvents"`
	StorageMediaMB     float64    `json:"storageMediaMB"`
	DiskFreeMB         float64    `json:"diskFreeMB"`
	LowDisk            bool       `json:"lowDisk"`
}

type motionDetector struct {
	cfg            Config
	detectorURL    string
	detectorClient *http.Client
	detectQueue    chan struct{}
	store          *eventStore

	mu                 sync.Mutex
	running            bool
	cancel             context.CancelFunc
	done               chan struct{}
	state              string
	errText            string
	samples            uint64
	eventCount         uint64
	lastScore          float64
	lastSampleAt       time.Time
	lastEventAt        time.Time
	prevGrid           []uint8
	events             []*savedMotionEvent
	byID               map[int64]*savedMotionEvent
	nextID             int64
	cpuPercent         float64
	rssMB              float64
	prevCPUTotal       float64
	prevCPUTime        time.Time
	detectorDropped    uint64
	detectorErrors     uint64
	detectorInferences uint64
	detectorPersonHits uint64
	detectorLastMs     float64
}

func newMotionDetector(cfg Config) *motionDetector {
	if cfg.MotionIntervalMs < 250 {
		cfg.MotionIntervalMs = 250
	}
	if cfg.MotionThreshold <= 0 || cfg.MotionThreshold > 1 {
		cfg.MotionThreshold = 0.03
	}
	if cfg.MotionPixelDelta <= 0 {
		cfg.MotionPixelDelta = 25
	}
	if cfg.MotionCooldownSeconds < 0 {
		cfg.MotionCooldownSeconds = 0
	}
	if cfg.MotionMaxEvents <= 0 {
		cfg.MotionMaxEvents = 200
	}
	if cfg.MotionBurstFrames <= 0 {
		cfg.MotionBurstFrames = 3
	}
	if cfg.MotionBurstFrames > 5 {
		cfg.MotionBurstFrames = 5
	}
	if cfg.MotionBurstWindowMs < 1000 {
		cfg.MotionBurstWindowMs = 3500
	}
	if cfg.MotionWindowFrames <= 0 {
		cfg.MotionWindowFrames = 4
	}
	if cfg.MotionWindowFrames > 10 {
		cfg.MotionWindowFrames = 10
	}
	if cfg.EventPersonThreshold <= 0 || cfg.EventPersonThreshold > 1 {
		cfg.EventPersonThreshold = 0.40
	}
	if len(cfg.DetectorClasses) == 0 {
		cfg.DetectorClasses = defaultDetectorClasses()
	}
	detector := &motionDetector{
		cfg:            cfg,
		detectorURL:    strings.TrimRight(cfg.DetectorURL, "/"),
		detectorClient: &http.Client{Timeout: 8 * time.Second},
		detectQueue:    make(chan struct{}, 1),
		state:          "stopped",
		byID:           map[int64]*savedMotionEvent{},
		events:         []*savedMotionEvent{},
	}
	if cfg.EventDataDir != "" {
		retention := time.Duration(cfg.EventRetentionHours) * time.Hour
		if retention <= 0 {
			retention = 72 * time.Hour
		}
		maxMediaBytes := int64(cfg.EventMaxMediaMB) * 1024 * 1024
		if maxMediaBytes <= 0 {
			maxMediaBytes = 100 * 1024 * 1024
		}
		minFreeBytes := int64(cfg.EventMinFreeMB) * 1024 * 1024
		if minFreeBytes <= 0 {
			minFreeBytes = 500 * 1024 * 1024
		}
		store, err := newEventStore(cfg.EventDataDir, retention, cfg.MotionMaxEvents, maxMediaBytes, minFreeBytes)
		if err != nil {
			log.Printf("storage: disabled (%s)", redactSecrets(err.Error()))
		} else {
			detector.store = store
			now := time.Now()
			if _, err := store.Cleanup(now); err != nil {
				log.Printf("storage: cleanup failed: %s", err.Error())
			}
			events, err := store.LoadEvents()
			if err != nil {
				log.Printf("storage: load failed: %s", err.Error())
			} else {
				for _, event := range events {
					if event.Person.Status == "queued" || event.Person.Status == "running" {
						event.Person.Status = "error"
						event.Person.Error = "detector result interrupted by restart"
						_ = store.SaveEvent(event)
					}
					saved := &savedMotionEvent{event: event}
					detector.events = append(detector.events, saved)
					detector.byID[event.ID] = saved
					if event.ID > detector.nextID {
						detector.nextID = event.ID
					}
				}
				detector.eventCount = uint64(len(events))
				if len(events) > 0 {
					log.Printf("storage: loaded %d persisted event(s) from %s", len(events), cfg.EventDataDir)
				}
			}
		}
	}
	return detector
}

func (d *motionDetector) Start() error {
	d.mu.Lock()
	if d.running {
		d.mu.Unlock()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.running = true
	d.cancel = cancel
	d.done = make(chan struct{})
	d.state = "starting"
	d.errText = ""
	d.prevGrid = nil
	d.prevCPUTotal = 0
	d.prevCPUTime = time.Time{}
	done := d.done
	interval := d.cfg.MotionIntervalMs
	threshold := d.cfg.MotionThreshold
	path := d.cfg.MotionStreamPath
	d.mu.Unlock()

	log.Printf("motion: starting detection path=%s interval=%dms threshold=%.3f detector=%s", path, interval, threshold, d.detectorURL)
	go func() {
		defer close(done)
		d.run(ctx)
	}()
	return nil
}

func (d *motionDetector) Stop() {
	d.mu.Lock()
	if !d.running {
		d.mu.Unlock()
		return
	}
	cancel := d.cancel
	done := d.done
	d.state = "stopping"
	d.mu.Unlock()
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
	}
}

func (d *motionDetector) run(ctx context.Context) {
	// Clear prevGrid at start; first sample establishes the baseline.
	var burstEventID int64
	var burstRemaining int
	var burstUntil time.Time
	var burstBox *[4]float64
	d.mu.Lock()
	cfg := d.cfg
	d.mu.Unlock()
	windowFrames := cfg.MotionWindowFrames
	history := make([][]uint8, 0, windowFrames+1)
	var errorBackoff time.Duration
	interval := time.Duration(cfg.MotionIntervalMs) * time.Millisecond
	for {
		if ctx.Err() != nil {
			break
		}
		started := time.Now()
		frame, err := fetchRTSPJPEGContext(ctx, cfg, cfg.MotionStreamPath)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			d.recordError(err)
			if errorBackoff == 0 {
				errorBackoff = interval * 2
			} else {
				errorBackoff *= 2
				if errorBackoff > 15*time.Second {
					errorBackoff = 15 * time.Second
				}
			}
			wait := interval
			if errorBackoff > wait {
				wait = errorBackoff
			}
			if !sleepContext(ctx, wait) {
				break
			}
			continue
		}
		grid, width, height, err := gridFromJPEG(frame)
		if err != nil {
			if ctx.Err() != nil {
				break
			}
			d.recordError(err)
			if errorBackoff == 0 {
				errorBackoff = interval * 2
			} else {
				errorBackoff *= 2
				if errorBackoff > 15*time.Second {
					errorBackoff = 15 * time.Second
				}
			}
			if !sleepContext(ctx, interval) {
				break
			}
			continue
		}
		errorBackoff = 0
		now := time.Now()
		instantScore := 0.0
		var instantBox *[4]float64
		hasBaseline := len(d.prevGrid) == len(grid)
		if hasBaseline {
			instantScore, instantBox = gridDiffWithBoxMasked(d.prevGrid, grid, cfg.MotionPixelDelta, cfg.IgnoreRegions)
		}
		windowScore := 0.0
		var windowBox *[4]float64
		if len(history) >= windowFrames {
			windowScore, windowBox = gridDiffWithBoxMasked(history[0], grid, cfg.MotionPixelDelta, cfg.IgnoreRegions)
		}
		score, eventBBox := instantScore, instantBox
		if windowScore > score {
			score, eventBBox = windowScore, windowBox
		}
		history = append(history, grid)
		if len(history) > windowFrames {
			history = history[1:]
		}
		d.mu.Lock()
		d.prevGrid = grid
		d.mu.Unlock()

		d.recordSample(score, now)
		d.mu.Lock()
		cooldown := time.Duration(cfg.MotionCooldownSeconds) * time.Second
		lastEvent := d.lastEventAt
		d.mu.Unlock()
		if hasBaseline && score >= cfg.MotionThreshold && (lastEvent.IsZero() || now.Sub(lastEvent) >= cooldown) {
			eventFrame := frame
			if len(cfg.IgnoreRegions) > 0 {
				eventFrame = applyPrivacyMasks(frame, cfg.IgnoreRegions)
			}
			if eventID, ok := d.recordEvent(eventFrame, score, now, width, height); ok {
				log.Printf("motion: event id=%d detail instant=%.3f window=%.3f windowFrames=%d", eventID, instantScore, windowScore, windowFrames)
				d.schedulePersonDetection(eventID, append([]byte(nil), eventFrame...), eventBBox, false)
				if cfg.MotionBurstFrames > 1 {
					burstEventID = eventID
					burstRemaining = cfg.MotionBurstFrames - 1
					burstUntil = now.Add(time.Duration(cfg.MotionBurstWindowMs) * time.Millisecond)
					burstBox = eventBBox
				}
			}
		} else if burstEventID != 0 && burstRemaining > 0 && now.Before(burstUntil) {
			if d.eventDetected(burstEventID) {
				burstEventID = 0
				burstRemaining = 0
				burstBox = nil
			} else {
				eventFrame := frame
				if len(cfg.IgnoreRegions) > 0 {
					eventFrame = applyPrivacyMasks(frame, cfg.IgnoreRegions)
				}
				d.schedulePersonDetection(burstEventID, append([]byte(nil), eventFrame...), burstBox, true)
				burstRemaining--
				if burstRemaining == 0 {
					burstEventID = 0
					burstBox = nil
				}
			}
		} else if burstEventID != 0 && !now.Before(burstUntil) {
			burstEventID = 0
			burstRemaining = 0
			burstBox = nil
		}
		d.updateProcStats(now)

		wait := interval - time.Since(started)
		if wait < 100*time.Millisecond {
			wait = 100 * time.Millisecond
		}
		if !sleepContext(ctx, wait) {
			break
		}
	}
	d.mu.Lock()
	d.running = false
	d.cancel = nil
	d.state = "stopped"
	d.errText = ""
	if !d.lastSampleAt.IsZero() {
		d.state = "stopped"
	}
	samples := d.samples
	events := d.eventCount
	d.mu.Unlock()
	log.Printf("motion: detection stopped samples=%d events=%d", samples, events)
}

func (d *motionDetector) recordSample(score float64, now time.Time) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.samples++
	d.lastScore = score
	d.lastSampleAt = now
	d.state = "running"
	d.errText = ""
}

func (d *motionDetector) recordError(err error) {
	message := redactSecrets(err.Error())
	d.mu.Lock()
	changed := d.errText != message
	d.state = "error"
	d.errText = message
	d.mu.Unlock()
	if changed {
		log.Printf("motion: sample error: %s", message)
	}
}

func (d *motionDetector) recordEvent(frame []byte, score float64, now time.Time, width, height int) (int64, bool) {
	return d.recordEventWithSource(frame, score, now, width, height, "motion")
}

func (d *motionDetector) recordEventWithSource(frame []byte, score float64, now time.Time, width, height int, source string) (int64, bool) {
	d.mu.Lock()
	d.nextID++
	person := personResult{Status: "disabled"}
	if d.detectorURL != "" {
		person.Status = "queued"
	}
	eventType := "motion"
	if source == "manual" {
		eventType = "snapshot"
	}
	storeSnapshots := d.cfg.StoreEventSnapshots
	event := motionEvent{
		SchemaVersion: eventSchemaVersion,
		ID:            d.nextID,
		CameraID:      d.cfg.CameraID,
		CameraName:    d.cfg.CameraName,
		Type:          eventType,
		Source:        source,
		Time:          now.UTC(),
		Score:         score,
		Width:         width,
		Height:        height,
		Person:        person,
	}
	if storeSnapshots {
		event.SnapshotBytes = len(frame)
	}
	saved := &savedMotionEvent{event: event}
	if d.store == nil && storeSnapshots {
		saved.snapshot = append([]byte(nil), frame...)
	}
	d.events = append(d.events, saved)
	d.byID[event.ID] = saved
	if d.store == nil {
		for len(d.events) > d.cfg.MotionMaxEvents {
			old := d.events[0]
			d.events = d.events[1:]
			delete(d.byID, old.event.ID)
		}
	}
	d.eventCount++
	d.lastEventAt = now
	eventID := event.ID
	detectorEnabled := d.detectorURL != ""
	store := d.store
	d.mu.Unlock()

	log.Printf("motion: event id=%d score=%.3f size=%dx%d", eventID, score, width, height)
	if store != nil {
		if storeSnapshots {
			if err := store.SaveSnapshot(eventID, frame); err != nil {
				log.Printf("storage: save snapshot id=%d failed: %s", eventID, err.Error())
			}
		}
		if err := store.SaveEvent(event); err != nil {
			log.Printf("storage: save event id=%d failed: %s", eventID, err.Error())
		}
		if removed, err := store.Cleanup(time.Now()); err != nil {
			log.Printf("storage: cleanup failed: %s", err.Error())
		} else if len(removed) > 0 {
			d.removeEvents(removed)
		}
	}
	return eventID, detectorEnabled
}

func (d *motionDetector) DeleteEvent(id int64) bool {
	d.mu.Lock()
	_, exists := d.byID[id]
	delete(d.byID, id)
	if exists {
		kept := d.events[:0]
		for _, saved := range d.events {
			if saved.event.ID != id {
				kept = append(kept, saved)
			}
		}
		d.events = kept
	}
	store := d.store
	d.mu.Unlock()
	if store != nil {
		if err := store.DeleteEvent(id); err != nil {
			log.Printf("storage: delete event id=%d failed: %s", id, err.Error())
		}
	}
	return exists
}

func (d *motionDetector) ClearEvents() int {
	d.mu.Lock()
	count := len(d.events)
	d.events = []*savedMotionEvent{}
	d.byID = map[int64]*savedMotionEvent{}
	store := d.store
	d.mu.Unlock()
	if store != nil {
		if err := store.DeleteAll(); err != nil {
			log.Printf("storage: clear events failed: %s", err.Error())
		}
	}
	return count
}

func (d *motionDetector) UpdateSettings(cfg Config) {
	wasRunning := d.Status().Running
	if wasRunning {
		d.Stop()
	}
	d.mu.Lock()
	d.cfg = cfg
	d.detectorURL = strings.TrimRight(cfg.DetectorURL, "/")
	d.mu.Unlock()
	if d.store != nil {
		retention := time.Duration(cfg.EventRetentionHours) * time.Hour
		if retention <= 0 {
			retention = 72 * time.Hour
		}
		maxMediaBytes := int64(cfg.EventMaxMediaMB) * 1024 * 1024
		if maxMediaBytes <= 0 {
			maxMediaBytes = 100 * 1024 * 1024
		}
		minFreeBytes := int64(cfg.EventMinFreeMB) * 1024 * 1024
		if minFreeBytes <= 0 {
			minFreeBytes = 500 * 1024 * 1024
		}
		d.store.UpdateLimits(retention, cfg.MotionMaxEvents, maxMediaBytes, minFreeBytes)
		d.CleanupStorage()
	}
	if wasRunning {
		if err := d.Start(); err != nil {
			log.Printf("motion: restart after settings failed: %s", err.Error())
		}
	}
}

func (d *motionDetector) CleanupStorage() {
	if d.store == nil {
		return
	}
	removed, err := d.store.Cleanup(time.Now())
	if err != nil {
		log.Printf("storage: periodic cleanup failed: %s", err.Error())
		return
	}
	if len(removed) > 0 {
		d.removeEvents(removed)
	}
}

func (d *motionDetector) removeEvents(ids []int64) {
	if len(ids) == 0 {
		return
	}
	remove := map[int64]bool{}
	for _, id := range ids {
		remove[id] = true
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, id := range ids {
		delete(d.byID, id)
	}
	kept := d.events[:0]
	for _, saved := range d.events {
		if !remove[saved.event.ID] {
			kept = append(kept, saved)
		}
	}
	d.events = kept
}

func (d *motionDetector) schedulePersonDetection(eventID int64, image []byte, bbox *[4]float64, followUp bool) {
	select {
	case d.detectQueue <- struct{}{}:
		go func() {
			defer func() { <-d.detectQueue }()
			d.runPersonDetection(eventID, image, bbox, followUp)
		}()
	default:
		d.mu.Lock()
		d.detectorDropped++
		if saved, ok := d.byID[eventID]; ok && !saved.event.Person.Detected && !followUp {
			saved.event.Person = personResult{Status: "dropped", Error: "detector busy"}
		}
		d.mu.Unlock()
		log.Printf("detector: event id=%d dropped (detector busy) followUp=%v", eventID, followUp)
	}
}

func (d *motionDetector) eventDetected(eventID int64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	saved, ok := d.byID[eventID]
	return ok && saved.event.Person.Detected
}

func (d *motionDetector) runPersonDetection(eventID int64, image []byte, bbox *[4]float64, followUp bool) {
	d.mu.Lock()
	threshold := d.cfg.EventPersonThreshold
	classes := append([]string(nil), d.cfg.DetectorClasses...)
	detectorURL := d.detectorURL
	d.mu.Unlock()
	result := callPersonDetectorWithROI(d.detectorClient, detectorURL, image, bbox, threshold, classes)
	raw := result
	logPrefix := fmt.Sprintf("detector: event id=%d", eventID)
	if bbox != nil {
		log.Printf("%s roi=[%.2f,%.2f,%.2f,%.2f] followUp=%v", logPrefix, bbox[0], bbox[1], bbox[2], bbox[3], followUp)
	}
	d.mu.Lock()
	saved, ok := d.byID[eventID]
	if !ok {
		d.mu.Unlock()
		return
	}
	previous := saved.event.Person
	attempts := previous.Attempts + 1
	topScore := previous.TopScore
	snapshotChanged := false
	storeSnapshots := d.cfg.StoreEventSnapshots
	if result.Status == "done" {
		d.detectorInferences++
		d.detectorLastMs = result.InferenceMs
		if result.TopScore > topScore {
			topScore = result.TopScore
		}
		if result.Detected && (!previous.Detected || result.Confidence >= previous.Confidence) {
			if !previous.Detected {
				d.detectorPersonHits++
			}
			saved.event.Width = result.ImageWidth
			saved.event.Height = result.ImageHeight
			if storeSnapshots {
				saved.event.SnapshotBytes = len(image)
				if d.store == nil {
					saved.snapshot = append([]byte(nil), image...)
				} else {
					snapshotChanged = true
				}
			}
			result.Attempts = attempts
			result.TopScore = topScore
			saved.event.Person = result
		} else if previous.Detected {
			previous.Attempts = attempts
			previous.TopScore = topScore
			saved.event.Person = previous
		} else {
			result.Attempts = attempts
			result.TopScore = topScore
			saved.event.Person = result
		}
	} else {
		d.detectorErrors++
		if previous.Detected {
			previous.Attempts = attempts
			previous.TopScore = topScore
			saved.event.Person = previous
		} else {
			result.Attempts = attempts
			result.TopScore = topScore
			saved.event.Person = result
		}
	}
	best := saved.event.Person
	updatedEvent := saved.event
	store := d.store
	d.mu.Unlock()
	if store != nil {
		if snapshotChanged && storeSnapshots {
			if err := store.SaveSnapshot(eventID, image); err != nil {
				log.Printf("storage: update snapshot id=%d failed: %s", eventID, err.Error())
			}
		}
		if err := store.SaveEvent(updatedEvent); err != nil {
			log.Printf("storage: update event id=%d failed: %s", eventID, err.Error())
		}
	}
	if raw.Status == "done" {
		log.Printf("%s attempt=%d detailed detected=%v confidence=%.2f top=%.2f boxes=%d detections=%s passes=%d threshold=%.2f inference=%.1fms best=%.2f bestDetected=%v model=%s",
			logPrefix, attempts, raw.Detected, raw.Confidence, topScore, len(raw.Boxes), summarizeDetections(raw.Detections), raw.Passes, raw.Threshold, raw.InferenceMs, best.Confidence, best.Detected, raw.Model)
	} else {
		log.Printf("%s attempt=%d %s error=%s", logPrefix, attempts, raw.Status, raw.Error)
	}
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
	personBoxes := make([]personBox, 0)
	for _, detection := range detections {
		if detection.Label == "person" {
			personBoxes = append(personBoxes, personBox{Confidence: detection.Confidence, BBox: detection.BBox})
		}
	}
	result := personResult{
		Status:      "done",
		Detected:    len(personBoxes) > 0,
		Boxes:       personBoxes,
		Detections:  detections,
		Model:       parsed.Model,
		InferenceMs: parsed.InferenceMs,
		ImageWidth:  parsed.ImageWidth,
		ImageHeight: parsed.ImageHeight,
		TopScore:    parsed.TopPersonScore,
		Passes:      parsed.Passes,
		Threshold:   parsed.Threshold,
	}
	for _, box := range personBoxes {
		if box.Confidence > result.Confidence {
			result.Confidence = box.Confidence
		}
	}
	return result
}

func (d *motionDetector) updateProcStats(now time.Time) {
	var ru syscall.Rusage
	cpuTotal := 0.0
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		cpuTotal = float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
	}
	rssMB := 0.0
	if data, err := os.ReadFile("/proc/self/statm"); err == nil {
		fields := strings.Fields(string(data))
		if len(fields) >= 2 {
			if pages, err := strconv.Atoi(fields[1]); err == nil {
				rssMB = float64(pages*os.Getpagesize()) / (1024 * 1024)
			}
		}
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if !d.prevCPUTime.IsZero() && now.After(d.prevCPUTime) {
		d.cpuPercent = (cpuTotal - d.prevCPUTotal) / now.Sub(d.prevCPUTime).Seconds() * 100
		if d.cpuPercent < 0 {
			d.cpuPercent = 0
		}
	}
	d.prevCPUTotal = cpuTotal
	d.prevCPUTime = now
	d.rssMB = rssMB
}

func (d *motionDetector) Status() motionStatus {
	d.mu.Lock()
	defer d.mu.Unlock()
	status := motionStatus{
		Running:            d.running,
		State:              d.state,
		Error:              d.errText,
		StreamPath:         d.cfg.MotionStreamPath,
		IntervalMs:         d.cfg.MotionIntervalMs,
		Threshold:          d.cfg.MotionThreshold,
		PixelDelta:         d.cfg.MotionPixelDelta,
		CooldownSeconds:    d.cfg.MotionCooldownSeconds,
		Samples:            d.samples,
		Events:             d.eventCount,
		RetainedEvents:     len(d.events),
		LastScore:          d.lastScore,
		CPUPercent:         d.cpuPercent,
		RSSMB:              d.rssMB,
		Goroutines:         runtime.NumGoroutine(),
		DetectorDropped:    d.detectorDropped,
		DetectorErrors:     d.detectorErrors,
		DetectorInferences: d.detectorInferences,
		DetectorPersonHits: d.detectorPersonHits,
		DetectorLastMs:     d.detectorLastMs,
		EventDataDir:       d.cfg.EventDataDir,
		StoreSnapshots:     d.cfg.StoreEventSnapshots,
		RetentionHours:     d.cfg.EventRetentionHours,
		MaxEvents:          d.cfg.MotionMaxEvents,
		MediaQuotaMB:       d.cfg.EventMaxMediaMB,
	}
	if d.store != nil {
		stats := d.store.Stats()
		status.StorageEvents = stats.Events
		status.StorageMediaMB = stats.MediaMB
		status.DiskFreeMB = stats.DiskFreeMB
		status.LowDisk = stats.LowDisk
		status.RetentionHours = stats.RetentionH
		status.MaxEvents = stats.MaxEvents
		status.MediaQuotaMB = stats.MediaQuotaMB
	}
	if !d.lastSampleAt.IsZero() {
		last := d.lastSampleAt
		status.LastSampleAt = &last
	}
	if !d.lastEventAt.IsZero() {
		last := d.lastEventAt
		status.LastEventAt = &last
	}
	return status
}

func (d *motionDetector) Events() []motionEvent {
	d.mu.Lock()
	defer d.mu.Unlock()
	result := make([]motionEvent, 0, len(d.events))
	for i := len(d.events) - 1; i >= 0; i-- {
		result = append(result, d.events[i].event)
	}
	return result
}

func (d *motionDetector) Snapshot(id int64) ([]byte, bool) {
	d.mu.Lock()
	event, ok := d.byID[id]
	store := d.store
	if !ok {
		d.mu.Unlock()
		return nil, false
	}
	if event.snapshot != nil {
		data := append([]byte(nil), event.snapshot...)
		d.mu.Unlock()
		return data, true
	}
	d.mu.Unlock()
	if store == nil {
		return nil, false
	}
	data, err := store.LoadSnapshot(id)
	if err != nil {
		return nil, false
	}
	return data, true
}

func gridFromJPEG(data []byte) ([]uint8, int, int, error) {
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, 0, 0, errors.New("decode JPEG: " + err.Error())
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if width <= 0 || height <= 0 {
		return nil, 0, 0, errors.New("empty JPEG image")
	}
	grid := make([]uint8, motionGridWidth*motionGridHeight)
	for gy := 0; gy < motionGridHeight; gy++ {
		sy := bounds.Min.Y + (gy*height+height/2)/motionGridHeight
		for gx := 0; gx < motionGridWidth; gx++ {
			sx := bounds.Min.X + (gx*width+width/2)/motionGridWidth
			r, g, b, _ := img.At(sx, sy).RGBA()
			gray := (299*(r>>8) + 587*(g>>8) + 114*(b>>8)) / 1000
			grid[gy*motionGridWidth+gx] = uint8(gray)
		}
	}
	return grid, width, height, nil
}

func applyPrivacyMasks(frame []byte, regions []regionRect) []byte {
	if len(regions) == 0 {
		return frame
	}
	img, err := jpeg.Decode(bytes.NewReader(frame))
	if err != nil {
		return frame
	}
	bounds := img.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(canvas, canvas.Bounds(), img, bounds.Min, draw.Src)
	black := image.NewUniform(color.RGBA{0, 0, 0, 255})
	for _, region := range regions {
		x1 := int(region.X1 * float64(width))
		y1 := int(region.Y1 * float64(height))
		x2 := int(region.X2 * float64(width))
		y2 := int(region.Y2 * float64(height))
		if x2 <= x1 || y2 <= y1 {
			continue
		}
		draw.Draw(canvas, image.Rect(x1, y1, x2, y2), black, image.Point{}, draw.Src)
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, canvas, &jpeg.Options{Quality: 85}); err != nil {
		return frame
	}
	return buf.Bytes()
}

func gridDiff(previous, current []uint8, pixelDelta int) float64 {
	score, _ := gridDiffWithBox(previous, current, pixelDelta)
	return score
}

func gridDiffWithBox(previous, current []uint8, pixelDelta int) (float64, *[4]float64) {
	return gridDiffWithBoxMasked(previous, current, pixelDelta, nil)
}

func gridDiffWithBoxMasked(previous, current []uint8, pixelDelta int, ignores []regionRect) (float64, *[4]float64) {
	if len(previous) == 0 || len(previous) != len(current) {
		return 0, nil
	}
	changedMask := make([]bool, len(previous))
	changed := 0
	for i := range previous {
		delta := int(previous[i]) - int(current[i])
		if delta < 0 {
			delta = -delta
		}
		if delta >= pixelDelta {
			gx, gy := i%motionGridWidth, i/motionGridWidth
			if ignoredGridCell(gx, gy, ignores) {
				continue
			}
			changedMask[i] = true
			changed++
		}
	}
	score := float64(changed) / float64(len(previous))
	if changed == 0 {
		return score, nil
	}
	type component struct {
		size                   int
		minX, minY, maxX, maxY int
	}
	visited := make([]bool, len(previous))
	var components []component
	queue := make([]int, 0, changed)
	for start := range changedMask {
		if !changedMask[start] || visited[start] {
			continue
		}
		visited[start] = true
		queue = queue[:0]
		queue = append(queue, start)
		comp := component{minX: motionGridWidth, minY: motionGridHeight, maxX: -1, maxY: -1}
		for len(queue) > 0 {
			idx := queue[0]
			queue = queue[1:]
			comp.size++
			gx, gy := idx%motionGridWidth, idx/motionGridWidth
			if gx < comp.minX {
				comp.minX = gx
			}
			if gx > comp.maxX {
				comp.maxX = gx
			}
			if gy < comp.minY {
				comp.minY = gy
			}
			if gy > comp.maxY {
				comp.maxY = gy
			}
			for _, neighbor := range [][2]int{{gx - 1, gy}, {gx + 1, gy}, {gx, gy - 1}, {gx, gy + 1}} {
				nx, ny := neighbor[0], neighbor[1]
				if nx < 0 || nx >= motionGridWidth || ny < 0 || ny >= motionGridHeight {
					continue
				}
				ni := ny*motionGridWidth + nx
				if changedMask[ni] && !visited[ni] {
					visited[ni] = true
					queue = append(queue, ni)
				}
			}
		}
		components = append(components, comp)
	}
	if len(components) == 0 {
		return score, nil
	}
	maxSize := 0
	for _, comp := range components {
		if comp.size > maxSize {
			maxSize = comp.size
		}
	}
	minSize := maxSize / 4
	if minSize < 1 {
		minSize = 1
	}
	minX, minY := motionGridWidth, motionGridHeight
	maxX, maxY := -1, -1
	for _, comp := range components {
		if comp.size < minSize {
			continue
		}
		if comp.minX < minX {
			minX = comp.minX
		}
		if comp.minY < minY {
			minY = comp.minY
		}
		if comp.maxX > maxX {
			maxX = comp.maxX
		}
		if comp.maxY > maxY {
			maxY = comp.maxY
		}
	}
	if maxX < 0 {
		return score, nil
	}
	box := [4]float64{
		float64(minX) / motionGridWidth,
		float64(minY) / motionGridHeight,
		float64(maxX+1) / motionGridWidth,
		float64(maxY+1) / motionGridHeight,
	}
	return score, &box
}

func ignoredGridCell(gx, gy int, ignores []regionRect) bool {
	if len(ignores) == 0 {
		return false
	}
	cx := (float64(gx) + 0.5) / motionGridWidth
	cy := (float64(gy) + 0.5) / motionGridHeight
	for _, region := range ignores {
		if cx >= region.X1 && cx <= region.X2 && cy >= region.Y1 && cy <= region.Y2 {
			return true
		}
	}
	return false
}
