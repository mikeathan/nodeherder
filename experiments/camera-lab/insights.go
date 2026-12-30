package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

type insightFeature struct {
	Enabled    bool       `json:"enabled"`
	State      string     `json:"state"`
	Label      string     `json:"label"`
	Verdict    string     `json:"verdict,omitempty"` // upright or slouching, for posture
	Detail     string     `json:"detail,omitempty"`
	Issues     []string   `json:"issues,omitempty"`
	Confidence float64    `json:"confidence,omitempty"`
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type insightsStatus struct {
	Running         bool               `json:"running"`
	PoseActive      bool               `json:"poseActive"`
	PoseError       string             `json:"poseError,omitempty"`
	ImageWidth      int                `json:"imageWidth,omitempty"`
	ImageHeight     int                `json:"imageHeight,omitempty"`
	Landmarks       []poseLandmark     `json:"landmarks,omitempty"`
	Presence        insightFeature     `json:"presence"`
	Pets            insightFeature     `json:"pets"`
	Posture         insightFeature     `json:"posture"`
	Gesture         insightFeature     `json:"gesture"`
	HandGesture     insightFeature     `json:"handGesture"`
	Rest            insightFeature     `json:"rest"`
	Findings        []string           `json:"findings,omitempty"`
	PostureBaseline *postureBaseline   `json:"postureBaseline,omitempty"`
	Calibration     *calibrationStatus `json:"calibration,omitempty"`
	UpdatedAt       *time.Time         `json:"updatedAt,omitempty"`
}

type insightManager struct {
	lifecycleMu sync.Mutex
	mu          sync.Mutex
	cfg         Config
	live        *liveManager
	pose        *poseGateway
	activity    *sceneActivity
	shared      *sharedDetector
	client      *http.Client

	running bool
	cancel  context.CancelFunc
	done    chan struct{}

	updated         chan struct{} // closed and replaced on every change
	waitingFor      string        // what startup still needs; empty once checks run
	presence        insightFeature
	pets            insightFeature
	posture         insightFeature
	gesture         insightFeature
	handGesture     insightFeature
	rest            insightFeature
	poseActive      bool
	poseError       string
	landmarks       []poseLandmark
	imageW          int
	imageH          int
	updatedAt       time.Time
	calibration     *postureCalibration
	signals         *cameraSignals
	view            *cameraView // nil when the camera cannot turn
	calibrationWait time.Duration
	calibrationTime time.Duration
	modelWait       time.Duration // how long one failing model may hold back the rest
	lastPosition    rememberedPosition
	postureTrace    []string // what "Log it" shows
	autoPosture     *autoPostureState
	positionRefs    *positionReferences
}

func newInsightManager(cfg Config, live *liveManager, pose *poseGateway, activity *sceneActivity, shared *sharedDetector) *insightManager {
	return &insightManager{
		cfg:             cfg,
		live:            live,
		pose:            pose,
		activity:        activity,
		shared:          shared,
		client:          &http.Client{Timeout: 8 * time.Second},
		updated:         make(chan struct{}),
		signals:         newCameraSignals("", modePixel, nil),
		calibrationWait: 5 * time.Second,
		calibrationTime: 3 * time.Second,
		calibration:     &postureCalibration{},
		modelWait:       2 * time.Minute,
		autoPosture:     newAutoPostureState(),
		positionRefs:    newPositionReferences(),
	}
}

// notifyLocked wakes everyone waiting on updates.
func (m *insightManager) notifyLocked() {
	close(m.updated)
	m.updated = make(chan struct{})
}

// updates returns a channel that closes on the next change.
func (m *insightManager) updates() <-chan struct{} {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.updated
}

func (m *insightManager) Start() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	alreadyRunning := m.running && m.cancel != nil
	m.running = true
	m.mu.Unlock()
	if !alreadyRunning {
		m.startRunLocked()
	}
}

func (m *insightManager) Stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	m.running = false
	m.mu.Unlock()
	m.cancelCalibration()
	m.stopRunLocked()
}

func (m *insightManager) UpdateSettings(cfg Config) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
	if !cfg.InsightPostureEnabled {
		m.cancelCalibration()
	}
	m.stopRunLocked()
	m.startRunLocked()
}

// SetPostureBaseline takes effect without a restart, which would forget the
// position and direction measured so far.
func (m *insightManager) SetPostureBaseline(baseline *postureBaseline) {
	m.mu.Lock()
	m.cfg.PostureBaseline = copyPostureBaseline(baseline)
	m.notifyLocked()
	m.mu.Unlock()
}

// postureBaseline returns the saved baselines; callers must not change them.
func (m *insightManager) postureBaseline() *postureBaseline {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cfg.PostureBaseline
}

// recentPostureTrace returns one line of measurements per second.
func (m *insightManager) recentPostureTrace() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.postureTrace...)
}

func (m *insightManager) setPostureTrace(trace []string) {
	m.mu.Lock()
	m.postureTrace = trace
	m.mu.Unlock()
}

// rememberedPosition carries what was last seen over a restart of the checks,
// which every settings change causes. A seated person whose legs are hidden
// could not be told from a standing one otherwise.
type rememberedPosition struct {
	position positionTracker
	view     viewTracker
	path     string
	at       time.Time
}

func (m *insightManager) rememberPosition(seen rememberedPosition) {
	m.mu.Lock()
	m.lastPosition = seen
	m.mu.Unlock()
}

func (m *insightManager) recallPosition(path string, now time.Time) (positionTracker, viewTracker) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.lastPosition.path != path || now.Sub(m.lastPosition.at) > positionMemory {
		return positionTracker{}, viewTracker{}
	}
	return m.lastPosition.position, m.lastPosition.view
}

func (m *insightManager) stopRunLocked() {
	m.mu.Lock()
	cancel := m.cancel
	done := m.done
	m.cancel = nil
	m.done = nil
	m.mu.Unlock()
	if cancel == nil {
		return
	}
	cancel()
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			log.Printf("insights: stop timed out")
		}
	}
}

func (m *insightManager) startRunLocked() {
	m.mu.Lock()
	if !m.running {
		m.mu.Unlock()
		return
	}
	cfg := m.cfg
	needPresence := cfg.InsightPresenceEnabled
	needPose := cfg.InsightPostureEnabled || cfg.InsightGestureEnabled || cfg.InsightRestEnabled
	m.presence = insightFeature{}
	m.pets = insightFeature{}
	m.posture = insightFeature{}
	m.gesture = insightFeature{}
	m.handGesture = insightFeature{}
	m.rest = insightFeature{}
	m.poseActive = false
	m.poseError = ""
	m.landmarks = nil
	m.imageW = 0
	m.imageH = 0
	m.waitingFor = ""
	m.updatedAt = time.Now()
	m.notifyLocked()
	if !needPresence && !needPose {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done
	m.mu.Unlock()

	go func() {
		defer close(done)
		// Early samples from a half-started system would only report nonsense.
		if !m.waitUntilReady(ctx, cfg) {
			return
		}
		var wg sync.WaitGroup
		if needPresence {
			wg.Go(func() { m.runPresence(ctx, cfg) })
		}
		if needPose {
			wg.Go(func() { m.runPoseInsights(ctx, cfg) })
		}
		if cfg.InsightGestureEnabled {
			wg.Go(func() { m.runHandGesture(ctx, cfg) })
		}
		wg.Wait()
	}()
}

var errDetectorUnreachable = errors.New("the person detector does not answer")

// waitUntilReady blocks until camera frames arrive and every model the enabled
// checks need has answered once. A model that keeps failing holds the others back
// for modelWait only; its own checks then show the error. It returns false when
// ctx ends first.
func (m *insightManager) waitUntilReady(ctx context.Context, cfg Config) bool {
	frames, unsubscribe := m.live.subscribe(cfg.MotionStreamPath, time.Second)
	defer unsubscribe()
	started := time.Now()
	m.setWaitingFor("Waiting for the camera…")
	var failingSince time.Time
	reason := ""
	for {
		select {
		case <-ctx.Done():
			return false
		case frame := <-frames:
			if reason == "" {
				m.setWaitingFor("Loading the detection models…")
			}
			// A damaged frame fails too; the next one simply tries again.
			err := m.warmUp(ctx, cfg, frame)
			if ctx.Err() != nil {
				return false
			}
			if err != nil {
				if errors.Is(err, errDetectorUnreachable) {
					failingSince = time.Time{} // models can only fail once it answers
				} else if failingSince.IsZero() {
					failingSince = time.Now()
				}
				if text := redactSecrets(err.Error()); text != reason {
					reason = text
					log.Printf("insights: models not ready: %s", reason)
				}
				if failingSince.IsZero() || time.Since(failingSince) < m.modelWait {
					m.setWaitingFor("The detection models are not ready yet: " + reason + ". Trying again…")
					continue
				}
				log.Printf("insights: starting without the failing model")
			}
			m.setWaitingFor("")
			log.Printf("insights: ready after %.1fs", time.Since(started).Seconds())
			return true
		}
	}
}

// warmUp runs each needed model once; the detector service loads the pose and
// gesture models on first use.
func (m *insightManager) warmUp(ctx context.Context, cfg Config, frame []byte) error {
	detectorURL := strings.TrimRight(cfg.DetectorURL, "/")
	if !detectorStatusFor(detectorURL).Reachable {
		return errDetectorUnreachable
	}
	if cfg.InsightPostureEnabled || cfg.InsightGestureEnabled || cfg.InsightRestEnabled {
		if _, err := requestPose(ctx, m.client, detectorURL, frame); err != nil {
			return err
		}
	}
	if cfg.InsightGestureEnabled {
		if _, err := callHandGesture(ctx, m.client, detectorURL, frame, nil); err != nil {
			return err
		}
	}
	return nil
}

func (m *insightManager) setWaitingFor(text string) {
	m.mu.Lock()
	m.waitingFor = text
	m.notifyLocked()
	m.mu.Unlock()
}

func (m *insightManager) Status() insightsStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg := m.cfg
	status := insightsStatus{
		Running:     m.running,
		PoseActive:  m.poseActive,
		PoseError:   m.poseError,
		ImageWidth:  m.imageW,
		ImageHeight: m.imageH,
		Landmarks:   append([]poseLandmark(nil), m.landmarks...),
		UpdatedAt:   timestampPtr(m.updatedAt),
	}
	if !m.running {
		status.PoseActive = false
		status.PoseError = ""
		status.ImageWidth = 0
		status.ImageHeight = 0
		status.Landmarks = nil
	}
	status.Presence = normalizeInsightFeature(m.presence, cfg.InsightPresenceEnabled, m.running, m.waitingFor)
	status.Pets = normalizeInsightFeature(m.pets, cfg.InsightPresenceEnabled && len(petClasses(cfg.DetectorClasses)) > 0, m.running, m.waitingFor)
	status.Posture = normalizeInsightFeature(m.posture, cfg.InsightPostureEnabled, m.running, m.waitingFor)
	status.Gesture = normalizeInsightFeature(m.gesture, cfg.InsightGestureEnabled, m.running, m.waitingFor)
	status.HandGesture = normalizeInsightFeature(m.handGesture, cfg.InsightGestureEnabled, m.running, m.waitingFor)
	status.Rest = normalizeInsightFeature(m.rest, cfg.InsightRestEnabled, m.running, m.waitingFor)
	status.Findings = m.findingsLocked(status, cfg)
	status.PostureBaseline = copyPostureBaseline(cfg.PostureBaseline)
	status.Calibration = m.calibration.status(time.Now())
	return status
}

func (m *insightManager) findingsLocked(status insightsStatus, cfg Config) []string {
	var findings []string
	poseNeeded := cfg.InsightPostureEnabled || cfg.InsightGestureEnabled || cfg.InsightRestEnabled
	if poseNeeded && status.PoseError != "" {
		findings = append(findings, "Pose pipeline: "+status.PoseError)
	}
	if cfg.InsightPresenceEnabled && status.Presence.Error != "" {
		findings = append(findings, "Presence: "+status.Presence.Error)
	}
	if cfg.InsightPostureEnabled && status.PoseError == "" {
		for _, issue := range status.Posture.Issues {
			findings = append(findings, "Posture: "+issue)
		}
		if status.Posture.Error != "" {
			findings = append(findings, "Posture: "+status.Posture.Error)
		}
	}
	if cfg.InsightGestureEnabled && status.HandGesture.Error != "" {
		findings = append(findings, "Gesture: "+status.HandGesture.Error)
	}
	return findings
}

func normalizeInsightFeature(stored insightFeature, enabled, running bool, waitingFor string) insightFeature {
	if !enabled {
		return insightFeature{Enabled: false, State: "disabled", Label: "Disabled", Detail: "Enable this insight to start detecting."}
	}
	if !running {
		return insightFeature{Enabled: true, State: "idle", Label: "Not running", Detail: "Start the vision stack to run this insight."}
	}
	if waitingFor == "" {
		waitingFor = "Waiting for the first result…"
	}
	if stored.Label == "" {
		return insightFeature{Enabled: true, State: "waiting", Label: "Starting…", Detail: waitingFor}
	}
	stored.Enabled = true
	return stored
}

func timestampPtr(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	utc := t.UTC()
	return &utc
}

func (m *insightManager) setPresence(presence, pets insightFeature) {
	now := time.Now()
	m.mu.Lock()
	m.presence = presence
	m.pets = pets
	m.updatedAt = now
	m.notifyLocked()
	m.mu.Unlock()
}

func (m *insightManager) setPoseFeatures(posture, gesture, rest insightFeature, landmarks []poseLandmark, width, height int, poseErr string, poseActive bool) {
	now := time.Now()
	m.mu.Lock()
	m.posture = posture
	m.gesture = gesture
	m.rest = rest
	m.landmarks = append([]poseLandmark(nil), landmarks...)
	m.imageW = width
	m.imageH = height
	m.poseActive = poseActive
	m.poseError = poseErr
	m.updatedAt = now
	m.notifyLocked()
	m.mu.Unlock()
}

// runPresence checks once a second while something moves. In a still scene the
// last answer stands, so it is only re-verified occasionally.
func (m *insightManager) runPresence(ctx context.Context, cfg Config) {
	frames, unsubscribe := m.live.subscribe(cfg.MotionStreamPath, time.Second)
	defer unsubscribe()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	evaluator := &presenceEvaluator{}
	pets := newPetsEvaluator(cfg.DetectorClasses)
	classes := append([]string{"person"}, petClasses(cfg.DetectorClasses)...)
	threshold := cfg.EventPersonThreshold
	if threshold <= 0 || threshold >= 1 {
		threshold = 0.4
	}
	detectorURL := strings.TrimRight(cfg.DetectorURL, "/")
	started := time.Now()
	var latest []byte
	var lastFrameAt, checkedAt time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case frame, ok := <-frames:
			if !ok {
				return
			}
			latest = frame
			lastFrameAt = time.Now()
		case <-ticker.C:
			now := time.Now()
			if (lastFrameAt.IsZero() && now.Sub(started) > 10*time.Second) ||
				(!lastFrameAt.IsZero() && now.Sub(lastFrameAt) > 10*time.Second) {
				latest = nil
				noFrames := insightFeature{
					Enabled:   true,
					State:     "error",
					Label:     "No camera frames",
					Detail:    "Waiting for camera frames on the vision stream.",
					Error:     "camera frames unavailable",
					UpdatedAt: timestampPtr(now),
				}
				m.setPresence(noFrames, noFrames)
				continue
			}
			cameraPerson := m.signals.Active(signalPerson, now)
			if cameraPerson {
				// Only seeing someone counts: silence may be a person sitting still.
				evaluator.SeenByCamera(now)
			}
			if cameraPerson && cameraAnswersPresence(cfg) {
				checkedAt = now
				m.setPresence(evaluator.Feature(now), pets.Feature(now))
				continue
			}
			quiet := m.activity.Quiet(now, presenceQuietAfter)
			if latest == nil || now.Sub(checkedAt) < min(evaluator.checkInterval(quiet), pets.checkInterval(quiet)) {
				continue
			}
			checkedAt = now
			frame := latest
			latest = nil
			result := m.shared.Detect(ctx, inferencePresence, detectorURL, frame, threshold, classes, cfg.DetectorClasses)
			if ctx.Err() != nil {
				return
			}
			if result.Status != "done" {
				m.mu.Lock()
				for _, feature := range []*insightFeature{&m.presence, &m.pets} {
					feature.Enabled = true
					feature.Error = result.Error
					feature.Detail = "Presence check failed: " + result.Error
					if feature.Label == "" {
						feature.State = "error"
						feature.Label = "Detector unavailable"
					}
					feature.UpdatedAt = timestampPtr(now)
				}
				m.updatedAt = now
				m.mu.Unlock()
				continue
			}
			zones := cfg.Zones
			if !m.view.IsNormal(now) {
				zones = nil // they were drawn for another view
			}
			evaluator.Update(now, result, zones)
			pets.Update(now, result, zones)
			if cameraPerson && !result.Detected {
				evaluator.SeenByCamera(now)
			}
			m.setPresence(evaluator.Feature(now), pets.Feature(now))
		}
	}
}

// runHandGesture recognizes hand signs in the very frame whose pose shows a
// raised hand, so the crop fits the hand even while it moves.
func (m *insightManager) runHandGesture(ctx context.Context, cfg Config) {
	samples, unsubscribe := m.pose.subscribe(insightPoseDemand(cfg))
	defer unsubscribe()
	detectorURL := strings.TrimRight(cfg.DetectorURL, "/")
	evaluator := &handGestureEvaluator{}
	display := &featureHold{}
	stats := &handStats{}
	report := newReportSchedule(time.Now())
	show := func(feature insightFeature, now time.Time) {
		shown, changed := display.apply(feature, now, gestureConfirm(feature))
		if changed {
			log.Printf("insights: hand sign %s (%s)", shown.State, shown.Detail)
		}
		m.setHandGesture(shown)
	}
	var calledAt time.Time
	misses := 0
	for {
		select {
		case <-ctx.Done():
			return
		case sample := <-samples:
			now := sample.Time.UTC()
			if report.due(now) {
				if stats.calls > 0 {
					log.Printf("insights: hand signs %s", stats)
				}
				*stats = handStats{}
			}
			if sample.Err != nil {
				evaluator.Reset()
				show(poseUnavailableFeature(now, redactSecrets(sample.Err.Error())), now)
				continue
			}
			response := sample.Response
			region, visible := visibleHandRegion(response.Landmarks, response.ImageWidth, response.ImageHeight)
			if !visible {
				misses = 0
				show(evaluator.Update(handGestureObservation{}, now), now)
				continue
			}
			// A hand that keeps showing no sign (resting on a desk, holding a
			// phone) is checked a few times a second instead of every sample.
			if misses >= 12 && now.Sub(calledAt) < 300*time.Millisecond {
				continue
			}
			calledAt = now
			m.shared.stats.add(inferenceHand)
			result, err := callHandGesture(ctx, m.client, detectorURL, sample.Frame, region)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				errText := redactSecrets(err.Error())
				show(insightFeature{
					Enabled:   true,
					State:     "error",
					Label:     "Gesture model unavailable",
					Detail:    errText,
					Error:     errText,
					UpdatedAt: timestampPtr(now),
				}, now)
				continue
			}
			stats.add(result, region)
			misses++
			if len(result.Gestures) > 0 {
				misses = 0
			}
			best := gestureHandResult{}
			for _, hand := range result.Gestures {
				if hand.Score > best.Score {
					best = hand
				}
			}
			show(evaluator.Update(handGestureObservation{
				Name:       best.Gesture,
				Score:      best.Score,
				Handedness: best.Handedness,
			}, now), now)
		}
	}
}

// handStats shows in the log why signs are missed: no hand found (too small or
// blurred), or a hand found but its sign not recognized.
type handStats struct {
	calls, handFound, recognized int
	cropWidth                    float64
}

func (s *handStats) add(result handGestureResponse, region *[4]float64) {
	s.calls++
	if len(result.Hands) > 0 {
		s.handFound++
	}
	if len(result.Gestures) > 0 {
		s.recognized++
	}
	if region != nil {
		s.cropWidth += (region[2] - region[0]) * float64(result.ImageWidth)
	}
}

func (s *handStats) String() string {
	return fmt.Sprintf("checked=%d handFound=%d recognized=%d avgCrop=%.0fpx", s.calls, s.handFound, s.recognized, s.cropWidth/float64(max(1, s.calls)))
}

const (
	goodPostureDetail = "Matches the good posture you saved."
	// positionConfirm keeps tracking glitches off the page. Posture angles are
	// also averaged over postureWindow, so a glance aside is not slouching.
	positionConfirm = time.Second
	// slouchConfirm lets someone reach for something without a warning.
	slouchConfirm = 3 * time.Second
	// gestureLinger keeps a short gesture visible long enough to be read.
	gestureLinger = 1500 * time.Millisecond
	// detailRefresh limits how often the text of an unchanged state changes.
	detailRefresh = time.Second
	// poseLossGrace bridges single frames without a pose.
	poseLossGrace = 1500 * time.Millisecond
)

// gestureConfirm shows gestures at once (the evaluators already require two
// matching samples) but removes them with a delay.
func gestureConfirm(next insightFeature) time.Duration {
	if next.State == "none" || next.State == "unknown" || next.State == "error" {
		return gestureLinger
	}
	return 0
}

// featureHold steadies what the page shows: a new state replaces the shown one
// only after it has lasted for the confirm time.
type featureHold struct {
	shown        insightFeature
	shownAt      time.Time
	pending      string
	pendingSince time.Time
}

// apply returns the feature to show and whether its state just changed.
func (h *featureHold) apply(next insightFeature, now time.Time, confirm time.Duration) (insightFeature, bool) {
	key := func(f insightFeature) string { return f.State + "/" + f.Label + "/" + f.Verdict }
	if h.shown.Label != "" && key(next) == key(h.shown) {
		h.pending = ""
		if now.Sub(h.shownAt) >= detailRefresh {
			h.shown, h.shownAt = next, now
		}
		return h.shown, false
	}
	if h.pending != key(next) {
		h.pending, h.pendingSince = key(next), now
	}
	if h.shown.Label != "" && now.Sub(h.pendingSince) < confirm {
		return h.shown, false
	}
	h.shown, h.shownAt, h.pending = next, now, ""
	return next, true
}

func (m *insightManager) setHandGesture(feature insightFeature) {
	m.mu.Lock()
	m.handGesture = feature
	m.updatedAt = time.Now()
	m.notifyLocked()
	m.mu.Unlock()
}

// raisedHandRegion returns a normalized square around the higher raised hand. A
// hand at rest or on a keyboard is level with or below its elbow, so it does not
// count. Cropping matters: across a room a hand is only a few pixels of the full
// frame, too small for the palm detector.
func raisedHandRegion(landmarks []poseLandmark, width, height int) (*[4]float64, bool) {
	if len(landmarks) < 33 {
		return nil, false
	}
	hipY := (landmarks[23].Y + landmarks[24].Y) / 2
	torso := math.Abs(hipY - (landmarks[11].Y+landmarks[12].Y)/2)
	best := -1
	for side := 0; side < 2; side++ {
		elbow, wrist := landmarks[13+side], landmarks[15+side]
		if wrist.Visibility < 0.5 || wrist.Y >= hipY {
			continue
		}
		if elbow.Visibility >= 0.5 && wrist.Y > elbow.Y-0.1*torso {
			continue
		}
		if best < 0 || wrist.Y < landmarks[15+best].Y {
			best = side
		}
	}
	if best < 0 {
		return nil, false
	}
	if width <= 0 || height <= 0 {
		return nil, true
	}
	scaled := scaleLandmarks(landmarks, width, height)
	elbow, wrist := scaled[13+best], scaled[15+best]
	centerX, centerY := wrist.X, wrist.Y
	forearm := 0.0
	if elbow.Visibility >= 0.5 {
		// The hand continues past the wrist along the forearm.
		forearm = math.Hypot(wrist.X-elbow.X, wrist.Y-elbow.Y)
		centerX += 0.35 * (wrist.X - elbow.X)
		centerY += 0.35 * (wrist.Y - elbow.Y)
	}
	// A tight crop: the palm detector misses hands that fill little of it.
	half := max(0.9*forearm, 0.45*torso*float64(height), 20)
	w, h := float64(width), float64(height)
	region := [4]float64{
		max(0, (centerX-half)/w), max(0, (centerY-half)/h),
		min(1, (centerX+half)/w), min(1, (centerY+half)/h),
	}
	if region[2]-region[0] < 0.02 || region[3]-region[1] < 0.02 {
		return nil, false
	}
	return &region, true
}

// visibleHandRegion finds a hand that is held up where a sign could be shown:
// above the hips, or raised above its elbow. Unlike raisedHandRegion it does not
// demand an overhead wrist, so chest- and face-level signs reach the model.
func visibleHandRegion(landmarks []poseLandmark, width, height int) (*[4]float64, bool) {
	if len(landmarks) < 33 {
		return nil, false
	}
	shoulderY := (landmarks[11].Y + landmarks[12].Y) / 2
	hipY := (landmarks[23].Y + landmarks[24].Y) / 2
	if landmarks[23].Visibility < 0.2 && landmarks[24].Visibility < 0.2 {
		hipY = shoulderY + 0.25 // hips out of frame: assume a normal torso below
	}
	torso := math.Abs(hipY - shoulderY)
	if torso < 0.03 {
		torso = 0.12
	}
	best := -1
	for side := range 2 {
		wrist, elbow := landmarks[15+side], landmarks[13+side]
		if wrist.Visibility < 0.3 {
			continue
		}
		aboveHip := wrist.Y < hipY+0.05*torso
		foldedUp := elbow.Visibility >= 0.3 && wrist.Y < elbow.Y-0.02*torso
		if !aboveHip || !foldedUp && wrist.Y > hipY-0.05*torso {
			continue
		}
		if best < 0 || wrist.Y < landmarks[15+best].Y-0.02*torso ||
			(math.Abs(wrist.Y-landmarks[15+best].Y) <= 0.02*torso && wrist.Visibility > landmarks[15+best].Visibility) {
			best = side
		}
	}
	if best < 0 {
		return nil, false
	}
	if width <= 0 || height <= 0 {
		return nil, true
	}
	scaled := scaleLandmarks(landmarks, width, height)
	elbow, wrist := scaled[13+best], scaled[15+best]
	centerX, centerY := wrist.X, wrist.Y
	forearm := 0.0
	if elbow.Visibility >= 0.25 {
		forearm = math.Hypot(wrist.X-elbow.X, wrist.Y-elbow.Y)
		if forearm > 2 {
			// The hand continues past the wrist along the forearm.
			centerX += 0.35 * (wrist.X - elbow.X)
			centerY += 0.35 * (wrist.Y - elbow.Y)
		}
	}
	torsoPx := math.Hypot(
		(scaled[11].X+scaled[12].X-scaled[23].X-scaled[24].X)/2,
		(scaled[11].Y+scaled[12].Y-scaled[23].Y-scaled[24].Y)/2,
	)
	if torsoPx < 10 {
		torsoPx = torso * float64(height)
	}
	if shoulderPx := math.Abs(scaled[12].X - scaled[11].X); shoulderPx > 4 {
		torsoPx = min(torsoPx, 2.2*shoulderPx)
	}
	half := max(forearm, 0.35*torsoPx, 24)
	half = min(half, 0.4*math.Min(float64(width), float64(height)))
	w, h := float64(width), float64(height)
	region := [4]float64{
		max(0, (centerX-half)/w), max(0, (centerY-half)/h),
		min(1, (centerX+half)/w), min(1, (centerY+half)/h),
	}
	if region[2]-region[0] < 0.02 || region[3]-region[1] < 0.02 {
		return nil, false
	}
	return &region, true
}

type handGestureObservation struct {
	Name       string
	Score      float64
	Handedness string
}

type handGestureVote struct {
	state string
	obs   handGestureObservation
	at    time.Time
}

type handGestureEvaluator struct {
	history   []handGestureVote
	active    string // "" until a sign is confirmed, "none" when cleared
	activeObs handGestureObservation
}

func (e *handGestureEvaluator) Reset() {
	*e = handGestureEvaluator{}
}

func (e *handGestureEvaluator) Update(obs handGestureObservation, now time.Time) insightFeature {
	rawState, _ := mapHandGesture(obs.Name)
	e.history = append(e.history, handGestureVote{rawState, obs, now})
	kept := e.history[:0]
	for _, vote := range e.history {
		if now.Sub(vote.at) <= 1200*time.Millisecond {
			kept = append(kept, vote)
		}
	}
	e.history = kept
	votes := map[string]int{}
	scores := map[string]float64{}
	latest := map[string]handGestureObservation{}
	var order []string
	var lastSignAt time.Time
	for _, vote := range e.history {
		if vote.state == "none" {
			continue
		}
		if votes[vote.state] == 0 {
			order = append(order, vote.state)
		}
		votes[vote.state]++
		scores[vote.state] += max(vote.obs.Score, 0.45)
		latest[vote.state] = vote.obs
		if vote.at.After(lastSignAt) {
			lastSignAt = vote.at
		}
	}
	best, bestCount, bestScore := "", 0, 0.0
	for _, state := range order {
		count, score := votes[state], scores[state]
		if count > bestCount || (count == bestCount && (best == "" || state == e.active || score > bestScore+1e-9)) {
			best, bestCount, bestScore = state, count, score
		}
	}
	if bestCount >= 2 && (e.active == "" || best == e.active || votes[e.active] < bestCount) {
		e.active, e.activeObs = best, latest[best]
	}
	if e.active == "" || lastSignAt.IsZero() || now.Sub(lastSignAt) > 450*time.Millisecond {
		e.active, e.activeObs = "none", handGestureObservation{}
	}
	if e.active == "none" || e.active == "" {
		return insightFeature{
			Enabled:   true,
			State:     "none",
			Label:     "No hand gesture",
			Detail:    "Show a static hand sign — thumbs up, open palm, victory, pointing, fist.",
			UpdatedAt: timestampPtr(now),
		}
	}
	state, label := mapHandGesture(e.activeObs.Name)
	detail := label
	if e.activeObs.Handedness != "" {
		detail += fmt.Sprintf(" · %s hand", strings.ToLower(e.activeObs.Handedness))
	}
	if e.activeObs.Score > 0 {
		detail += fmt.Sprintf(" · %.0f%%", e.activeObs.Score*100)
	}
	return insightFeature{
		Enabled:    true,
		State:      state,
		Label:      label,
		Detail:     detail,
		Confidence: round3(e.activeObs.Score),
		UpdatedAt:  timestampPtr(now),
	}
}

func mapHandGesture(name string) (string, string) {
	switch name {
	case "Closed_Fist":
		return "hand_fist", "Fist"
	case "Open_Palm":
		return "hand_open_palm", "Open palm"
	case "Pointing_Up":
		return "hand_pointing_up", "Pointing up"
	case "Thumb_Down":
		return "hand_thumb_down", "Thumbs down"
	case "Thumb_Up":
		return "hand_thumb_up", "Thumbs up"
	case "Victory":
		return "hand_victory", "Victory"
	case "ILoveYou":
		return "hand_ilove_you", "I love you"
	default:
		return "none", "No hand gesture"
	}
}

type gestureHandResult struct {
	Gesture         string  `json:"gesture"`
	Score           float64 `json:"score"`
	Handedness      string  `json:"handedness,omitempty"`
	HandednessScore float64 `json:"handednessScore,omitempty"`
}

type handGestureResponse struct {
	Model           string              `json:"model"`
	InferenceMs     float64             `json:"inferenceMs"`
	ImageWidth      int                 `json:"imageWidth"`
	ImageHeight     int                 `json:"imageHeight"`
	GestureDetected bool                `json:"gestureDetected"`
	Hands           []gestureHandResult `json:"hands"`
	Gestures        []gestureHandResult `json:"gestures"`
}

// callHandGesture recognizes a hand sign in the frame, or only within region.
func callHandGesture(ctx context.Context, client *http.Client, detectorURL string, image []byte, region *[4]float64) (handGestureResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, detectorURL+"/gesture", bytes.NewReader(image))
	if err != nil {
		return handGestureResponse{}, err
	}
	req.Header.Set("Content-Type", "image/jpeg")
	if region != nil {
		req.Header.Set("X-Hand-ROI", fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", region[0], region[1], region[2], region[3]))
	}
	resp, err := client.Do(req)
	if err != nil {
		return handGestureResponse{}, errors.New("gesture analyzer unreachable")
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256<<10))
	if err != nil {
		return handGestureResponse{}, errors.New("gesture response read failed")
	}
	if resp.StatusCode != http.StatusOK {
		message := fmt.Sprintf("gesture analyzer returned HTTP %d", resp.StatusCode)
		var errorBody struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(body, &errorBody) == nil && errorBody.Error != "" {
			message += ": " + errorBody.Error
		}
		return handGestureResponse{}, errors.New(redactSecrets(message))
	}
	var parsed handGestureResponse
	if err := json.Unmarshal(body, &parsed); err != nil {
		return handGestureResponse{}, errors.New("gesture analyzer returned invalid JSON")
	}
	return parsed, nil
}

// insightPoseDemand keeps slow-changing insights cheap; only gestures need the
// full rate, and a quiet rate high enough to notice at once that a hand starts to move.
func insightPoseDemand(cfg Config) poseDemand {
	if cfg.InsightGestureEnabled {
		return poseDemand{ActiveFPS: float64(clampPoseFPS(cfg.InsightFPS, 6)), QuietFPS: 4}
	}
	return poseDemand{ActiveFPS: float64(min(4, clampPoseFPS(cfg.InsightFPS, 6))), QuietFPS: 2}
}

func (m *insightManager) runPoseInsights(ctx context.Context, cfg Config) {
	samples, unsubscribe := m.pose.subscribe(insightPoseDemand(cfg))
	defer unsubscribe()
	posture := newPostureSession()
	posture.auto = m.autoPosture
	posture.position, posture.view = m.recallPosition(cfg.MotionStreamPath, time.Now())
	posture.position.refs = m.positionRefs
	gestureEvaluator := &gestureEvaluator{}
	restEvaluator := &restEvaluator{}
	var gestureHold, restHold featureHold
	lastPoseAt := time.Now() // the first poses get the same grace
	for {
		select {
		case <-ctx.Done():
			return
		case sample, ok := <-samples:
			if !ok {
				return
			}
			now := sample.Time
			if now.IsZero() {
				now = time.Now()
			}
			now = now.UTC()
			if sample.Err != nil {
				errText := redactSecrets(sample.Err.Error())
				posture.evaluator.Reset()
				gestureEvaluator.Reset()
				restEvaluator.Reset()
				m.setPoseFeatures(
					poseUnavailableFeature(now, errText),
					poseUnavailableFeature(now, errText),
					poseUnavailableFeature(now, errText),
					nil, 0, 0, errText, false,
				)
				continue
			}
			result := sample.Response
			if !result.PoseDetected || len(result.Landmarks) < 33 {
				if now.Sub(lastPoseAt) < poseLossGrace {
					continue
				}
				gestureEvaluator.Reset()
				restFeature := restEvaluator.Update(restObservation{}, now)
				postureFeature := posture.lost(now, lastPoseAt)
				gestureFeature, _ := gestureHold.apply(insightFeature{Enabled: true, State: "none", Label: "No pose", Detail: "Pose lost — raise a hand in front of the camera.", UpdatedAt: timestampPtr(now)}, now, gestureLinger)
				restFeature, _ = restHold.apply(restFeature, now, positionConfirm)
				m.setPoseFeatures(
					postureFeature, gestureFeature, restFeature,
					nil, result.ImageWidth, result.ImageHeight, "", true,
				)
				continue
			}
			lastPoseAt = now
			var postureFeature, gestureFeature, restFeature insightFeature
			var changed bool
			baseline, normalView := m.postureBaseline(), m.view.IsNormal(now)
			if !normalView {
				baseline = nil
			}
			update := posture.update(result.Landmarks, result.ImageWidth, result.ImageHeight, baseline, m.takeDeclared(), now)
			m.rememberPosition(rememberedPosition{posture.position, posture.view, cfg.MotionStreamPath, now})
			m.setPostureTrace(posture.trace)
			m.recordCalibration(update.reading, posture.view.current)
			if cfg.InsightPostureEnabled {
				postureFeature = update.feature
				if !normalView {
					postureFeature.Detail = strings.TrimSpace(postureFeature.Detail + " Not calibrated for this view.")
				}
				if update.changed {
					log.Printf("insights: posture %s", posture.describe(update))
				}
			}
			if cfg.InsightGestureEnabled {
				feature := gestureEvaluator.Update(observeGesture(result.Landmarks, result.ImageWidth, result.ImageHeight), now)
				gestureFeature, changed = gestureHold.apply(feature, now, gestureConfirm(feature))
				if changed {
					log.Printf("insights: gesture %s (%s)", gestureFeature.State, gestureFeature.Detail)
				}
			}
			if cfg.InsightRestEnabled {
				observation := observeRest(result.Landmarks, result.ImageWidth, result.ImageHeight, posture.position.current)
				restFeature, changed = restHold.apply(restEvaluator.Update(observation, now), now, positionConfirm)
				if changed {
					log.Printf("insights: rest %s (%s) %s", restFeature.State, restFeature.Label, update.shape)
				}
			}
			m.setPoseFeatures(postureFeature, gestureFeature, restFeature, result.Landmarks, result.ImageWidth, result.ImageHeight, "", true)
		}
	}
}

func poseUnavailableFeature(now time.Time, errText string) insightFeature {
	detail := errText
	if detail != "" {
		detail = "Pose unavailable — " + detail
	}
	return insightFeature{
		Enabled:   true,
		State:     "error",
		Label:     "Pose unavailable",
		Detail:    detail,
		Issues:    []string{detail},
		Error:     errText,
		UpdatedAt: timestampPtr(now),
	}
}

func poseLostFeature(now time.Time, detail string) insightFeature {
	return insightFeature{
		Enabled:   true,
		State:     "unknown",
		Label:     "Pose needed",
		Detail:    detail,
		Issues:    []string{detail},
		UpdatedAt: timestampPtr(now),
	}
}

// --- presence ---

type presenceEvaluator struct {
	known      bool
	present    bool
	lastSeen   time.Time
	streak     int
	zone       string
	confidence float64
}

const (
	presenceQuietAfter     = 5 * time.Second
	presencePresentRecheck = 5 * time.Second
	presenceAbsentRecheck  = 4 * time.Second
)

// checkInterval returns the minimum delay between inferences. Unknown or
// unconfirmed states are always checked on every tick.
func (p *presenceEvaluator) checkInterval(sceneQuiet bool) time.Duration {
	switch {
	case !sceneQuiet || !p.known || (!p.present && p.streak > 0):
		return 0
	case p.present:
		return presencePresentRecheck
	default:
		return presenceAbsentRecheck
	}
}

func (p *presenceEvaluator) Update(now time.Time, result personResult, zones []zoneRegion) {
	if result.Status != "done" {
		return
	}
	if result.Detected {
		p.known = true
		p.lastSeen = now
		p.streak++
		p.confidence = result.Confidence
		p.zone = zoneForBox(topPersonBox(result), result.ImageWidth, result.ImageHeight, zones)
		if !p.present && p.streak >= 2 {
			p.present = true
		}
		return
	}
	p.known = true
	p.streak = 0
	p.confidence = 0
	if p.present && now.Sub(p.lastSeen) >= 30*time.Second {
		p.present = false
		p.zone = ""
	}
}

// SeenByCamera records that the camera itself reports a person.
func (p *presenceEvaluator) SeenByCamera(now time.Time) {
	p.known, p.present, p.lastSeen = true, true, now
	p.streak = 2
	p.confidence, p.zone = 0, ""
}

// cameraAnswersPresence reports whether a person report is all that presence
// needs. Zones and pets need the local detector anyway.
func cameraAnswersPresence(cfg Config) bool {
	return len(cfg.Zones) == 0 && len(petClasses(cfg.DetectorClasses)) == 0
}

func (p *presenceEvaluator) Feature(now time.Time) insightFeature {
	if !p.known || (!p.present && p.streak > 0) {
		return insightFeature{
			Enabled:   true,
			State:     "waiting",
			Label:     "Checking…",
			Detail:    "Confirming presence…",
			UpdatedAt: timestampPtr(now),
		}
	}
	if p.present {
		detail := "Person detected in view."
		if p.zone != "" {
			detail = fmt.Sprintf("Person detected in %s zone.", p.zone)
		}
		return insightFeature{
			Enabled:    true,
			State:      "present",
			Label:      "Present",
			Detail:     detail,
			Confidence: round3(p.confidence),
			UpdatedAt:  timestampPtr(now),
		}
	}
	return insightFeature{
		Enabled:   true,
		State:     "absent",
		Label:     "Absent",
		Detail:    "No person detected in view.",
		UpdatedAt: timestampPtr(now),
	}
}

// petClasses lists the animals the detector is set to look for.
func petClasses(classes []string) []string {
	var pets []string
	for _, class := range classes {
		if class == "cat" || class == "dog" {
			pets = append(pets, class)
		}
	}
	return pets
}

// petsEvaluator applies the presence rules to each kind of animal. It shares the
// person check's inference, so it costs no extra one.
type petsEvaluator struct {
	names []string
	kinds []*presenceEvaluator // same order as names
}

func newPetsEvaluator(classes []string) *petsEvaluator {
	pets := &petsEvaluator{names: petClasses(classes)}
	for range pets.names {
		pets.kinds = append(pets.kinds, &presenceEvaluator{})
	}
	return pets
}

func (p *petsEvaluator) checkInterval(sceneQuiet bool) time.Duration {
	shortest := presenceAbsentRecheck
	for _, kind := range p.kinds {
		shortest = min(shortest, kind.checkInterval(sceneQuiet))
	}
	return shortest
}

func (p *petsEvaluator) Update(now time.Time, result personResult, zones []zoneRegion) {
	for i, kind := range p.kinds {
		kind.Update(now, result.only(p.names[i]), zones)
	}
}

func (p *petsEvaluator) Feature(now time.Time) insightFeature {
	var seen, details []string
	checking := false
	for i, kind := range p.kinds {
		feature := kind.Feature(now)
		checking = checking || feature.State == "waiting"
		if !kind.present {
			continue
		}
		name := capitalize(p.names[i])
		seen = append(seen, name)
		if kind.zone != "" {
			details = append(details, fmt.Sprintf("%s in %s zone.", name, kind.zone))
		} else {
			details = append(details, name+" in view.")
		}
	}
	feature := insightFeature{Enabled: true, State: "absent", Label: "None", Detail: "No " + strings.Join(p.names, " or ") + " in view.", UpdatedAt: timestampPtr(now)}
	switch {
	case len(seen) > 0:
		feature.State, feature.Label, feature.Detail = "present", strings.Join(seen, " and "), strings.Join(details, " ")
	case checking:
		feature.State, feature.Label, feature.Detail = "waiting", "Checking…", "Confirming…"
	}
	return feature
}

func topPersonBox(result personResult) personBox {
	if len(result.Boxes) == 0 {
		return personBox{}
	}
	best := result.Boxes[0]
	for _, box := range result.Boxes[1:] {
		if box.Confidence > best.Confidence {
			best = box
		}
	}
	return best
}

func zoneForBox(box personBox, width, height int, zones []zoneRegion) string {
	if width <= 0 || height <= 0 || len(zones) == 0 {
		return ""
	}
	cx := ((box.BBox[0] + box.BBox[2]) / 2) / float64(width)
	cy := ((box.BBox[1] + box.BBox[3]) / 2) / float64(height)
	for _, zone := range zones {
		if cx >= zone.X1 && cx <= zone.X2 && cy >= zone.Y1 && cy <= zone.Y2 {
			return zone.Name
		}
	}
	return ""
}

// --- posture / ergonomics ---

type postureReading struct {
	At              time.Time // set by postureEvaluator.Update
	Valid           bool
	Confidence      float64
	ShoulderTiltDeg float64 // signed: positive means right shoulder lower in image
	TorsoLeanDeg    float64 // signed: positive means shoulders right of hips
	HeadTiltDeg     float64 // signed: positive means head right of shoulders
	Aspect          float64 // image height/width at measurement, 0 when unknown
	ShoulderMidY    float64 // normalized 0..1 image y of shoulder midpoint
	ShoulderWidth   float64 // normalized 0..1 horizontal shoulder span
	TorsoLength     float64 // shoulder-to-hip distance in image widths
	NeckGap         float64 // normalized nose.y - shoulder midpoint y (legacy height units)
	NeckGapW        float64 // same gap in image widths, comparable with TorsoLength
	LeanOffset      float64 // normalized nose.x - shoulder midpoint x
	EarTiltDeg      float64 // signed ear-line angle from horizontal
	CVADeg          float64 // craniovertebral angle from horizontal (90 = upright)
	HasHead         bool
	HasNeck         bool
	HasEars         bool
	SideOnKnown     bool // whether SideOn was measurable for this sample
	SideOn          bool // left/right tilt cannot be measured from the side
	HipsHidden      bool // behind a desk; torso measurements are unusable
}

func (r postureReading) String() string {
	return fmt.Sprintf("shoulder=%.0f° torso=%.0f° head=%.0f° shoulderWidth=%.3f torsoLength=%.3f conf=%.2f sideOn=%v hipsHidden=%v",
		r.ShoulderTiltDeg, r.TorsoLeanDeg, r.HeadTiltDeg, r.ShoulderWidth, r.TorsoLength, r.Confidence, r.SideOn, r.HipsHidden)
}

// postureBaseline stores neutral-pose measurements captured while the person
// stands upright. Subtracting it cancels camera tilt and overhead perspective
// offsets before posture thresholds are evaluated. Extended is true for
// baselines captured with the posture-guard-style multi-feature measurements.
type postureBaseline struct {
	ShoulderTiltDeg float64 `json:"shoulderTiltDeg"`
	TorsoLeanDeg    float64 `json:"torsoLeanDeg"`
	HeadTiltDeg     float64 `json:"headTiltDeg"`
	ShoulderMidY    float64 `json:"shoulderMidY,omitempty"`
	ShoulderWidth   float64 `json:"shoulderWidth,omitempty"`
	TorsoLength     float64 `json:"torsoLength,omitempty"`
	NeckGap         float64 `json:"neckGap,omitempty"`
	NeckGapWidth    bool    `json:"neckGapWidth,omitempty"` // NeckGap is stored in image-width units
	LeanOffset      float64 `json:"leanOffset,omitempty"`
	EarTiltDeg      float64 `json:"earTiltDeg,omitempty"`
	CVADeg          float64 `json:"cvaDeg,omitempty"`
	HasHead         bool    `json:"hasHead,omitempty"`
	HasNeck         bool    `json:"hasNeck,omitempty"`
	HasEars         bool    `json:"hasEars,omitempty"`
	HasTorso        bool    `json:"hasTorso,omitempty"`
	Extended        bool    `json:"extended,omitempty"`
	Auto            bool    `json:"-"` // learned automatically, not saved by the user
	// Position is what the user said when saving.
	Position bodyPosition `json:"position,omitempty"`
	View     bodyView     `json:"view,omitempty"` // empty in postures saved by earlier versions
	// Others are the baselines for other positions and views.
	Others       []postureBaseline `json:"others,omitempty"`
	CalibratedAt *time.Time        `json:"calibratedAt,omitempty"`
}

const (
	// A time, not a sample count, because the pose rate varies.
	postureWindow = 2 * time.Second
)

// recentReadings drops readings older than window, reusing the slice.
func recentReadings(readings []postureReading, now time.Time, window time.Duration) []postureReading {
	kept := readings[:0]
	for _, reading := range readings {
		if now.Sub(reading.At) <= window {
			kept = append(kept, reading)
		}
	}
	return kept
}

type postureDeviation struct{ shoulder, torso, head, cva float64 }

func (d postureDeviation) String() string {
	return fmt.Sprintf("shoulder=%+.0f° torso=%+.0f° head=%+.0f° neck=%+.0f°", d.shoulder, d.torso, d.head, d.cva)
}

type postureEvaluator struct {
	baseline  *postureBaseline
	readings  []postureReading
	deviation postureDeviation // from the baseline, for the logs
}

func newPostureEvaluator(baseline *postureBaseline) *postureEvaluator {
	if baseline != nil {
		copyBaseline := *baseline
		baseline = &copyBaseline
	}
	return &postureEvaluator{baseline: baseline}
}

func (p *postureEvaluator) Reset() {
	p.readings = p.readings[:0]
}

func measurePosture(landmarks []poseLandmark, width, height int) postureReading {
	if len(landmarks) < 33 {
		return postureReading{}
	}
	scaled := scaleLandmarks(landmarks, width, height)
	shoulderConf := landmarkConfidence(landmarks, 11, 12)
	hipConf := landmarkConfidence(landmarks, 23, 24)
	if shoulderConf < 0.25 {
		return postureReading{Confidence: round3(shoulderConf)}
	}
	reading := postureReading{
		Valid:      true,
		Confidence: round3((shoulderConf + hipConf) / 2),
		// The model still guesses a position for hidden hips.
		HipsHidden: hipConf < 0.5,
	}
	if width > 0 && height > 0 {
		reading.Aspect = float64(height) / float64(width)
	}
	shoulderMidXNorm := (landmarks[11].X + landmarks[12].X) / 2
	shoulderMidYNorm := (landmarks[11].Y + landmarks[12].Y) / 2
	reading.ShoulderMidY = round3(shoulderMidYNorm)
	reading.ShoulderWidth = round3(math.Abs(landmarks[12].X - landmarks[11].X))
	if landmarks[0].Visibility >= 0.25 {
		reading.HasNeck = true
		reading.NeckGap = round3(landmarks[0].Y - shoulderMidYNorm)
		if width > 0 {
			reading.NeckGapW = round3((landmarks[0].Y - shoulderMidYNorm) * float64(height) / float64(width))
		}
		reading.LeanOffset = round3(landmarks[0].X - shoulderMidXNorm)
	}
	dxSh := scaled[12].X - scaled[11].X
	dySh := scaled[12].Y - scaled[11].Y
	reading.ShoulderTiltDeg = round1(math.Atan2(dySh, math.Abs(dxSh)) * 180 / math.Pi)
	shoulderMidX := (scaled[11].X + scaled[12].X) / 2
	shoulderMidY := (scaled[11].Y + scaled[12].Y) / 2
	hipMidX := (scaled[23].X + scaled[24].X) / 2
	hipMidY := (scaled[23].Y + scaled[24].Y) / 2
	dxTorso := shoulderMidX - hipMidX
	dyTorso := shoulderMidY - hipMidY
	torso := math.Hypot(dxTorso, dyTorso)
	if torso > 0 {
		// Use the estimated torso even while hips are hidden, so a side-on
		// person is not judged by shoulders that nearly overlap.
		reading.SideOnKnown = true
		reading.SideOn = math.Abs(dxSh) < 0.35*torso
	}
	if !reading.HipsHidden {
		if width > 0 {
			reading.TorsoLength = round3(torso / float64(width))
		}
		reading.TorsoLeanDeg = round1(math.Atan2(dxTorso, math.Abs(dyTorso)) * 180 / math.Pi)
	}
	headConf := landmarkConfidence(landmarks, 7, 8)
	headX := (scaled[7].X + scaled[8].X) / 2
	headY := (scaled[7].Y + scaled[8].Y) / 2
	if headConf >= 0.25 {
		reading.HasEars = true
		dxEar := scaled[8].X - scaled[7].X
		dyEar := scaled[8].Y - scaled[7].Y
		reading.EarTiltDeg = round1(math.Atan2(dyEar, math.Abs(dxEar)) * 180 / math.Pi)
		cvaX := headX - shoulderMidX
		cvaY := shoulderMidY - headY
		reading.CVADeg = round1(math.Atan2(math.Abs(cvaY), math.Abs(cvaX)) * 180 / math.Pi)
	}
	if headConf < 0.25 {
		if landmarks[0].Visibility < 0.25 {
			return reading
		}
		headConf = landmarks[0].Visibility
		headX = scaled[0].X
		headY = scaled[0].Y
	}
	reading.HasHead = true
	reading.Confidence = round3((shoulderConf + hipConf + headConf) / 3)
	dxHead := headX - shoulderMidX
	dyHead := shoulderMidY - headY
	reading.HeadTiltDeg = round1(math.Atan2(dxHead, math.Abs(dyHead)) * 180 / math.Pi)
	return reading
}

func (p *postureEvaluator) Update(reading postureReading, now time.Time) insightFeature {
	if !reading.Valid {
		p.Reset()
		return insightFeature{
			Enabled:   true,
			State:     "unknown",
			Label:     "Pose needed",
			Detail:    "Pose lost — keep your upper body visible in frame.",
			Issues:    []string{"Pose lost — keep your upper body visible in frame."},
			UpdatedAt: timestampPtr(now),
		}
	}
	reading.At = now
	p.readings = append(recentReadings(p.readings, now, postureWindow), reading)
	var shoulderTilt, torsoLean, headTilt, torsoWidth, torsoLength, confidence float64
	var neckGap, neckGapW, leanOffset, earTilt, cva, aspect float64
	headCount, neckCount, earCount, frontCount, torsoCount := 0, 0, 0, 0, 0
	for _, sample := range p.readings {
		if sample.Aspect > 0 {
			aspect = sample.Aspect
		}
		if sample.SideOnKnown && !sample.SideOn {
			shoulderTilt += sample.ShoulderTiltDeg
			frontCount++
		}
		if !sample.HipsHidden {
			torsoLean += sample.TorsoLeanDeg
			torsoWidth += sample.ShoulderWidth
			torsoLength += sample.TorsoLength
			torsoCount++
		}
		confidence += sample.Confidence
		if sample.HasHead {
			headTilt += sample.HeadTiltDeg
			headCount++
		}
		if sample.HasNeck {
			neckGap += sample.NeckGap
			neckGapW += sample.NeckGapW
			leanOffset += sample.LeanOffset
			neckCount++
		}
		if sample.HasEars {
			earTilt += sample.EarTiltDeg
			cva += sample.CVADeg
			earCount++
		}
	}
	count := float64(len(p.readings))
	shoulderTilt /= float64(max(1, frontCount))
	torsoLean /= float64(max(1, torsoCount))
	torsoLength /= float64(max(1, torsoCount))
	ratioWidth := torsoWidth / float64(max(1, torsoCount))
	facesCamera := 2*frontCount > len(p.readings)
	seesTorso := 2*torsoCount > len(p.readings)
	confidence /= count
	hasHead := headCount > 0
	if hasHead {
		headTilt /= float64(headCount)
	}
	hasNeck := neckCount > 0
	if hasNeck {
		neckGap /= float64(neckCount)
		neckGapW /= float64(neckCount)
		leanOffset /= float64(neckCount)
	}
	hasEars := earCount > 0
	if hasEars {
		earTilt /= float64(earCount)
		cva /= float64(earCount)
	}
	shoulderThreshold, torsoThreshold, headThreshold := 10.0, 12.0, 18.0
	extendedBaseline := p.baseline != nil && p.baseline.Extended
	baselineHasTorso := true
	if p.baseline != nil {
		baselineHasTorso = !p.baseline.Extended || p.baseline.HasTorso || p.baseline.TorsoLength > 0
		shoulderTilt -= p.baseline.ShoulderTiltDeg
		if baselineHasTorso {
			torsoLean -= p.baseline.TorsoLeanDeg
		}
		headTilt -= p.baseline.HeadTiltDeg
		if extendedBaseline {
			shoulderThreshold, torsoThreshold, headThreshold = 8.0, 10.0, 10.0
		} else {
			shoulderThreshold, torsoThreshold, headThreshold = 7.0, 8.0, 12.0
		}
	}
	p.deviation = postureDeviation{shoulderTilt, torsoLean, headTilt, 0}
	if p.baseline != nil && hasEars {
		p.deviation.cva = cva - p.baseline.CVADeg
	}
	type postureIssue struct {
		score float64
		text  string
	}
	bestIssue := postureIssue{}
	consider := func(score float64, text string) {
		if score > bestIssue.score {
			bestIssue = postureIssue{score: score, text: text}
		}
	}
	if facesCamera && math.Abs(shoulderTilt) >= shoulderThreshold {
		side := "left"
		if shoulderTilt > 0 {
			side = "right"
		}
		consider(math.Abs(shoulderTilt)/shoulderThreshold, fmt.Sprintf("%s shoulder is lower by %.0f° — level your shoulders.", capitalize(side), math.Abs(shoulderTilt)))
	}
	if seesTorso && (p.baseline == nil || baselineHasTorso) && math.Abs(torsoLean) >= torsoThreshold {
		dir := "left"
		if torsoLean > 0 {
			dir = "right"
		}
		consider(math.Abs(torsoLean)/torsoThreshold, fmt.Sprintf("Torso leans %s by %.0f° — sit or stand upright.", dir, math.Abs(torsoLean)))
	}
	if hasHead && math.Abs(headTilt) >= headThreshold {
		dir := "left"
		if headTilt > 0 {
			dir = "right"
		}
		consider(math.Abs(headTilt)/headThreshold, fmt.Sprintf("Head is tilted %s by %.0f° — center your head over your shoulders.", dir, math.Abs(headTilt)))
	}
	if extendedBaseline {
		// Compare proportions, not image positions: moving the chair or stepping
		// back scales everything together and must not read as slouching.
		// Baselines saved before TorsoLength existed skip these checks.
		if facesCamera && seesTorso && p.baseline.TorsoLength > 0 && p.baseline.ShoulderWidth > 0 && torsoLength > 0 && ratioWidth > 0 {
			baselineRatio := p.baseline.ShoulderWidth / p.baseline.TorsoLength
			change := ratioWidth/torsoLength/baselineRatio - 1
			if change >= 0.18 {
				consider(change/0.18, "Torso is slumped — sit or stand tall and lift your chest.")
			}
			if change <= -0.18 {
				consider(-change/0.18, "Hunching forward — open your shoulders.")
			}
			if hasNeck && p.baseline.HasNeck {
				liveNeckGap, baseNeckGap := neckGapW, p.baseline.NeckGap
				if !p.baseline.NeckGapWidth {
					if aspect > 0 {
						baseNeckGap *= aspect // old baselines stored height-normalized values
					} else {
						liveNeckGap = neckGap
					}
				}
				neckDelta := liveNeckGap/torsoLength - baseNeckGap/p.baseline.TorsoLength
				if neckDelta >= 0.15 {
					consider(neckDelta/0.15, "Head pushed forward — bring your head back over your shoulders.")
				}
				leanDelta := leanOffset/torsoLength - p.baseline.LeanOffset/p.baseline.TorsoLength
				if math.Abs(leanDelta) >= 0.15 {
					consider(math.Abs(leanDelta)/0.15, "Leaning sideways — center your head over your shoulders.")
				}
			}
		}
		if hasEars && p.baseline.HasEars {
			forwardHead := p.baseline.CVADeg - cva
			// Two metres away the ears are some 20 px from the shoulders, where
			// 4° is one pixel of tracking noise.
			if forwardHead >= 10 {
				consider(forwardHead/10, "Head pushed forward — bring your head back over your shoulders.")
			}
			earDelta := earTilt - p.baseline.EarTiltDeg
			if facesCamera && math.Abs(earDelta) >= 10 {
				dir := "left"
				if earDelta > 0 {
					dir = "right"
				}
				consider(math.Abs(earDelta)/10, fmt.Sprintf("Head is tilted %s by %.0f° — keep your ears level over your shoulders.", dir, math.Abs(earDelta)))
			}
		}
	}
	if bestIssue.text != "" {
		return insightFeature{
			Enabled:    true,
			State:      "slouching",
			Label:      "Slouching",
			Detail:     bestIssue.text,
			Issues:     []string{bestIssue.text},
			Confidence: round3(confidence),
			UpdatedAt:  timestampPtr(now),
		}
	}
	detail := "Posture looks balanced — shoulders level, torso upright, head centered."
	if p.baseline != nil {
		detail = goodPostureDetail
	}
	return insightFeature{
		Enabled:    true,
		State:      "good",
		Label:      "Upright",
		Detail:     detail,
		Confidence: round3(confidence),
		UpdatedAt:  timestampPtr(now),
	}
}

// --- gesture ---

type gestureObservation struct {
	Valid       bool
	LeftRaised  bool
	RightRaised bool
	LeftOut     bool
	RightOut    bool
	LeftX       float64
	RightX      float64
}

type gestureEvaluator struct {
	candidate      string
	candidateCount int
	active         string
	waveSide       string
	waveX          []float64
	waveAt         []time.Time // capture time of each waveX entry
}

// waveWindow spans at least one full wave at the usual 1-2 Hz.
const waveWindow = 1500 * time.Millisecond

func (g *gestureEvaluator) clearWave() {
	g.waveSide = ""
	g.waveX = g.waveX[:0]
	g.waveAt = g.waveAt[:0]
}

func (g *gestureEvaluator) Reset() {
	g.candidate = ""
	g.candidateCount = 0
	g.active = ""
	g.clearWave()
}

func observeGesture(landmarks []poseLandmark, width, height int) gestureObservation {
	if len(landmarks) < 33 {
		return gestureObservation{}
	}
	scaled := scaleLandmarks(landmarks, width, height)
	// The model also guesses hidden wrists; an average with the shoulder hides that.
	gestureVisibility := 0.35
	leftSeen := min(landmarks[11].Visibility, landmarks[15].Visibility) >= gestureVisibility
	rightSeen := min(landmarks[12].Visibility, landmarks[16].Visibility) >= gestureVisibility
	// The torso is the person's ruler: thresholds stay the same at any distance
	// and camera angle, and do not depend on a measured hand position.
	torso := math.Hypot((scaled[11].X+scaled[12].X-scaled[23].X-scaled[24].X)/2, (scaled[11].Y+scaled[12].Y-scaled[23].Y-scaled[24].Y)/2)
	if torso < 1 {
		torso = 1
	}
	centerX := (scaled[11].X + scaled[12].X) / 2
	shoulderWidth := math.Abs(scaled[12].X - scaled[11].X)
	// Use the torso and shoulders together: a guessed hip line should not make a
	// normal hand raise or arm extension impossible to reach. Side-on, the
	// shoulders nearly coincide, so the torso is the only reliable ruler.
	raisedMargin := 0.25 * torso
	outDistance := 0.85 * torso
	if shoulderWidth >= 0.35*torso {
		raisedMargin = min(raisedMargin, 0.40*shoulderWidth)
		outDistance = min(outDistance, 1.10*shoulderWidth)
	}
	raisedMargin = max(4, raisedMargin)
	outDistance = max(8, outDistance)
	outHeightTolerance := max(0.40*torso, 0.30*shoulderWidth)
	leftOut := leftSeen &&
		(scaled[15].X-centerX)*(scaled[11].X-centerX) > 0 &&
		math.Abs(scaled[15].X-scaled[11].X) > outDistance &&
		math.Abs(scaled[15].Y-scaled[11].Y) < outHeightTolerance
	rightOut := rightSeen &&
		(scaled[16].X-centerX)*(scaled[12].X-centerX) > 0 &&
		math.Abs(scaled[16].X-scaled[12].X) > outDistance &&
		math.Abs(scaled[16].Y-scaled[12].Y) < outHeightTolerance
	span := torso
	if width > 0 {
		span /= float64(width) // wave positions are normalized to the torso
	}
	return gestureObservation{
		Valid:       true,
		LeftRaised:  leftSeen && scaled[15].Y < scaled[11].Y-raisedMargin,
		RightRaised: rightSeen && scaled[16].Y < scaled[12].Y-raisedMargin,
		LeftOut:     leftOut,
		RightOut:    rightOut,
		LeftX:       (landmarks[15].X - landmarks[11].X) / span,
		RightX:      (landmarks[16].X - landmarks[12].X) / span,
	}
}

func (g *gestureEvaluator) Update(obs gestureObservation, now time.Time) insightFeature {
	if !obs.Valid {
		g.Reset()
		return insightFeature{Enabled: true, State: "unknown", Label: "No pose", Detail: "Pose lost — raise a hand in front of the camera.", UpdatedAt: timestampPtr(now)}
	}
	raw := "none"
	if obs.LeftRaised && obs.RightRaised {
		raw = "hands_up"
		g.clearWave()
	} else if obs.LeftRaised || obs.RightRaised {
		side := "left"
		x := obs.LeftX
		if obs.RightRaised && !obs.LeftRaised {
			side = "right"
			x = obs.RightX
		}
		if g.waveSide != side {
			g.clearWave()
			g.waveSide = side
		}
		g.waveX = append(g.waveX, x)
		g.waveAt = append(g.waveAt, now)
		stale := 0
		for now.Sub(g.waveAt[stale]) > waveWindow {
			stale++
		}
		g.waveX = append(g.waveX[:0], g.waveX[stale:]...)
		g.waveAt = append(g.waveAt[:0], g.waveAt[stale:]...)
		if detectWave(g.waveX) {
			raw = "wave"
		} else {
			raw = "hand_raised"
		}
	} else if obs.LeftOut && obs.RightOut {
		raw = "arms_out"
		g.clearWave()
	} else if obs.LeftOut || obs.RightOut {
		raw = "arm_out"
		g.clearWave()
	} else {
		g.clearWave()
	}
	if raw == g.candidate {
		g.candidateCount++
	} else {
		g.candidate = raw
		g.candidateCount = 1
	}
	if g.candidateCount >= 2 {
		g.active = g.candidate
	}
	switch g.active {
	case "hands_up":
		return insightFeature{Enabled: true, State: "hands_up", Label: "Both hands up", Detail: "Both hands raised above shoulders.", UpdatedAt: timestampPtr(now)}
	case "wave":
		return insightFeature{Enabled: true, State: "wave", Label: "Wave", Detail: "Waving gesture detected.", UpdatedAt: timestampPtr(now)}
	case "hand_raised":
		side := "left"
		if obs.RightRaised && !obs.LeftRaised {
			side = "right"
		}
		return insightFeature{Enabled: true, State: "hand_raised", Label: "Hand raised", Detail: capitalize(side) + " hand raised above shoulder.", UpdatedAt: timestampPtr(now)}
	case "arms_out":
		return insightFeature{Enabled: true, State: "arms_out", Label: "Arms out", Detail: "Both arms extended out at shoulder height.", UpdatedAt: timestampPtr(now)}
	case "arm_out":
		side := "left"
		if obs.RightOut && !obs.LeftOut {
			side = "right"
		}
		return insightFeature{Enabled: true, State: "arm_out", Label: "Arm out", Detail: capitalize(side) + " arm extended out at shoulder height.", UpdatedAt: timestampPtr(now)}
	default:
		return insightFeature{Enabled: true, State: "none", Label: "None", Detail: "No gesture — raise a hand, wave, or extend an arm out.", UpdatedAt: timestampPtr(now)}
	}
}

func detectWave(xs []float64) bool {
	if len(xs) < 4 {
		return false
	}
	min, max := xs[0], xs[0]
	for _, x := range xs[1:] {
		if x < min {
			min = x
		}
		if x > max {
			max = x
		}
	}
	if max-min < 0.35 {
		return false
	}
	directionChanges := 0
	lastDir := 0
	for i := 1; i < len(xs); i++ {
		diff := xs[i] - xs[i-1]
		if math.Abs(diff) < 0.05 {
			continue
		}
		dir := 1
		if diff < 0 {
			dir = -1
		}
		if lastDir != 0 && dir != lastDir {
			directionChanges++
		}
		lastDir = dir
	}
	return directionChanges >= 2
}

// --- rest / inactivity ---

type restObservation struct {
	Valid     bool
	Lying     bool
	CenterX   float64
	CenterY   float64
	Width     int
	Height    int
	Torso     float64
	Points    [4][2]float64 // torso, wrists, head; only bits in PointMask are valid
	PointMask uint8
}

type restEvaluator struct {
	lastCenter [2]float64
	haveCenter bool
	lastPoints [4][2]float64
	havePoints [4]bool
	lastMoveAt time.Time
	lyingSince time.Time
	lastSeenAt time.Time
}

// restPoseGrace bridges missed poses: a still person is often lost for a frame,
// which must not restart the inactivity timer.
const restPoseGrace = 10 * time.Second

func (r *restEvaluator) Reset() {
	r.haveCenter = false
	r.lastPoints, r.havePoints = [4][2]float64{}, [4]bool{}
	r.lastMoveAt = time.Time{}
	r.lyingSince = time.Time{}
	r.lastSeenAt = time.Time{}
}

func observeRest(landmarks []poseLandmark, width, height int, position bodyPosition) restObservation {
	if len(landmarks) < 33 {
		return restObservation{}
	}
	if landmarkConfidence(landmarks, 11, 12, 23, 24) < 0.25 {
		return restObservation{}
	}
	scaled := scaleLandmarks(landmarks, width, height)
	centerX := (scaled[11].X + scaled[12].X + scaled[23].X + scaled[24].X) / 4
	centerY := (scaled[11].Y + scaled[12].Y + scaled[23].Y + scaled[24].Y) / 4
	shoulderX := (scaled[11].X + scaled[12].X) / 2
	shoulderY := (scaled[11].Y + scaled[12].Y) / 2
	hipX := (scaled[23].X + scaled[24].X) / 2
	hipY := (scaled[23].Y + scaled[24].Y) / 2
	observation := restObservation{
		Valid:     true,
		Lying:     position == positionLying,
		CenterX:   centerX,
		CenterY:   centerY,
		Width:     width,
		Height:    height,
		Torso:     math.Hypot(shoulderX-hipX, shoulderY-hipY),
		Points:    [4][2]float64{{centerX, centerY}},
		PointMask: 1,
	}
	if landmarks[15].Visibility >= 0.35 {
		observation.Points[1] = [2]float64{scaled[15].X, scaled[15].Y}
		observation.PointMask |= 1 << 1
	}
	if landmarks[16].Visibility >= 0.35 {
		observation.Points[2] = [2]float64{scaled[16].X, scaled[16].Y}
		observation.PointMask |= 1 << 2
	}
	if landmarkConfidence(landmarks, 7, 8) >= 0.35 {
		observation.Points[3] = [2]float64{(scaled[7].X + scaled[8].X) / 2, (scaled[7].Y + scaled[8].Y) / 2}
		observation.PointMask |= 1 << 3
	}
	return observation
}

func (r *restEvaluator) Update(obs restObservation, now time.Time) insightFeature {
	if !obs.Valid {
		if now.Sub(r.lastSeenAt) > restPoseGrace {
			r.Reset()
		}
		return insightFeature{Enabled: true, State: "unknown", Label: "Pose needed", Detail: "Pose lost — cannot assess rest.", UpdatedAt: timestampPtr(now)}
	}
	r.lastSeenAt = now
	if !r.haveCenter {
		r.haveCenter = true
		r.lastCenter = [2]float64{obs.CenterX, obs.CenterY}
		r.lastMoveAt = now
	}
	width := obs.Width
	height := obs.Height
	if width <= 0 {
		width = 640
	}
	if height <= 0 {
		height = 360
	}
	threshold := 0.015 * math.Hypot(float64(width), float64(height))
	if obs.Torso > 0 {
		threshold = max(4, 0.18*obs.Torso)
	}
	moved := math.Hypot(obs.CenterX-r.lastCenter[0], obs.CenterY-r.lastCenter[1]) > threshold
	for i := range 4 {
		if obs.PointMask&(1<<i) == 0 {
			r.havePoints[i] = false
			continue
		}
		point := obs.Points[i]
		if !r.havePoints[i] {
			r.havePoints[i] = true
			r.lastPoints[i] = point
			continue
		}
		if math.Hypot(point[0]-r.lastPoints[i][0], point[1]-r.lastPoints[i][1]) > threshold {
			moved = true
			r.lastPoints[i] = point
		}
	}
	if moved {
		// Keep the reference until it is left, so slow movement adds up.
		r.lastCenter = [2]float64{obs.CenterX, obs.CenterY}
		r.lastMoveAt = now
		r.lyingSince = time.Time{}
	}
	if obs.Lying {
		if moved {
			return insightFeature{Enabled: true, State: "active", Label: "Active", Detail: "Movement detected while lying down.", UpdatedAt: timestampPtr(now)}
		}
		if r.lyingSince.IsZero() {
			r.lyingSince = now
		}
		if now.Sub(r.lyingSince) >= 5*time.Second {
			return insightFeature{
				Enabled:   true,
				State:     "resting",
				Label:     "Resting (lying)",
				Detail:    fmt.Sprintf("Lying down and still for %s.", formatDuration(now.Sub(r.lyingSince))),
				UpdatedAt: timestampPtr(now),
			}
		}
		return insightFeature{
			Enabled:   true,
			State:     "active",
			Label:     "Lying down",
			Detail:    "Lying posture detected — confirming rest…",
			UpdatedAt: timestampPtr(now),
		}
	}
	r.lyingSince = time.Time{}
	stillFor := now.Sub(r.lastMoveAt)
	if stillFor >= time.Minute {
		return insightFeature{
			Enabled:   true,
			State:     "still",
			Label:     "Still",
			Detail:    fmt.Sprintf("Hardly moved for %s.", formatDuration(stillFor)),
			UpdatedAt: timestampPtr(now),
		}
	}
	if stillFor < 10*time.Second {
		return insightFeature{Enabled: true, State: "active", Label: "Active", Detail: "Movement detected.", UpdatedAt: timestampPtr(now)}
	}
	return insightFeature{
		Enabled:   true,
		State:     "active",
		Label:     "Active",
		Detail:    fmt.Sprintf("Last moved %s ago.", formatDuration(stillFor)),
		UpdatedAt: timestampPtr(now),
	}
}

func formatDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	if d < time.Minute {
		return fmt.Sprintf("%.0fs", d.Seconds())
	}
	hours := int(d / time.Hour)
	minutes := int((d % time.Hour) / time.Minute)
	seconds := int((d % time.Minute) / time.Second)
	if hours > 0 {
		return fmt.Sprintf("%dh %dm", hours, minutes)
	}
	if seconds > 0 {
		return fmt.Sprintf("%dm %ds", minutes, seconds)
	}
	return fmt.Sprintf("%dm", minutes)
}

func capitalize(value string) string {
	if value == "" {
		return value
	}
	return strings.ToUpper(value[:1]) + value[1:]
}

func (a *App) handleInsightsStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.insights.Status())
}

// handleInsightsStream pushes the status as server-sent events: a changed state
// at once, other updates (skeleton, details) at most once per interval.
func (a *App) handleInsightsStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	interval := time.Second
	if r.URL.Query().Get("live") == "1" {
		interval = 150 * time.Millisecond // the skeleton follows the picture
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	controller := http.NewResponseController(w)
	timer := time.NewTimer(interval)
	defer timer.Stop()
	lastStates, due := "", true
	for {
		updated := a.insights.updates()
		status := a.insights.Status()
		states := strings.Join([]string{status.Presence.Label, status.Pets.Label, status.Posture.Label, status.Posture.Verdict, status.Gesture.Label, status.HandGesture.Label, status.Rest.Label}, "/")
		if status.Calibration != nil {
			states += "/" + status.Calibration.State
		}
		if due || states != lastStates {
			lastStates = states
			data, err := json.Marshal(status)
			if err != nil {
				return
			}
			_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := fmt.Fprintf(w, "data: %s\n\n", data); err != nil {
				return
			}
			if err := controller.Flush(); err != nil {
				return
			}
			timer.Reset(interval)
			due = false
		}
		select {
		case <-r.Context().Done():
			return
		case <-updated:
		case <-timer.C:
			due = true
		}
	}
}

// feedbackStates are the answers offered for "What was really happening?".
var feedbackStates = map[string]bool{
	"sitting": true, "standing": true, "lying": true, "upright": true, "slouching": true,
	"no gesture": true, "hand raised": true, "waving": true, "hand sign": true,
}

// feedbackJoints are head, shoulders, arms and legs.
var feedbackJoints = []int{0, 7, 8, 11, 12, 13, 14, 15, 16, 23, 24, 25, 26, 27, 28}

// handleInsightsFeedback logs a wrong result together with the pose behind it,
// which is what tuning the rules needs. No picture is stored.
func (a *App) handleInsightsFeedback(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	var request struct {
		Actual string `json:"actual"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&request); err != nil || !feedbackStates[request.Actual] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "choose what was really happening"})
		return
	}
	status := a.insights.Status()
	if len(status.Landmarks) < 33 {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no body is tracked right now"})
		return
	}
	var joints strings.Builder
	for _, index := range feedbackJoints {
		lm := status.Landmarks[index]
		fmt.Fprintf(&joints, " %d:%.3f,%.3f,%.3f,%.2f", index, lm.X, lm.Y, lm.Z, lm.Visibility)
	}
	log.Printf("feedback: actual=%q shown posture=%q verdict=%q gesture=%q hand=%q rest=%q %s joints(x,y,z,visible)%s",
		request.Actual, status.Posture.Label, status.Posture.Verdict, status.Gesture.Label, status.HandGesture.Label, status.Rest.Label,
		measureBody(status.Landmarks, status.ImageWidth, status.ImageHeight), joints.String())
	for _, line := range a.insights.recentPostureTrace() {
		log.Printf("feedback: before %s", line)
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "logged"})
}

func (a *App) handleInsightsSettings(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	var request struct {
		PresenceEnabled bool `json:"presenceEnabled"`
		PostureEnabled  bool `json:"postureEnabled"`
		GestureEnabled  bool `json:"gestureEnabled"`
		RestEnabled     bool `json:"restEnabled"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid insights settings JSON"})
		return
	}
	updated, err := a.updateInsightSettings(request.PresenceEnabled, request.PostureEnabled, request.GestureEnabled, request.RestEnabled)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("insights: settings updated presence=%v posture=%v gesture=%v rest=%v",
		updated.InsightPresenceEnabled, updated.InsightPostureEnabled, updated.InsightGestureEnabled, updated.InsightRestEnabled)
	writeJSON(w, http.StatusOK, a.insights.Status())
}
