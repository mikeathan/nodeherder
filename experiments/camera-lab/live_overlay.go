package main

import (
	"context"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

type liveDetection struct {
	Enabled       bool              `json:"enabled"`
	Running       bool              `json:"running"`
	Status        string            `json:"status"`
	Error         string            `json:"error,omitempty"`
	Time          *time.Time        `json:"time,omitempty"`
	ImageWidth    int               `json:"imageWidth,omitempty"`
	ImageHeight   int               `json:"imageHeight,omitempty"`
	Persons       []personBox       `json:"persons,omitempty"`
	Detections    []objectDetection `json:"detections,omitempty"`
	MaxConfidence float64           `json:"maxConfidence,omitempty"`
	InferenceMs   float64           `json:"inferenceMs,omitempty"`
	Model         string            `json:"model,omitempty"`
	Inferences    uint64            `json:"inferences"`
	Errors        uint64            `json:"errors"`
}

type liveOverlay struct {
	mgr         *liveManager
	cfg         Config
	detectorURL string
	threshold   float64
	classes     []string
	shared      *sharedDetector

	mu           sync.Mutex
	enabled      bool
	cancel       context.CancelFunc
	done         chan struct{}
	inferences   uint64
	errors       uint64
	latest       liveDetection
	lastLogError string
	lastViewedAt time.Time
}

// overlayViewTimeout pauses inference once no page asks for the boxes, so a
// closed or hidden tab cannot keep the model running around the clock.
const overlayViewTimeout = 10 * time.Second

func newLiveOverlay(mgr *liveManager, cfg Config, shared *sharedDetector) *liveOverlay {
	threshold := cfg.OverlayPersonThreshold
	if threshold <= 0 || threshold > 1 {
		threshold = 0.45
	}
	classes := append([]string(nil), cfg.DetectorClasses...)
	if len(classes) == 0 {
		classes = defaultDetectorClasses()
	}
	return &liveOverlay{
		mgr:         mgr,
		cfg:         cfg,
		detectorURL: strings.TrimRight(cfg.DetectorURL, "/"),
		threshold:   threshold,
		classes:     classes,
		shared:      shared,
		latest:      liveDetection{Status: "disabled"},
	}
}

func (o *liveOverlay) SetDetection(threshold float64, classes []string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	if threshold > 0 && threshold < 1 {
		o.threshold = threshold
	}
	if len(classes) > 0 {
		o.classes = append([]string(nil), classes...)
	}
}

func (o *liveOverlay) Enable() {
	o.mu.Lock()
	if o.enabled {
		o.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	o.enabled = true
	o.lastViewedAt = time.Now()
	o.cancel = cancel
	o.done = make(chan struct{})
	o.latest = liveDetection{Enabled: true, Running: true, Status: "starting", Inferences: o.inferences, Errors: o.errors}
	done := o.done
	path := o.cfg.MotionStreamPath
	o.mu.Unlock()

	frames, unsubscribe := o.mgr.subscribe(path, time.Second)
	log.Printf("overlay: live person overlay enabled path=%s", path)
	go func() {
		defer close(done)
		o.run(ctx, frames, unsubscribe)
	}()
}

func (o *liveOverlay) Disable() {
	o.mu.Lock()
	if !o.enabled {
		o.mu.Unlock()
		return
	}
	cancel := o.cancel
	done := o.done
	o.enabled = false
	o.cancel = nil
	o.latest = liveDetection{Enabled: false, Running: false, Status: "disabled", Inferences: o.inferences, Errors: o.errors}
	o.mu.Unlock()
	cancel()
	select {
	case <-done:
	case <-time.After(1500 * time.Millisecond):
	}
	log.Printf("overlay: live person overlay disabled")
}

func (o *liveOverlay) run(ctx context.Context, frames <-chan []byte, unsubscribe func()) {
	defer unsubscribe()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()
	var pending []byte
	var retryAt time.Time
	var errorBackoff time.Duration
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-frames:
			if !ok {
				return
			}
			pending = frame
		case <-ticker.C:
			if pending == nil || time.Now().Before(retryAt) {
				continue
			}
			o.mu.Lock()
			if time.Since(o.lastViewedAt) > overlayViewTimeout {
				o.mu.Unlock()
				continue
			}
			frame := pending
			pending = nil
			threshold := o.threshold
			classes := append([]string(nil), o.classes...)
			o.mu.Unlock()
			result := o.shared.Detect(ctx, inferenceOverlay, o.detectorURL, frame, threshold, classes, []string{"person"})
			now := time.Now()
			o.mu.Lock()
			detection := liveDetection{
				Enabled:    true,
				Running:    true,
				Inferences: o.inferences,
				Errors:     o.errors,
			}
			if result.Status == "done" {
				errorBackoff = 0
				retryAt = time.Time{}
				o.inferences++
				detection.Status = "ok"
				detection.Time = &now
				detection.ImageWidth = result.ImageWidth
				detection.ImageHeight = result.ImageHeight
				detection.Persons = result.Boxes
				detection.Detections = result.Detections
				detection.MaxConfidence = result.Confidence
				detection.InferenceMs = result.InferenceMs
				detection.Model = result.Model
				detection.Inferences = o.inferences
				o.lastLogError = ""
			} else {
				o.errors++
				detection.Status = "error"
				detection.Error = result.Error
				detection.Time = &now
				detection.Errors = o.errors
				if errorBackoff == 0 {
					errorBackoff = 2 * time.Second
				} else {
					errorBackoff *= 2
					if errorBackoff > 10*time.Second {
						errorBackoff = 10 * time.Second
					}
				}
				retryAt = now.Add(errorBackoff)
				if o.lastLogError != result.Error {
					o.lastLogError = result.Error
					log.Printf("overlay: detector error (retry in %s): %s", errorBackoff, result.Error)
				}
			}
			o.latest = detection
			o.mu.Unlock()
		}
	}
}

// Status returns the latest boxes and marks the overlay as being viewed.
func (o *liveOverlay) Status() liveDetection {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.lastViewedAt = time.Now()
	if !o.enabled {
		return liveDetection{Enabled: false, Running: false, Status: "disabled", Inferences: o.inferences, Errors: o.errors}
	}
	status := o.latest
	status.Enabled = true
	status.Running = true
	status.Inferences = o.inferences
	status.Errors = o.errors
	return status
}

func (a *App) handleLiveOverlay(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, a.overlay.Status())
	case http.MethodPost:
		if !requireMutation(w, r) {
			return
		}
		if r.URL.Query().Get("enabled") == "1" {
			a.overlay.Enable()
		} else {
			a.overlay.Disable()
		}
		writeJSON(w, http.StatusOK, a.overlay.Status())
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}
