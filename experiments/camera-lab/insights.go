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
	Detail     string     `json:"detail,omitempty"`
	Issues     []string   `json:"issues,omitempty"`
	Confidence float64    `json:"confidence,omitempty"`
	UpdatedAt  *time.Time `json:"updatedAt,omitempty"`
	Error      string     `json:"error,omitempty"`
}

type insightsStatus struct {
	Running         bool             `json:"running"`
	PoseActive      bool             `json:"poseActive"`
	PoseError       string           `json:"poseError,omitempty"`
	ImageWidth      int              `json:"imageWidth,omitempty"`
	ImageHeight     int              `json:"imageHeight,omitempty"`
	Landmarks       []poseLandmark   `json:"landmarks,omitempty"`
	Presence        insightFeature   `json:"presence"`
	Posture         insightFeature   `json:"posture"`
	Gesture         insightFeature   `json:"gesture"`
	HandGesture     insightFeature   `json:"handGesture"`
	Rest            insightFeature   `json:"rest"`
	Findings        []string         `json:"findings,omitempty"`
	PostureBaseline *postureBaseline `json:"postureBaseline,omitempty"`
	UpdatedAt       *time.Time       `json:"updatedAt,omitempty"`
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

	presence            insightFeature
	posture             insightFeature
	gesture             insightFeature
	handGesture         insightFeature
	rest                insightFeature
	poseActive          bool
	poseError           string
	landmarks           []poseLandmark
	imageW              int
	imageH              int
	updatedAt           time.Time
	postureCandidate    postureBaseline
	hasPostureCandidate bool
}

func newInsightManager(cfg Config, live *liveManager, pose *poseGateway, activity *sceneActivity, shared *sharedDetector) *insightManager {
	return &insightManager{
		cfg:      cfg,
		live:     live,
		pose:     pose,
		activity: activity,
		shared:   shared,
		client:   &http.Client{Timeout: 8 * time.Second},
	}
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
	m.stopRunLocked()
}

func (m *insightManager) UpdateSettings(cfg Config) {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.mu.Lock()
	m.cfg = cfg
	m.mu.Unlock()
	m.stopRunLocked()
	m.startRunLocked()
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
	m.posture = insightFeature{}
	m.gesture = insightFeature{}
	m.handGesture = insightFeature{}
	m.rest = insightFeature{}
	m.poseActive = false
	m.poseError = ""
	m.landmarks = nil
	m.imageW = 0
	m.imageH = 0
	m.hasPostureCandidate = false
	m.updatedAt = time.Now()
	if !needPresence && !needPose {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	m.cancel = cancel
	m.done = done
	m.mu.Unlock()

	var wg sync.WaitGroup
	if needPresence {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runPresence(ctx, cfg)
		}()
	}
	if needPose {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runPoseInsights(ctx, cfg)
		}()
	}
	if cfg.InsightGestureEnabled {
		wg.Add(1)
		go func() {
			defer wg.Done()
			m.runHandGesture(ctx, cfg)
		}()
	}
	go func() {
		wg.Wait()
		close(done)
	}()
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
	status.Presence = normalizeInsightFeature(m.presence, cfg.InsightPresenceEnabled, m.running)
	status.Posture = normalizeInsightFeature(m.posture, cfg.InsightPostureEnabled, m.running)
	status.Gesture = normalizeInsightFeature(m.gesture, cfg.InsightGestureEnabled, m.running)
	status.HandGesture = normalizeInsightFeature(m.handGesture, cfg.InsightGestureEnabled, m.running)
	status.Rest = normalizeInsightFeature(m.rest, cfg.InsightRestEnabled, m.running)
	status.Findings = m.findingsLocked(status, cfg)
	status.PostureBaseline = copyPostureBaseline(cfg.PostureBaseline)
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

func normalizeInsightFeature(stored insightFeature, enabled, running bool) insightFeature {
	if !enabled {
		return insightFeature{Enabled: false, State: "disabled", Label: "Disabled", Detail: "Enable this insight to start detecting."}
	}
	if !running {
		return insightFeature{Enabled: true, State: "idle", Label: "Not running", Detail: "Start the vision stack to run this insight."}
	}
	if stored.Label == "" {
		return insightFeature{Enabled: true, State: "waiting", Label: "Starting…", Detail: "Waiting for first camera sample."}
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

func (m *insightManager) setPresence(feature insightFeature) {
	now := time.Now()
	m.mu.Lock()
	m.presence = feature
	m.updatedAt = now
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
	m.mu.Unlock()
}

func (m *insightManager) setPostureCandidate(candidate postureBaseline) {
	m.mu.Lock()
	m.postureCandidate = candidate
	m.hasPostureCandidate = true
	m.mu.Unlock()
}

func (m *insightManager) clearPostureCandidate() {
	m.mu.Lock()
	m.hasPostureCandidate = false
	m.mu.Unlock()
}

func (m *insightManager) PostureBaselineCandidate() (postureBaseline, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.postureCandidate, m.hasPostureCandidate
}

// runPresence checks once a second while something moves. In a still scene the
// last answer stands, so it is only re-verified occasionally.
func (m *insightManager) runPresence(ctx context.Context, cfg Config) {
	frames, unsubscribe := m.live.subscribe(cfg.MotionStreamPath, time.Second)
	defer unsubscribe()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	evaluator := &presenceEvaluator{}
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
				m.setPresence(insightFeature{
					Enabled:   true,
					State:     "error",
					Label:     "No camera frames",
					Detail:    "Waiting for camera frames on the vision stream.",
					Error:     "camera frames unavailable",
					UpdatedAt: timestampPtr(now),
				})
				continue
			}
			if latest == nil || now.Sub(checkedAt) < evaluator.checkInterval(m.activity.Quiet(now, presenceQuietAfter)) {
				continue
			}
			checkedAt = now
			frame := latest
			latest = nil
			result := m.shared.Detect(ctx, detectorURL, frame, threshold, []string{"person"}, cfg.DetectorClasses)
			if ctx.Err() != nil {
				return
			}
			if result.Status != "done" {
				m.mu.Lock()
				feature := m.presence
				feature.Enabled = true
				feature.Error = result.Error
				feature.Detail = "Presence check failed: " + result.Error
				if feature.Label == "" {
					feature.State = "error"
					feature.Label = "Detector unavailable"
				}
				feature.UpdatedAt = timestampPtr(now)
				m.presence = feature
				m.updatedAt = now
				m.mu.Unlock()
				continue
			}
			evaluator.Update(now, result, cfg.Zones)
			feature := evaluator.Feature(now)
			feature.Error = ""
			m.setPresence(feature)
		}
	}
}

func (m *insightManager) runHandGesture(ctx context.Context, cfg Config) {
	frames, unsubscribe := m.live.subscribe(cfg.MotionStreamPath, 333*time.Millisecond)
	defer unsubscribe()
	ticker := time.NewTicker(333 * time.Millisecond)
	defer ticker.Stop()
	detectorURL := strings.TrimRight(cfg.DetectorURL, "/")
	evaluator := &handGestureEvaluator{}
	started := time.Now()
	var latest []byte
	var lastFrameAt, calledAt time.Time
	misses := 0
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
			nowTime := time.Now()
			if (lastFrameAt.IsZero() && nowTime.Sub(started) > 10*time.Second) ||
				(!lastFrameAt.IsZero() && nowTime.Sub(lastFrameAt) > 10*time.Second) {
				latest = nil
				evaluator.Reset()
				m.setHandGesture(insightFeature{
					Enabled:   true,
					State:     "error",
					Label:     "No camera frames",
					Detail:    "Waiting for camera frames on the vision stream.",
					Error:     "camera frames unavailable",
					UpdatedAt: timestampPtr(nowTime.UTC()),
				})
				continue
			}
			if latest == nil {
				continue
			}
			now := nowTime.UTC()
			frame := latest
			latest = nil
			// Gate the gesture model on a pose-confirmed hand above the hips. This
			// keeps the extra model idle/cool when the user is not gesturing.
			m.mu.Lock()
			landmarks, width, height := m.landmarks, m.imageW, m.imageH
			m.mu.Unlock()
			region, raised := raisedHandRegion(landmarks, width, height)
			if !raised {
				misses = 0
				m.setHandGesture(evaluator.Update(handGestureObservation{}, now))
				continue
			}
			// A raised hand that keeps showing no sign (resting on the chin,
			// holding a phone) is checked about once a second instead.
			if misses >= 6 && now.Sub(calledAt) < time.Second {
				continue
			}
			calledAt = now
			result, err := callHandGesture(ctx, m.client, detectorURL, frame, region)
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				errText := redactSecrets(err.Error())
				m.setHandGesture(insightFeature{
					Enabled:   true,
					State:     "error",
					Label:     "Gesture model unavailable",
					Detail:    errText,
					Error:     errText,
					UpdatedAt: timestampPtr(now),
				})
				continue
			}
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
			m.setHandGesture(evaluator.Update(handGestureObservation{
				Name:       best.Gesture,
				Score:      best.Score,
				Handedness: best.Handedness,
			}, now))
		}
	}
}

func (m *insightManager) setHandGesture(feature insightFeature) {
	m.mu.Lock()
	m.handGesture = feature
	m.updatedAt = time.Now()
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
	shoulders := math.Abs(scaled[11].X - scaled[12].X)
	half := max(0.8*forearm, 0.5*shoulders, 48)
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

type handGestureEvaluator struct {
	candidate    string
	count        int
	active       string
	activeObs    handGestureObservation
	candidateObs handGestureObservation
}

func (e *handGestureEvaluator) Reset() {
	e.candidate = ""
	e.count = 0
	e.active = ""
	e.activeObs = handGestureObservation{}
	e.candidateObs = handGestureObservation{}
}

func (e *handGestureEvaluator) Update(obs handGestureObservation, now time.Time) insightFeature {
	rawState, _ := mapHandGesture(obs.Name)
	if rawState != e.candidate {
		e.candidate = rawState
		e.count = 1
		e.candidateObs = obs
	} else {
		e.count++
		e.candidateObs = obs
	}
	if e.count >= 2 {
		e.active = e.candidate
		e.activeObs = e.candidateObs
	}
	state, label := mapHandGesture(e.activeObs.Name)
	if e.active == "none" {
		return insightFeature{
			Enabled:   true,
			State:     "none",
			Label:     "No hand gesture",
			Detail:    "Show a static hand sign — thumbs up, open palm, victory, pointing, fist.",
			UpdatedAt: timestampPtr(now),
		}
	}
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
// full rate, and a quiet rate high enough to notice a hand starting to move.
func insightPoseDemand(cfg Config) poseDemand {
	if cfg.InsightGestureEnabled {
		return poseDemand{ActiveFPS: float64(clampPoseFPS(cfg.InsightFPS, 6)), QuietFPS: 2}
	}
	return poseDemand{ActiveFPS: float64(min(2, clampPoseFPS(cfg.InsightFPS, 6))), QuietFPS: 1}
}

func (m *insightManager) runPoseInsights(ctx context.Context, cfg Config) {
	samples, unsubscribe := m.pose.subscribe(insightPoseDemand(cfg))
	defer unsubscribe()
	postureEvaluator := newPostureEvaluator(cfg.PostureBaseline)
	gestureEvaluator := &gestureEvaluator{}
	restEvaluator := &restEvaluator{}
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
				postureEvaluator.Reset()
				gestureEvaluator.Reset()
				restEvaluator.Reset()
				m.clearPostureCandidate()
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
				postureEvaluator.Reset()
				gestureEvaluator.Reset()
				restFeature := restEvaluator.Update(restObservation{}, now)
				m.clearPostureCandidate()
				m.setPoseFeatures(
					poseLostFeature(now, "Pose lost — keep your upper body visible in frame."),
					insightFeature{Enabled: true, State: "none", Label: "No pose", Detail: "Pose lost — raise a hand in front of the camera.", UpdatedAt: timestampPtr(now)},
					restFeature,
					nil, result.ImageWidth, result.ImageHeight, "", true,
				)
				continue
			}
			var postureFeature, gestureFeature, restFeature insightFeature
			if cfg.InsightPostureEnabled {
				reading := measurePosture(result.Landmarks, result.ImageWidth, result.ImageHeight)
				postureFeature = postureEvaluator.Update(reading, now)
				if reading.Valid {
					if candidate, ok := postureEvaluator.Baseline(); ok {
						m.setPostureCandidate(candidate)
					}
				} else {
					m.clearPostureCandidate()
				}
			}
			if cfg.InsightGestureEnabled {
				gestureFeature = gestureEvaluator.Update(observeGesture(result.Landmarks, result.ImageWidth, result.ImageHeight), now)
			}
			if cfg.InsightRestEnabled {
				restFeature = restEvaluator.Update(observeRest(result.Landmarks, result.ImageWidth, result.ImageHeight), now)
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
	presencePresentRecheck = 10 * time.Second
	presenceAbsentRecheck  = 30 * time.Second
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
	ShoulderMidY    float64 // normalized 0..1 image y of shoulder midpoint
	ShoulderWidth   float64 // normalized 0..1 horizontal shoulder span
	TorsoLength     float64 // shoulder-to-hip distance in image widths
	NeckGap         float64 // normalized nose.y - shoulder midpoint y
	LeanOffset      float64 // normalized nose.x - shoulder midpoint x
	EarTiltDeg      float64 // signed ear-line angle from horizontal
	CVADeg          float64 // craniovertebral angle from horizontal (90 = upright)
	HasHead         bool
	HasNeck         bool
	HasEars         bool
}

// postureBaseline stores neutral-pose measurements captured while the person
// stands upright. Subtracting it cancels camera tilt and overhead perspective
// offsets before posture thresholds are evaluated. Extended is true for
// baselines captured with the posture-guard-style multi-feature measurements.
type postureBaseline struct {
	ShoulderTiltDeg float64    `json:"shoulderTiltDeg"`
	TorsoLeanDeg    float64    `json:"torsoLeanDeg"`
	HeadTiltDeg     float64    `json:"headTiltDeg"`
	ShoulderMidY    float64    `json:"shoulderMidY,omitempty"`
	ShoulderWidth   float64    `json:"shoulderWidth,omitempty"`
	TorsoLength     float64    `json:"torsoLength,omitempty"`
	NeckGap         float64    `json:"neckGap,omitempty"`
	LeanOffset      float64    `json:"leanOffset,omitempty"`
	EarTiltDeg      float64    `json:"earTiltDeg,omitempty"`
	CVADeg          float64    `json:"cvaDeg,omitempty"`
	HasHead         bool       `json:"hasHead,omitempty"`
	HasNeck         bool       `json:"hasNeck,omitempty"`
	HasEars         bool       `json:"hasEars,omitempty"`
	Extended        bool       `json:"extended,omitempty"`
	CalibratedAt    *time.Time `json:"calibratedAt,omitempty"`
}

const (
	// Windows are times, not sample counts, because the pose rate varies.
	postureWindow         = 2 * time.Second
	postureBaselineWindow = 3 * time.Second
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

type postureEvaluator struct {
	baseline        *postureBaseline
	readings        []postureReading
	baselineHistory []postureReading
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
	p.baselineHistory = p.baselineHistory[:0]
}

// Baseline returns the signed average of recent readings, used to capture the
// user's upright reference pose. It averages postureBaselineWindow of samples.
func (p *postureEvaluator) Baseline() (postureBaseline, bool) {
	samples := p.baselineHistory
	if len(samples) == 0 {
		samples = p.readings
	}
	if len(samples) == 0 {
		return postureBaseline{}, false
	}
	var shoulder, torso, head, shoulderY, shoulderWidth, torsoLength, neckGap, leanOffset, earTilt, cva float64
	headCount, neckCount, earCount := 0, 0, 0
	for _, reading := range samples {
		shoulder += reading.ShoulderTiltDeg
		torso += reading.TorsoLeanDeg
		shoulderY += reading.ShoulderMidY
		shoulderWidth += reading.ShoulderWidth
		torsoLength += reading.TorsoLength
		if reading.HasHead {
			head += reading.HeadTiltDeg
			headCount++
		}
		if reading.HasNeck {
			neckGap += reading.NeckGap
			leanOffset += reading.LeanOffset
			neckCount++
		}
		if reading.HasEars {
			earTilt += reading.EarTiltDeg
			cva += reading.CVADeg
			earCount++
		}
	}
	count := float64(len(samples))
	baseline := postureBaseline{
		ShoulderTiltDeg: round1(shoulder / count),
		TorsoLeanDeg:    round1(torso / count),
		ShoulderMidY:    round3(shoulderY / count),
		ShoulderWidth:   round3(shoulderWidth / count),
		TorsoLength:     round3(torsoLength / count),
		HasHead:         headCount > 0,
		HasNeck:         neckCount > 0,
		HasEars:         earCount > 0,
		Extended:        true,
	}
	if headCount > 0 {
		baseline.HeadTiltDeg = round1(head / float64(headCount))
	}
	if neckCount > 0 {
		baseline.NeckGap = round3(neckGap / float64(neckCount))
		baseline.LeanOffset = round3(leanOffset / float64(neckCount))
	}
	if earCount > 0 {
		baseline.EarTiltDeg = round1(earTilt / float64(earCount))
		baseline.CVADeg = round1(cva / float64(earCount))
	}
	return baseline, true
}

func measurePosture(landmarks []poseLandmark, width, height int) postureReading {
	if len(landmarks) < 33 {
		return postureReading{}
	}
	scaled := scaleLandmarks(landmarks, width, height)
	shoulderConf := landmarkConfidence(landmarks, 11, 12)
	hipConf := landmarkConfidence(landmarks, 23, 24)
	if shoulderConf < 0.25 || hipConf < 0.25 {
		return postureReading{Confidence: round3(math.Min(shoulderConf, hipConf))}
	}
	reading := postureReading{
		Valid:      true,
		Confidence: round3((shoulderConf + hipConf) / 2),
	}
	shoulderMidXNorm := (landmarks[11].X + landmarks[12].X) / 2
	shoulderMidYNorm := (landmarks[11].Y + landmarks[12].Y) / 2
	reading.ShoulderMidY = round3(shoulderMidYNorm)
	reading.ShoulderWidth = round3(math.Abs(landmarks[12].X - landmarks[11].X))
	if landmarks[0].Visibility >= 0.25 {
		reading.HasNeck = true
		reading.NeckGap = round3(landmarks[0].Y - shoulderMidYNorm)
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
	if width > 0 {
		reading.TorsoLength = round3(math.Hypot(dxTorso, dyTorso) / float64(width))
	}
	reading.TorsoLeanDeg = round1(math.Atan2(dxTorso, math.Abs(dyTorso)) * 180 / math.Pi)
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
	p.baselineHistory = append(recentReadings(p.baselineHistory, now, postureBaselineWindow), reading)
	var shoulderTilt, torsoLean, headTilt, shoulderWidth, torsoLength, confidence float64
	var neckGap, leanOffset, earTilt, cva float64
	headCount, neckCount, earCount := 0, 0, 0
	for _, sample := range p.readings {
		shoulderTilt += sample.ShoulderTiltDeg
		torsoLean += sample.TorsoLeanDeg
		shoulderWidth += sample.ShoulderWidth
		torsoLength += sample.TorsoLength
		confidence += sample.Confidence
		if sample.HasHead {
			headTilt += sample.HeadTiltDeg
			headCount++
		}
		if sample.HasNeck {
			neckGap += sample.NeckGap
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
	shoulderTilt /= count
	torsoLean /= count
	shoulderWidth /= count
	torsoLength /= count
	confidence /= count
	hasHead := headCount > 0
	if hasHead {
		headTilt /= float64(headCount)
	}
	hasNeck := neckCount > 0
	if hasNeck {
		neckGap /= float64(neckCount)
		leanOffset /= float64(neckCount)
	}
	hasEars := earCount > 0
	if hasEars {
		earTilt /= float64(earCount)
		cva /= float64(earCount)
	}
	shoulderThreshold, torsoThreshold, headThreshold := 10.0, 12.0, 18.0
	extendedBaseline := p.baseline != nil && p.baseline.Extended
	if p.baseline != nil {
		shoulderTilt -= p.baseline.ShoulderTiltDeg
		torsoLean -= p.baseline.TorsoLeanDeg
		headTilt -= p.baseline.HeadTiltDeg
		if extendedBaseline {
			shoulderThreshold, torsoThreshold, headThreshold = 8.0, 10.0, 10.0
		} else {
			shoulderThreshold, torsoThreshold, headThreshold = 7.0, 8.0, 12.0
		}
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
	if math.Abs(shoulderTilt) >= shoulderThreshold {
		side := "left"
		if shoulderTilt > 0 {
			side = "right"
		}
		consider(math.Abs(shoulderTilt)/shoulderThreshold, fmt.Sprintf("%s shoulder is lower by %.0f° — level your shoulders.", capitalize(side), math.Abs(shoulderTilt)))
	}
	if math.Abs(torsoLean) >= torsoThreshold {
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
		if p.baseline.TorsoLength > 0 && p.baseline.ShoulderWidth > 0 && torsoLength > 0 && shoulderWidth > 0 {
			baselineRatio := p.baseline.ShoulderWidth / p.baseline.TorsoLength
			change := shoulderWidth/torsoLength/baselineRatio - 1
			if change >= 0.18 {
				consider(change/0.18, "Torso is slumped — sit or stand tall and lift your chest.")
			}
			if change <= -0.18 {
				consider(-change/0.18, "Hunching forward — open your shoulders.")
			}
			if hasNeck && p.baseline.HasNeck {
				neckDelta := neckGap/torsoLength - p.baseline.NeckGap/p.baseline.TorsoLength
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
			if forwardHead >= 4 {
				consider(forwardHead/4, "Head pushed forward — bring your head back over your shoulders.")
			}
			earDelta := earTilt - p.baseline.EarTiltDeg
			if math.Abs(earDelta) >= 10 {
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
		detail = "Upright — matches your calibrated baseline."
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
	leftConf := landmarkConfidence(landmarks, 11, 15)
	rightConf := landmarkConfidence(landmarks, 12, 16)
	shoulderWidth := math.Abs(scaled[12].X - scaled[11].X)
	if shoulderWidth < 1 {
		shoulderWidth = 1
	}
	centerX := (scaled[11].X + scaled[12].X) / 2
	raisedMargin := 0.45 * shoulderWidth
	outDistance := 0.75 * shoulderWidth
	outHeightTolerance := 0.35 * shoulderWidth
	leftOut := leftConf >= 0.25 &&
		(scaled[15].X-centerX)*(scaled[11].X-centerX) > 0 &&
		math.Abs(scaled[15].X-scaled[11].X) > outDistance &&
		math.Abs(scaled[15].Y-scaled[11].Y) < outHeightTolerance
	rightOut := rightConf >= 0.25 &&
		(scaled[16].X-centerX)*(scaled[12].X-centerX) > 0 &&
		math.Abs(scaled[16].X-scaled[12].X) > outDistance &&
		math.Abs(scaled[16].Y-scaled[12].Y) < outHeightTolerance
	span := math.Abs(landmarks[12].X - landmarks[11].X)
	if span < 0.01 {
		span = 0.01
	}
	return gestureObservation{
		Valid:       true,
		LeftRaised:  leftConf >= 0.25 && scaled[15].Y < scaled[11].Y-raisedMargin,
		RightRaised: rightConf >= 0.25 && scaled[16].Y < scaled[12].Y-raisedMargin,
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
	Valid       bool
	Lying       bool
	AspectRatio float64
	HasAspect   bool
	CenterX     float64
	CenterY     float64
	Width       int
	Height      int
}

type restEvaluator struct {
	lastCenter [2]float64
	haveCenter bool
	lastMoveAt time.Time
	lyingSince time.Time
	lastSeenAt time.Time
}

// restPoseGrace bridges missed poses: a still person is often lost for a frame,
// which must not restart the inactivity timer.
const restPoseGrace = 10 * time.Second

func (r *restEvaluator) Reset() {
	r.haveCenter = false
	r.lastMoveAt = time.Time{}
	r.lyingSince = time.Time{}
	r.lastSeenAt = time.Time{}
}

func observeRest(landmarks []poseLandmark, width, height int) restObservation {
	if len(landmarks) < 33 {
		return restObservation{}
	}
	if landmarkConfidence(landmarks, 11, 12, 23, 24) < 0.25 {
		return restObservation{}
	}
	scaled := scaleLandmarks(landmarks, width, height)
	centerX := (scaled[11].X + scaled[12].X + scaled[23].X + scaled[24].X) / 4
	centerY := (scaled[11].Y + scaled[12].Y + scaled[23].Y + scaled[24].Y) / 4
	// Core-body bbox aspect catches a body lying along the camera axis where
	// the 2D torso line can still look upright. Arms are excluded so raising
	// arms does not look like lying down.
	minX, maxX := math.Inf(1), math.Inf(-1)
	minY, maxY := math.Inf(1), math.Inf(-1)
	visibleCore := 0
	for _, index := range []int{11, 12, 23, 24, 25, 26, 27, 28} {
		if landmarks[index].Visibility < 0.25 {
			continue
		}
		visibleCore++
		x, y := scaled[index].X, scaled[index].Y
		if x < minX {
			minX = x
		}
		if x > maxX {
			maxX = x
		}
		if y < minY {
			minY = y
		}
		if y > maxY {
			maxY = y
		}
	}
	aspect := 0.0
	hasAspect := false
	if visibleCore >= 4 && maxY-minY > 1e-6 {
		aspect = (maxX - minX) / (maxY - minY)
		hasAspect = true
	}
	lying := torsoIsHorizontal(scaled)
	if hasAspect && aspect > 1.0 {
		lying = true
	}
	return restObservation{
		Valid:       true,
		Lying:       lying,
		AspectRatio: round3(aspect),
		HasAspect:   hasAspect,
		CenterX:     centerX,
		CenterY:     centerY,
		Width:       width,
		Height:      height,
	}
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
	moved := math.Hypot(obs.CenterX-r.lastCenter[0], obs.CenterY-r.lastCenter[1]) > 0.015*math.Hypot(float64(width), float64(height))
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
			State:     "resting",
			Label:     "Resting (still)",
			Detail:    fmt.Sprintf("Still for %s — rest/inactivity detected.", formatDuration(stillFor)),
			UpdatedAt: timestampPtr(now),
		}
	}
	if moved {
		return insightFeature{Enabled: true, State: "active", Label: "Active", Detail: "Movement detected.", UpdatedAt: timestampPtr(now)}
	}
	return insightFeature{
		Enabled:   true,
		State:     "active",
		Label:     "Active",
		Detail:    fmt.Sprintf("Still for %s — no rest detected yet.", formatDuration(stillFor)),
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

func (a *App) handleInsightsCalibrate(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	cfg := a.configSnapshot()
	if !cfg.InsightPostureEnabled {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "enable posture insight first"})
		return
	}
	candidate, ok := a.insights.PostureBaselineCandidate()
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no valid upright pose yet — stand clearly in view and try again"})
		return
	}
	now := time.Now().UTC()
	candidate.CalibratedAt = &now
	updated, err := a.setPostureBaseline(&candidate)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	log.Printf("insights: posture baseline set shoulder=%.1f torso=%.1f head=%.1f",
		updated.PostureBaseline.ShoulderTiltDeg, updated.PostureBaseline.TorsoLeanDeg, updated.PostureBaseline.HeadTiltDeg)
	writeJSON(w, http.StatusOK, a.insights.Status())
}
