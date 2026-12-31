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
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type exerciseDefinition struct {
	Name              string  `json:"name"`
	Label             string  `json:"label"`
	Mode              string  `json:"mode"`
	JointAngle        string  `json:"jointAngle,omitempty"`
	ActiveWhenBelow   bool    `json:"activeWhenBelow,omitempty"`
	EnterPeak         float64 `json:"enterPeak,omitempty"`
	ExitPeak          float64 `json:"exitPeak,omitempty"`
	GoodPeak          float64 `json:"goodPeak,omitempty"`
	TorsoMaxDeg       float64 `json:"torsoMaxDeg,omitempty"`
	RequireHorizontal bool    `json:"requireHorizontal,omitempty"`
	HoldRule          string  `json:"holdRule,omitempty"`
	HoldMinAngle      float64 `json:"holdMinAngle,omitempty"`
	HoldMaxAngle      float64 `json:"holdMaxAngle,omitempty"`
	Instructions      string  `json:"instructions"`
	View              string  `json:"view"`
	// SuitedView is viewSideways or viewFacing when the angle is only right from there.
	SuitedView string `json:"suitedView,omitempty"`
}

const (
	exerciseModeReps    = "reps"
	exerciseModeHold    = "hold"
	repQualityGood      = "good"
	repQualityShallow   = "too_shallow"
	repQualitySloppy    = "sloppy"
	viewSideways        = "side"
	viewFacing          = "front"
	repMinDurationMs    = 600 // whole movement; jumping jacks take less than a second
	feedbackPoseLost    = "Pose lost — step back into frame"
	feedbackLowConf     = "Low confidence — improve lighting or framing"
	feedbackReady       = "Ready — pose detected"
	feedbackGoodRep     = "Good rep!"
	feedbackSloppyRep   = "Sloppy rep — keep your torso upright"
	feedbackTooFast     = "Too fast — rep not counted"
	feedbackTooShallow  = "Too shallow — use full range"
	feedbackPartial     = "Not counted — use the full range"
	feedbackHoldSteady  = "Holding — keep steady"
	feedbackPosture     = "Posture out of range — adjust position"
	feedbackAnalyzeFail = "Pose analyzer error — check stack logs"
)

var exerciseDefinitions = []exerciseDefinition{
	{
		Name: "squat", Label: "Squat", JointAngle: "knee", ActiveWhenBelow: true,
		EnterPeak: 110, ExitPeak: 160, GoodPeak: 95, TorsoMaxDeg: 60, // a high camera adds up to about 10° to a deep squat's natural lean
		Instructions: "Turn sideways to the camera: from the front it cannot see how deep you go. Hip, knee and ankle must be visible.",
		View:         "Full body, side view", SuitedView: viewSideways,
	},
	{
		Name: "lunge", Label: "Lunge", JointAngle: "knee", ActiveWhenBelow: true,
		EnterPeak: 120, ExitPeak: 165, GoodPeak: 105,
		Instructions: "Full body visible; step forward and lower until both knees bend, then return to standing.",
		View:         "Full body, side view", SuitedView: viewSideways,
	},
	{
		Name: "bicep_curl", Label: "Bicep curl", JointAngle: "elbow", ActiveWhenBelow: true,
		EnterPeak: 70, ExitPeak: 150, GoodPeak: 55, TorsoMaxDeg: 18,
		Instructions: "Shoulder, elbow and wrist visible. Sit or stand; curl the arm toward the shoulder and lower it.",
		View:         "Upper body, side view or straight from the front",
	},
	{
		Name: "shoulder_press", Label: "Shoulder press", JointAngle: "shoulder", ActiveWhenBelow: false,
		EnterPeak: 150, ExitPeak: 80, GoodPeak: 160, TorsoMaxDeg: 22,
		Instructions: "Shoulder, elbow and hip visible. Press arms overhead and lower back to shoulder level.",
		View:         "Upper body, front",
	},
	{
		Name: "lateral_raise", Label: "Lateral raise", JointAngle: "shoulder", ActiveWhenBelow: false,
		EnterPeak: 80, ExitPeak: 30, GoodPeak: 90, TorsoMaxDeg: 20,
		Instructions: "Shoulder, elbow and hip visible. Raise arms sideways to shoulder height and lower them.",
		View:         "Upper body, front", SuitedView: viewFacing,
	},
	{
		Name: "pushup", Label: "Push-up", JointAngle: "elbow", ActiveWhenBelow: true,
		EnterPeak: 100, ExitPeak: 150, GoodPeak: 85, RequireHorizontal: true,
		Instructions: "Full body in side view, roughly horizontal. Lower chest by bending elbows, then press up.",
		View:         "Full body, side view",
	},
	{
		Name: "jumping_jack", Label: "Jumping jack", JointAngle: "jumping_jack",
		EnterPeak: 130, ExitPeak: 65, GoodPeak: 145, TorsoMaxDeg: 20,
		Instructions: "Full body visible. Open arms overhead and legs apart, then return feet together and arms down.",
		View:         "Full body, front", SuitedView: viewFacing,
	},
	{
		Name: "deadlift_rdl", Label: "Deadlift / RDL", JointAngle: "hip", ActiveWhenBelow: true,
		EnterPeak: 120, ExitPeak: 165, GoodPeak: 105,
		Instructions: "Full body in side view. Hinge at the hips with a slight knee bend, then return to standing.",
		View:         "Full body, side view", SuitedView: viewSideways,
	},
	{
		Name: "row", Label: "Row (DB / barbell)", JointAngle: "elbow", ActiveWhenBelow: true,
		EnterPeak: 80, ExitPeak: 160, GoodPeak: 65,
		Instructions: "Upper body in side or 45° view. Pull elbow toward ribs and extend; selected exercise context separates it from a curl.",
		View:         "Upper body, side or 45°",
	},
	{
		Name: "triceps_extension", Label: "Triceps extension", JointAngle: "elbow", ActiveWhenBelow: true,
		EnterPeak: 75, ExitPeak: 155, GoodPeak: 60, TorsoMaxDeg: 20,
		Instructions: "Upper body visible. Arms overhead, bend elbows to lower, then extend back to straight.",
		View:         "Upper body, front or side",
	},
	{
		Name: "plank", Label: "Plank hold", Mode: exerciseModeHold, HoldRule: "plank",
		Instructions: "Full body side view, held up on forearms or hands; hold steady. Timer counts valid hold time and longest hold.",
		View:         "Full body, side view",
	},
	{
		Name: "wall_sit", Label: "Wall sit hold", Mode: exerciseModeHold, HoldRule: "knee_bent", JointAngle: "knee",
		HoldMinAngle: 80, HoldMaxAngle: 130,
		Instructions: "Side or 45° view with back against wall, thighs near parallel to floor; timer counts valid hold time.",
		View:         "Full body, side or 45°",
	},
	{
		Name: "hollow_hold", Label: "Hollow body hold", Mode: exerciseModeHold, HoldRule: "hollow",
		Instructions: "Full body side view, on your back with shoulders and legs lifted; timer counts valid hold time. Approximate posture check.",
		View:         "Full body, side view",
	},
}

func exerciseDefinitionByName(name string) (exerciseDefinition, bool) {
	for _, definition := range exerciseDefinitions {
		if definition.Name == name {
			return definition, true
		}
	}
	return exerciseDefinition{}, false
}

// viewHint says how to turn when the exercise cannot be measured from this side,
// or nothing. Seen from behind, arms and legs move like from the front.
func (def exerciseDefinition) viewHint(view bodyView) string {
	sideways := view == viewLeft || view == viewRight
	switch {
	case view == "" || def.SuitedView == "":
		return ""
	case def.SuitedView == viewSideways && !sideways:
		return "Turn sideways to the camera — the movement cannot be judged from here"
	case def.SuitedView == viewFacing && sideways:
		return "Face the camera — the movement cannot be judged from the side"
	}
	return ""
}

type poseLandmark struct {
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Z          float64 `json:"z"`
	Visibility float64 `json:"visibility"`
}

type exerciseRep struct {
	Index      int       `json:"index"`
	Time       time.Time `json:"time"`
	DurationMs int64     `json:"durationMs"`
	MinAngle   float64   `json:"minAngle"`
	MaxAngle   float64   `json:"maxAngle"`
	Confidence float64   `json:"confidence"`
	Quality    string    `json:"quality,omitempty"`
	Feedback   string    `json:"feedback,omitempty"`
	Flags      []string  `json:"flags,omitempty"`
}

type exerciseSession struct {
	ID                 string        `json:"id"`
	Exercise           string        `json:"exercise"`
	Mode               string        `json:"mode,omitempty"`
	Status             string        `json:"status"`
	StartTime          time.Time     `json:"startTime"`
	EndTime            *time.Time    `json:"endTime,omitempty"`
	DurationMs         int64         `json:"durationMs"`
	Reps               int           `json:"reps"`
	GoodReps           int           `json:"goodReps,omitempty"`
	RepList            []exerciseRep `json:"repList,omitempty"`
	HoldSeconds        float64       `json:"holdSeconds,omitempty"`
	LongestHoldSeconds float64       `json:"longestHoldSeconds,omitempty"`
	Frames             int           `json:"frames"`
	PoseFailures       int           `json:"poseFailures"`
	MinAngle           float64       `json:"minAngle,omitempty"`
	MaxAngle           float64       `json:"maxAngle,omitempty"`
	AvgConfidence      float64       `json:"avgConfidence,omitempty"`
	AvgInferenceMs     float64       `json:"avgInferenceMs,omitempty"`
	Error              string        `json:"error,omitempty"`
}

type exerciseStatus struct {
	Active             bool             `json:"active"`
	State              string           `json:"state"`
	Mode               string           `json:"mode,omitempty"`
	Session            *exerciseSession `json:"session,omitempty"`
	CurrentAngle       float64          `json:"currentAngle,omitempty"`
	MinAngle           float64          `json:"minAngle,omitempty"`
	MaxAngle           float64          `json:"maxAngle,omitempty"`
	Confidence         float64          `json:"confidence,omitempty"`
	InferenceMs        float64          `json:"inferenceMs,omitempty"`
	Frames             int              `json:"frames"`
	PoseFailures       int              `json:"poseFailures"`
	CurrentHoldSeconds float64          `json:"currentHoldSeconds,omitempty"`
	TotalHoldSeconds   float64          `json:"totalHoldSeconds,omitempty"`
	LongestHoldSeconds float64          `json:"longestHoldSeconds,omitempty"`
	ImageWidth         int              `json:"imageWidth,omitempty"`
	ImageHeight        int              `json:"imageHeight,omitempty"`
	Landmarks          []poseLandmark   `json:"landmarks,omitempty"`
	PoseModel          string           `json:"poseModel,omitempty"`
	Error              string           `json:"error,omitempty"`
	Feedback           string           `json:"feedback,omitempty"`
	ViewHint           string           `json:"viewHint,omitempty"`
}

type activeExercise struct {
	session       exerciseSession
	cancel        context.CancelFunc
	done          chan struct{}
	state         string
	current       float64
	minAngle      float64
	maxAngle      float64
	confidence    float64
	inference     float64
	landmarks     []poseLandmark
	imageW        int
	imageH        int
	errText       string
	feedback      string
	viewHint      string
	confidenceSum float64
	confidenceN   int
	inferenceSum  float64
	inferenceN    int
	holdActive    bool
	currentHoldMs int64
	lastHoldAt    time.Time
	totalHoldMs   int64
	longestHoldMs int64
}

// holdGrace tolerates brief tracking glitches without ending a hold.
const holdGrace = time.Second

// breakHold ends the current hold unless it was valid within holdGrace. The gap
// itself is counted only if the hold resumes in time.
func (a *activeExercise) breakHold(now time.Time) {
	if a.holdActive && now.Sub(a.lastHoldAt) <= holdGrace {
		return
	}
	a.holdActive = false
	a.currentHoldMs = 0
	a.lastHoldAt = time.Time{}
}

type exerciseManager struct {
	cfg         Config
	pose        *poseGateway
	dir         string
	fps         int
	maxDuration time.Duration

	mu         sync.Mutex
	active     *activeExercise
	sessions   []exerciseSession
	lastStatus exerciseStatus
}

func newExerciseManager(cfg Config, pose *poseGateway) *exerciseManager {
	fps := clampPoseFPS(cfg.ExerciseFPS, 8)
	maxSeconds := cfg.ExerciseMaxSeconds
	if maxSeconds <= 0 {
		maxSeconds = 600
	}
	manager := &exerciseManager{
		cfg:         cfg,
		pose:        pose,
		dir:         filepath.Join(cfg.EventDataDir, "exercises"),
		fps:         fps,
		maxDuration: time.Duration(maxSeconds) * time.Second,
	}
	if cfg.EventDataDir != "" {
		manager.loadSessions()
	}
	return manager
}

func (m *exerciseManager) sessionsPath(id string) string {
	return filepath.Join(m.dir, id+".json")
}

func (m *exerciseManager) loadSessions() {
	entries, err := os.ReadDir(m.dir)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("exercise: load sessions failed: %s", err.Error())
		}
		return
	}
	var sessions []exerciseSession
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		data, err := os.ReadFile(filepath.Join(m.dir, entry.Name()))
		if err != nil {
			continue
		}
		var session exerciseSession
		if err := json.Unmarshal(data, &session); err != nil || session.ID == "" {
			continue
		}
		if session.Mode == "" {
			session.Mode = exerciseModeReps
		}
		sessions = append(sessions, session)
	}
	sort.Slice(sessions, func(i, j int) bool {
		return sessions[i].StartTime.After(sessions[j].StartTime)
	})
	m.mu.Lock()
	m.sessions = sessions
	m.mu.Unlock()
	m.CleanupSessions()
}

func (m *exerciseManager) saveSession(session exerciseSession) {
	if m.cfg.EventDataDir == "" {
		return
	}
	if err := os.MkdirAll(m.dir, 0o700); err != nil {
		log.Printf("exercise: create store dir failed: %s", err.Error())
		return
	}
	data, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return
	}
	if err := writeFileAtomic(m.sessionsPath(session.ID), append(data, '\n')); err != nil {
		log.Printf("exercise: save session %s failed: %s", session.ID, err.Error())
	}
}

func (m *exerciseManager) Start(exercise string) (exerciseStatus, error) {
	exercise = strings.ToLower(strings.TrimSpace(strings.ReplaceAll(exercise, "-", "_")))
	if exercise == "" {
		exercise = "squat"
	}
	if _, ok := exerciseDefinitionByName(exercise); !ok {
		return exerciseStatus{}, errors.New("unknown exercise type")
	}
	m.mu.Lock()
	if m.active != nil {
		status := m.statusLocked()
		m.mu.Unlock()
		return status, errors.New("an exercise session is already active")
	}
	definition, _ := exerciseDefinitionByName(exercise)
	mode := definition.Mode
	if mode == "" {
		mode = exerciseModeReps
	}
	now := time.Now().UTC()
	session := exerciseSession{
		ID:        fmt.Sprintf("%d", now.UnixNano()),
		Exercise:  exercise,
		Mode:      mode,
		Status:    "active",
		StartTime: now,
	}
	ctx, cancel := context.WithCancel(context.Background())
	active := &activeExercise{
		session:  session,
		cancel:   cancel,
		done:     make(chan struct{}),
		state:    "starting",
		feedback: feedbackReady,
	}
	m.active = active
	m.lastStatus = exerciseStatus{}
	samples, unsubscribe := m.pose.subscribe(poseDemand{ActiveFPS: float64(m.fps), QuietFPS: float64(m.fps), Always: true})
	m.mu.Unlock()

	log.Printf("exercise: session %s started exercise=%s fps=%d", session.ID, exercise, m.fps)
	go func() {
		defer close(active.done)
		defer unsubscribe()
		m.run(ctx, active, samples)
	}()
	return m.Status(), nil
}

func (m *exerciseManager) Stop() exerciseStatus {
	m.mu.Lock()
	active := m.active
	if active == nil {
		status := m.lastStatus
		m.mu.Unlock()
		return status
	}
	active.cancel()
	done := active.done
	m.mu.Unlock()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		log.Printf("exercise: session stop timed out")
	}
	return m.Status()
}

func (m *exerciseManager) Status() exerciseStatus {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.statusLocked()
}

func (m *exerciseManager) statusLocked() exerciseStatus {
	if m.active == nil {
		status := m.lastStatus
		status.Active = false
		if status.Session != nil {
			copySession := *status.Session
			status.Session = &copySession
		}
		return status
	}
	active := m.active
	sessionCopy := active.session
	mode := active.session.Mode
	if mode == "" {
		mode = exerciseModeReps
	}
	return exerciseStatus{
		Active:             true,
		State:              active.state,
		Mode:               mode,
		Session:            &sessionCopy,
		CurrentAngle:       active.current,
		MinAngle:           active.minAngle,
		MaxAngle:           active.maxAngle,
		Confidence:         active.confidence,
		InferenceMs:        active.inference,
		Frames:             active.session.Frames,
		PoseFailures:       active.session.PoseFailures,
		CurrentHoldSeconds: round1(float64(active.currentHoldMs) / 1000),
		TotalHoldSeconds:   round1(float64(active.totalHoldMs) / 1000),
		LongestHoldSeconds: round1(float64(active.longestHoldMs) / 1000),
		ImageWidth:         active.imageW,
		ImageHeight:        active.imageH,
		Landmarks:          append([]poseLandmark(nil), active.landmarks...),
		PoseModel:          "mediapipe-pose-landmarker-lite",
		Error:              active.errText,
		Feedback:           active.feedback,
		ViewHint:           active.viewHint,
	}
}

func (m *exerciseManager) Sessions() []exerciseSession {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]exerciseSession, len(m.sessions))
	copy(result, m.sessions)
	return result
}

// maxExerciseSessions bounds the history. A session is one start and stop, often one set.
const maxExerciseSessions = 1000

// CleanupSessions removes workouts older than their own retention, which does not
// depend on that of events: progress shows only over weeks.
func (m *exerciseManager) CleanupSessions() {
	m.mu.Lock()
	var cutoff time.Time
	if m.cfg.ExerciseRetentionDays > 0 {
		cutoff = time.Now().UTC().AddDate(0, 0, -m.cfg.ExerciseRetentionDays)
	}
	var kept []exerciseSession
	var removeIDs []string
	for _, session := range m.sessions { // newest first
		if session.StartTime.Before(cutoff) || len(kept) >= maxExerciseSessions {
			removeIDs = append(removeIDs, session.ID)
			continue
		}
		kept = append(kept, session)
	}
	m.sessions = kept
	m.mu.Unlock()
	for _, id := range removeIDs {
		if m.cfg.EventDataDir != "" {
			_ = os.Remove(m.sessionsPath(id))
		}
	}
	if len(removeIDs) > 0 {
		log.Printf("exercise: cleanup removed %d session(s)", len(removeIDs))
	}
}

func (m *exerciseManager) DeleteSession(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	found := false
	kept := m.sessions[:0]
	for _, session := range m.sessions {
		if session.ID == id {
			found = true
			continue
		}
		kept = append(kept, session)
	}
	m.sessions = kept
	if found && m.cfg.EventDataDir != "" {
		if err := os.Remove(m.sessionsPath(id)); err != nil && !os.IsNotExist(err) {
			log.Printf("exercise: delete session %s failed: %s", id, err.Error())
		}
	}
	return found
}

func (m *exerciseManager) run(ctx context.Context, active *activeExercise, samples <-chan poseSample) {
	interval := time.Second / time.Duration(m.fps)
	timeoutTicker := time.NewTicker(time.Second)
	defer timeoutTicker.Stop()
	started := active.session.StartTime
	exercise := active.session.Exercise
	definition, _ := exerciseDefinitionByName(exercise)
	tracker := newRepTracker(definition)
	var side trackedSide
	var view viewTracker
	for {
		select {
		case <-ctx.Done():
			m.finish(active, "completed", "")
			return
		case sample, ok := <-samples:
			if !ok {
				m.finish(active, "error", "camera stream unavailable")
				return
			}
			if sample.Err != nil {
				if errors.Is(sample.Err, errCameraFramesUnavailable) {
					m.finish(active, "error", "camera frames unavailable")
					return
				}
				if ctx.Err() != nil {
					m.finish(active, "completed", "")
					return
				}
				m.mu.Lock()
				active.session.PoseFailures++
				active.errText = redactSecrets(sample.Err.Error())
				active.state = "error"
				active.feedback = feedbackAnalyzeFail
				active.landmarks = nil
				active.breakHold(sample.Time)
				m.mu.Unlock()
				continue
			}
			result := sample.Response
			m.mu.Lock()
			active.session.Frames++
			active.inference = result.InferenceMs
			active.inferenceSum += result.InferenceMs
			active.inferenceN++
			active.imageW = result.ImageWidth
			active.imageH = result.ImageHeight
			active.errText = ""
			m.mu.Unlock()
			if !result.PoseDetected || len(result.Landmarks) < 33 {
				m.mu.Lock()
				active.session.PoseFailures++
				active.state = "no_pose"
				active.feedback = feedbackPoseLost
				active.landmarks = nil
				active.breakHold(sample.Time)
				m.mu.Unlock()
				continue
			}
			// Bending over changes how wide the shoulders look, so not during a repetition.
			if tracker.state == "ready" {
				view.update(measureBody(result.Landmarks, result.ImageWidth, result.ImageHeight), sample.Time)
				m.mu.Lock()
				active.viewHint = definition.viewHint(view.current)
				m.mu.Unlock()
			}
			if definition.Mode == exerciseModeHold {
				valid, angle, confidence, ok := evaluateHold(definition, result.Landmarks, result.ImageWidth, result.ImageHeight)
				m.mu.Lock()
				active.landmarks = result.Landmarks
				active.confidence = confidence
				if confidence >= 0.35 {
					active.confidenceSum += confidence
					active.confidenceN++
				}
				if !ok || confidence < 0.35 {
					active.state = "low_confidence"
					active.feedback = feedbackLowConf
					active.breakHold(sample.Time)
					m.mu.Unlock()
					continue
				}
				active.current = angle
				if active.minAngle == 0 || angle < active.minAngle {
					active.minAngle = angle
				}
				if angle > active.maxAngle {
					active.maxAngle = angle
				}
				if valid {
					nowSample := sample.Time
					if nowSample.IsZero() {
						nowSample = time.Now()
					}
					if active.holdActive {
						delta := nowSample.Sub(active.lastHoldAt).Milliseconds()
						if delta < 0 || delta > 2000 {
							delta = interval.Milliseconds()
						}
						active.currentHoldMs += delta
						active.totalHoldMs += delta
					} else {
						active.holdActive = true
						active.currentHoldMs = 0
					}
					active.lastHoldAt = nowSample
					if active.currentHoldMs > active.longestHoldMs {
						active.longestHoldMs = active.currentHoldMs
					}
					active.state = "holding"
					active.feedback = feedbackHoldSteady
				} else {
					active.breakHold(sample.Time)
					active.state = "posture"
					active.feedback = feedbackPosture
				}
				m.mu.Unlock()
				continue
			}
			scaled := scaleLandmarks(result.Landmarks, result.ImageWidth, result.ImageHeight)
			if definition.RequireHorizontal && !torsoIsHorizontal(scaled) {
				m.mu.Lock()
				active.state = "posture"
				active.feedback = feedbackPosture
				active.landmarks = result.Landmarks
				m.mu.Unlock()
				continue
			}
			angle, confidence, extra, ok := evaluateExercise(definition, result.Landmarks, result.ImageWidth, result.ImageHeight, &side)
			if !ok || confidence < 0.35 {
				m.mu.Lock()
				active.state = "low_confidence"
				active.feedback = feedbackLowConf
				active.landmarks = result.Landmarks
				active.confidence = confidence
				m.mu.Unlock()
				continue
			}
			// Use capture time: inference latency must not distort rep durations.
			now := sample.Time.UTC()
			torsoDeg, torsoValid := 0.0, false
			if definition.TorsoMaxDeg > 0 {
				torsoDeg, torsoValid = torsoFormTilt(result.Landmarks, result.ImageWidth, result.ImageHeight)
			}
			update := tracker.update(angle, extra, confidence, torsoDeg, torsoValid, now)

			m.mu.Lock()
			active.landmarks = result.Landmarks
			active.current = update.Angle
			active.confidence = confidence
			active.confidenceSum += confidence
			active.confidenceN++
			if active.minAngle == 0 || update.Angle < active.minAngle {
				active.minAngle = update.Angle
			}
			if update.Angle > active.maxAngle {
				active.maxAngle = update.Angle
			}
			completedRep := false
			var rep exerciseRep
			if update.Completed {
				active.session.Reps++
				rep = update.Rep
				rep.Index = active.session.Reps
				active.session.RepList = append(active.session.RepList, rep)
				if rep.Quality == repQualityGood {
					active.session.GoodReps++
				}
				completedRep = true
			}
			if update.Feedback != "" {
				active.feedback = update.Feedback
			} else if active.state == "no_pose" || active.state == "low_confidence" || active.state == "posture" || active.state == "error" {
				active.feedback = feedbackReady
			}
			active.state = update.State
			sessionSnapshot := active.session
			m.mu.Unlock()

			if completedRep {
				log.Printf("exercise: session %s rep=%d exercise=%s quality=%s minAngle=%.1f maxAngle=%.1f durationMs=%d confidence=%.2f",
					sessionSnapshot.ID, rep.Index, exercise, rep.Quality, rep.MinAngle, rep.MaxAngle, rep.DurationMs, rep.Confidence)
			}
			if update.Rejected {
				log.Printf("exercise: session %s rep rejected exercise=%s reason=too_fast durationMs=%d", sessionSnapshot.ID, exercise, update.DurationMs)
			}
		case <-timeoutTicker.C:
			if time.Since(started) >= m.maxDuration {
				m.finish(active, "completed", "session time limit reached")
				return
			}
		}
	}
}

func (m *exerciseManager) finish(active *activeExercise, status, errText string) {
	now := time.Now().UTC()
	m.mu.Lock()
	session := active.session
	session.Status = status
	if errText != "" && session.Error == "" {
		session.Error = errText
	}
	session.EndTime = &now
	session.DurationMs = now.Sub(session.StartTime).Milliseconds()
	session.MinAngle = round1(active.minAngle)
	session.MaxAngle = round1(active.maxAngle)
	active.state = "stopped"
	m.active = nil
	if session.Mode == "" {
		session.Mode = exerciseModeReps
	}
	if session.Mode == exerciseModeHold {
		session.HoldSeconds = round1(float64(active.totalHoldMs) / 1000)
		session.LongestHoldSeconds = round1(float64(active.longestHoldMs) / 1000)
	}
	if active.confidenceN > 0 {
		session.AvgConfidence = round3(active.confidenceSum / float64(active.confidenceN))
	}
	if active.inferenceN > 0 {
		session.AvgInferenceMs = round1(active.inferenceSum / float64(active.inferenceN))
	}
	if session.RepList == nil {
		session.RepList = []exerciseRep{}
	}
	m.lastStatus = exerciseStatus{
		Active:             false,
		State:              "stopped",
		Mode:               session.Mode,
		Session:            &session,
		CurrentAngle:       active.current,
		MinAngle:           session.MinAngle,
		MaxAngle:           session.MaxAngle,
		Confidence:         active.confidence,
		InferenceMs:        active.inference,
		Frames:             session.Frames,
		PoseFailures:       session.PoseFailures,
		CurrentHoldSeconds: 0,
		TotalHoldSeconds:   session.HoldSeconds,
		LongestHoldSeconds: session.LongestHoldSeconds,
		ImageWidth:         active.imageW,
		ImageHeight:        active.imageH,
		PoseModel:          "mediapipe-pose-landmarker-lite",
		Error:              session.Error,
		Feedback:           active.feedback,
	}
	m.sessions = append([]exerciseSession{session}, m.sessions...)
	m.mu.Unlock()
	m.saveSession(session)
	m.CleanupSessions()
	log.Printf("exercise: session %s %s exercise=%s reps=%d goodReps=%d durationMs=%d frames=%d failures=%d",
		session.ID, session.Status, session.Exercise, session.Reps, session.GoodReps, session.DurationMs, session.Frames, session.PoseFailures)
}

type poseResponse struct {
	Model        string         `json:"model"`
	InferenceMs  float64        `json:"inferenceMs"`
	ImageWidth   int            `json:"imageWidth"`
	ImageHeight  int            `json:"imageHeight"`
	PoseDetected bool           `json:"poseDetected"`
	Landmarks    []poseLandmark `json:"landmarks"`
	ROI          []float64      `json:"roi,omitempty"`
	Cropped      bool           `json:"cropped,omitempty"`
}

func (def exerciseDefinition) isPeak(angle, extra float64) bool {
	if def.JointAngle == "jumping_jack" {
		return angle >= def.EnterPeak && extra >= 1.35
	}
	if def.ActiveWhenBelow {
		return angle <= def.EnterPeak
	}
	return angle >= def.EnterPeak
}

func (def exerciseDefinition) isRest(angle, extra float64) bool {
	if def.JointAngle == "jumping_jack" {
		return angle <= def.ExitPeak && extra <= 1.05
	}
	if def.ActiveWhenBelow {
		return angle >= def.ExitPeak
	}
	return angle <= def.ExitPeak
}

// isGoodPeak reports whether the rep reached the fuller range of motion defined
// by GoodPeak: deeper flexion for ActiveWhenBelow lifts, or a larger angle for
// overhead/extension movements. Definitions without GoodPeak accept any counted rep.
func (def exerciseDefinition) isGoodPeak(minAngle, maxAngle float64) bool {
	if def.GoodPeak <= 0 {
		return true
	}
	if def.ActiveWhenBelow {
		return minAngle <= def.GoodPeak
	}
	return maxAngle >= def.GoodPeak
}

// medianAngleFilter suppresses single-frame pose-landmark glitches while keeping
// the real movement trend. It needs three samples before rep transitions are
// trusted. A median of three already rejects one outlier of any size, and two
// consecutive new values are accepted, so fast movements are followed.
type medianAngleFilter struct {
	samples [3]float64
	count   int
}

func (f *medianAngleFilter) add(angle float64) float64 {
	if f.count < len(f.samples) {
		f.samples[f.count] = angle
		f.count++
	} else {
		f.samples[0] = f.samples[1]
		f.samples[1] = f.samples[2]
		f.samples[2] = angle
	}
	switch f.count {
	case 1:
		return f.samples[0]
	case 2:
		return (f.samples[0] + f.samples[1]) / 2
	default:
		return medianOfThree(f.samples[0], f.samples[1], f.samples[2])
	}
}

func (f *medianAngleFilter) ready() bool {
	return f.count >= len(f.samples)
}

func medianOfThree(a, b, c float64) float64 {
	if a > b {
		a, b = b, a
	}
	if b > c {
		b, c = c, b
	}
	if a > b {
		a, b = b, a
	}
	return b
}

// repTrackerMaxGap restarts smoothing after tracking was lost, so angles from
// before and after the gap are never blended or counted as one rep.
const repTrackerMaxGap = 1500 * time.Millisecond

// repTracker owns the rep state machine so smoothing, minimum rep duration and
// form-quality judgment can be tested without the camera or pose HTTP sidecar.
type repTracker struct {
	def            exerciseDefinition
	state          string
	peakStreak     int
	readyStreak    int
	repStart       time.Time
	restAt         time.Time // last seen in the start position
	returnedAt     time.Time // first seen back in it
	reach          float64   // furthest since then, 1 being the peak
	repMin         float64
	repMax         float64
	angles         medianAngleFilter
	spread         medianAngleFilter
	torsoBadStreak int
	repTorsoFlag   bool
	lastSampleAt   time.Time
}

// partialReach is how far a movement must go before it is worth saying that it was
// not counted. Shifting weight between repetitions stays below it.
const partialReach = 0.6

// progress is 0 at the start position and 1 at the peak.
func (def exerciseDefinition) progress(angle float64) float64 {
	return (angle - def.ExitPeak) / (def.EnterPeak - def.ExitPeak)
}

type repUpdate struct {
	State      string
	Angle      float64
	Completed  bool
	Rejected   bool
	DurationMs int64
	Rep        exerciseRep
	Feedback   string
}

func newRepTracker(def exerciseDefinition) *repTracker {
	return &repTracker{def: def, state: "ready"}
}

func (t *repTracker) update(rawAngle, rawExtra, confidence, torsoDeg float64, torsoValid bool, now time.Time) repUpdate {
	if !t.lastSampleAt.IsZero() && now.Sub(t.lastSampleAt) > repTrackerMaxGap {
		*t = *newRepTracker(t.def)
	}
	t.lastSampleAt = now
	angle := t.angles.add(rawAngle)
	extra := rawExtra
	if t.def.JointAngle == "jumping_jack" {
		extra = t.spread.add(rawExtra)
	}
	update := repUpdate{State: t.state, Angle: round1(angle)}
	if !t.angles.ready() || (t.def.JointAngle == "jumping_jack" && !t.spread.ready()) {
		return update
	}
	if t.def.TorsoMaxDeg > 0 && torsoValid {
		if torsoDeg > t.def.TorsoMaxDeg {
			t.torsoBadStreak++
			if t.torsoBadStreak >= 4 {
				t.repTorsoFlag = true
			}
		} else {
			t.torsoBadStreak = 0
		}
	} else {
		t.torsoBadStreak = 0
	}
	if t.state == "ready" {
		if t.def.isPeak(angle, extra) {
			if t.peakStreak == 0 {
				t.repStart = t.restAt
				if t.repStart.IsZero() {
					t.repStart = now // the session began in the middle of a movement
				}
				t.repMin = angle
				t.repMax = angle
				t.repTorsoFlag = false
				t.torsoBadStreak = 0
			} else {
				if angle < t.repMin {
					t.repMin = angle
				}
				if angle > t.repMax {
					t.repMax = angle
				}
			}
			t.peakStreak++
			if t.peakStreak >= 2 {
				t.state = "peak"
				t.peakStreak = 0
				t.readyStreak = 0
				update.State = "peak"
				update.Feedback = "Now return to start"
			}
			return update
		}
		t.peakStreak = 0
		if !t.def.isRest(angle, extra) {
			t.reach = max(t.reach, t.def.progress(angle))
			return update
		}
		if t.reach >= partialReach {
			update.Feedback = feedbackPartial
		}
		t.restAt, t.reach = now, 0
		return update
	}
	if angle < t.repMin {
		t.repMin = angle
	}
	if angle > t.repMax {
		t.repMax = angle
	}
	if !t.def.isRest(angle, extra) {
		t.readyStreak = 0
		return update
	}
	if t.readyStreak == 0 {
		t.returnedAt = now
	}
	t.readyStreak++
	if t.readyStreak < 2 {
		return update
	}
	durationMs := t.returnedAt.Sub(t.repStart).Milliseconds()
	t.restAt, t.reach = now, 0
	t.state = "ready"
	t.peakStreak = 0
	t.readyStreak = 0
	update.State = "ready"
	update.DurationMs = durationMs
	if durationMs < repMinDurationMs {
		update.Rejected = true
		update.Feedback = feedbackTooFast
		t.repTorsoFlag = false
		t.torsoBadStreak = 0
		return update
	}
	quality := repQualityGood
	feedback := feedbackGoodRep
	var flags []string
	if t.repTorsoFlag {
		flags = append(flags, "torso")
	}
	if !t.def.isGoodPeak(t.repMin, t.repMax) {
		quality = repQualityShallow
		feedback = feedbackTooShallow
	} else if t.repTorsoFlag {
		quality = repQualitySloppy
		feedback = feedbackSloppyRep
	}
	update.Completed = true
	update.Feedback = feedback
	update.Rep = exerciseRep{
		Time:       now,
		DurationMs: durationMs,
		MinAngle:   round1(t.repMin),
		MaxAngle:   round1(t.repMax),
		Confidence: round3(confidence),
		Quality:    quality,
		Feedback:   feedback,
		Flags:      flags,
	}
	t.repTorsoFlag = false
	t.torsoBadStreak = 0
	return update
}

func torsoFormTilt(landmarks []poseLandmark, width, height int) (float64, bool) {
	if len(landmarks) < 33 || landmarkConfidence(landmarks, 11, 12, 23, 24) < 0.25 {
		return 0, false
	}
	scaled := scaleLandmarks(landmarks, width, height)
	shoulderX := (scaled[11].X + scaled[12].X) / 2
	shoulderY := (scaled[11].Y + scaled[12].Y) / 2
	hipX := (scaled[23].X + scaled[24].X) / 2
	hipY := (scaled[23].Y + scaled[24].Y) / 2
	dx := shoulderX - hipX
	dy := shoulderY - hipY
	if math.Hypot(dx, dy) < 1e-6 {
		return 0, false
	}
	return round1(math.Atan2(math.Abs(dx), math.Abs(dy)) * 180 / math.Pi), true
}

func scaleLandmarks(landmarks []poseLandmark, width, height int) []poseLandmark {
	if width <= 0 || height <= 0 {
		return landmarks
	}
	scaled := make([]poseLandmark, len(landmarks))
	for i, lm := range landmarks {
		lm.X *= float64(width)
		lm.Y *= float64(height)
		scaled[i] = lm
	}
	return scaled
}

func evaluateHold(def exerciseDefinition, landmarks []poseLandmark, width, height int) (bool, float64, float64, bool) {
	scaled := scaleLandmarks(landmarks, width, height)
	switch def.HoldRule {
	case "plank", "hollow":
		// One side seen from shoulder to ankle is enough.
		side, confidence := 0, 0.0
		for i := range 2 {
			if seen := min(landmarks[11+i].Visibility, landmarks[23+i].Visibility, landmarks[25+i].Visibility, landmarks[27+i].Visibility); seen > confidence {
				side, confidence = i, seen
			}
		}
		if confidence < 0.35 || !torsoIsHorizontal(scaled) {
			return false, 0, confidence, true
		}
		if def.HoldRule == "plank" {
			return heldUpOnArms(scaled, side), 0, confidence, true
		}
		return liftedAtBothEnds(scaled, side), 0, confidence, true
	case "knee_bent":
		angle, confidence, ok := computeExerciseAngle(def, scaled, &trackedSide{})
		if !ok {
			return false, 0, 0, false
		}
		upright := torsoIsUpright(scaled)
		valid := upright && angle >= def.HoldMinAngle && angle <= def.HoldMaxAngle
		return valid, angle, confidence, true
	default:
		return false, 0, 0, false
	}
}

// heldUpOnArms tells a plank from lying flat: shoulder and hip are well above the
// supporting elbow or hand. side is 0 for left and 1 for right.
func heldUpOnArms(landmarks []poseLandmark, side int) bool {
	shoulder, hip := landmarks[11+side], landmarks[23+side]
	torso := math.Hypot(shoulder.X-hip.X, shoulder.Y-hip.Y)
	for _, support := range []poseLandmark{landmarks[13+side], landmarks[15+side]} {
		if support.Visibility >= 0.35 && support.Y-shoulder.Y > 0.3*torso && support.Y-hip.Y > 0.2*torso {
			return true
		}
	}
	return false
}

// liftedAtBothEnds tells a hollow hold from lying flat: the hip hangs below the
// line from shoulder to ankle. A tilted camera tilts the line along. Shoulders
// carried by the elbows are only propped up.
func liftedAtBothEnds(landmarks []poseLandmark, side int) bool {
	shoulder, hip, ankle := landmarks[11+side], landmarks[23+side], landmarks[27+side]
	length := ankle.X - shoulder.X
	torso := math.Hypot(shoulder.X-hip.X, shoulder.Y-hip.Y)
	elbow := landmarks[13+side]
	if math.Abs(length) < 1e-6 || elbow.Visibility >= 0.35 && elbow.Y-shoulder.Y > 0.3*torso {
		return false
	}
	lineY := shoulder.Y + (ankle.Y-shoulder.Y)*(hip.X-shoulder.X)/length
	return hip.Y-lineY > 0.1*torso
}

func landmarkConfidence(landmarks []poseLandmark, indices ...int) float64 {
	if len(indices) == 0 {
		return 0
	}
	sum := 0.0
	for _, index := range indices {
		if index < 0 || index >= len(landmarks) {
			return 0
		}
		sum += landmarks[index].Visibility
	}
	return sum / float64(len(indices))
}

func torsoIsUpright(landmarks []poseLandmark) bool {
	shoulderX := (landmarks[11].X + landmarks[12].X) / 2
	shoulderY := (landmarks[11].Y + landmarks[12].Y) / 2
	hipX := (landmarks[23].X + landmarks[24].X) / 2
	hipY := (landmarks[23].Y + landmarks[24].Y) / 2
	conf := landmarkConfidence(landmarks, 11, 12, 23, 24)
	if conf < 0.35 {
		return false
	}
	dx := math.Abs(shoulderX - hipX)
	dy := math.Abs(shoulderY - hipY)
	if dx < 1e-6 && dy < 1e-6 {
		return false
	}
	angle := math.Atan2(dy, dx) * 180 / math.Pi
	return angle >= 60
}

func evaluateExercise(def exerciseDefinition, landmarks []poseLandmark, width, height int, kept *trackedSide) (float64, float64, float64, bool) {
	scaled := scaleLandmarks(landmarks, width, height)
	angle, confidence, ok := computeExerciseAngle(def, scaled, kept)
	if !ok {
		return 0, 0, 0, false
	}
	if def.JointAngle != "jumping_jack" {
		return angle, confidence, 0, true
	}
	shoulderWidth := math.Abs(scaled[11].X - scaled[12].X)
	ankleSpread := math.Abs(scaled[27].X - scaled[28].X)
	ratio := ankleSpread / math.Max(shoulderWidth, 0.05)
	return angle, confidence, ratio, true
}

// trackedSide is the body side being measured. In a lunge the two knees differ by
// 100°, so changing sides between frames would look like a repetition.
type trackedSide struct {
	index  int
	chosen bool
}

// sideSwitchMargin is how much better visible the other side must be.
const sideSwitchMargin = 0.2

// computeExerciseAngle returns the joint angle and its confidence, which is that
// of the least visible joint: the model also guesses joints it cannot see.
func computeExerciseAngle(def exerciseDefinition, landmarks []poseLandmark, kept *trackedSide) (float64, float64, bool) {
	type side struct {
		a, b, c int
	}
	var sides []side
	switch def.JointAngle {
	case "elbow":
		sides = []side{{11, 13, 15}, {12, 14, 16}}
	case "shoulder":
		sides = []side{{13, 11, 23}, {14, 12, 24}}
	case "hip":
		sides = []side{{11, 23, 25}, {12, 24, 26}}
	default: // knee and jumping_jack uses knee sides
		sides = []side{{23, 25, 27}, {24, 26, 28}}
	}
	if def.JointAngle == "jumping_jack" {
		// Arm angle at shoulders plus leg spread ratio.
		var armAngles []float64
		var armConf float64
		for _, s := range [][3]int{{13, 11, 23}, {14, 12, 24}} {
			a, b, c := landmarks[s[0]], landmarks[s[1]], landmarks[s[2]]
			conf := min(a.Visibility, b.Visibility, c.Visibility)
			if conf < 0.35 {
				continue
			}
			angle := angleAt(b, a, c)
			if math.IsNaN(angle) {
				continue
			}
			armAngles = append(armAngles, angle)
			armConf += conf
		}
		if len(armAngles) == 0 {
			return 0, 0, false
		}
		armAngle := 0.0
		for _, value := range armAngles {
			armAngle += value
		}
		armAngle /= float64(len(armAngles))
		legConf := min(landmarks[23].Visibility, landmarks[24].Visibility, landmarks[27].Visibility, landmarks[28].Visibility)
		conf := min(armConf/float64(len(armAngles)), legConf)
		return round1(armAngle), round3(conf), true
	}
	var bestAngle, bestConf float64
	best := -1
	for index, s := range sides {
		a, b, c := landmarks[s.a], landmarks[s.b], landmarks[s.c]
		conf := min(a.Visibility, b.Visibility, c.Visibility)
		if conf < 0.25 {
			continue
		}
		angle := angleAt(b, a, c)
		if math.IsNaN(angle) {
			continue
		}
		// The side measured so far comes first unless the other is clearly better.
		preference := func(side int, confidence float64) float64 {
			if kept.chosen && kept.index == side && confidence >= 0.35 {
				return confidence + sideSwitchMargin
			}
			return confidence
		}
		if best < 0 || preference(index, conf) > preference(best, bestConf) {
			best, bestAngle, bestConf = index, angle, conf
		}
	}
	if best < 0 {
		return 0, 0, false
	}
	*kept = trackedSide{index: best, chosen: true}
	return round1(bestAngle), round3(bestConf), true
}

func torsoIsHorizontal(landmarks []poseLandmark) bool {
	shoulderX := (landmarks[11].X + landmarks[12].X) / 2
	shoulderY := (landmarks[11].Y + landmarks[12].Y) / 2
	hipX := (landmarks[23].X + landmarks[24].X) / 2
	hipY := (landmarks[23].Y + landmarks[24].Y) / 2
	conf := (landmarks[11].Visibility + landmarks[12].Visibility + landmarks[23].Visibility + landmarks[24].Visibility) / 4
	if conf < 0.35 {
		return false
	}
	dx := math.Abs(shoulderX - hipX)
	dy := math.Abs(shoulderY - hipY)
	if dx < 1e-6 && dy < 1e-6 {
		return false
	}
	angle := math.Atan2(dy, dx) * 180 / math.Pi
	return angle <= 35
}

func angleAt(middle, a, c poseLandmark) float64 {
	v1x, v1y := a.X-middle.X, a.Y-middle.Y
	v2x, v2y := c.X-middle.X, c.Y-middle.Y
	dot := v1x*v2x + v1y*v2y
	mag1 := math.Hypot(v1x, v1y)
	mag2 := math.Hypot(v2x, v2y)
	if mag1 < 1e-6 || mag2 < 1e-6 {
		return math.NaN()
	}
	cosine := dot / (mag1 * mag2)
	if cosine > 1 {
		cosine = 1
	}
	if cosine < -1 {
		cosine = -1
	}
	return math.Acos(cosine) * 180 / math.Pi
}

func round1(value float64) float64 {
	return math.Round(value*10) / 10
}

func round3(value float64) float64 {
	return math.Round(value*1000) / 1000
}

func (a *App) handleExerciseTypes(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	definitions := make([]exerciseDefinition, len(exerciseDefinitions))
	for i, definition := range exerciseDefinitions {
		if definition.Mode == "" {
			definition.Mode = exerciseModeReps
		}
		definitions[i] = definition
	}
	writeJSON(w, http.StatusOK, map[string]any{"exercises": definitions})
}

func (a *App) handleExerciseStart(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	var request struct {
		Exercise string `json:"exercise"`
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 4<<10))
	if err == nil && len(bytes.TrimSpace(body)) > 0 {
		if err := json.Unmarshal(body, &request); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid JSON body"})
			return
		}
	}
	status, err := a.exercise.Start(request.Exercise)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, status)
}

func (a *App) handleExerciseStop(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, a.exercise.Stop())
}

func (a *App) handleExerciseStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.exercise.Status())
}

func (a *App) handleExerciseSessions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"sessions": a.exercise.Sessions()})
}

func (a *App) handleExerciseSessionDelete(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	id := r.URL.Query().Get("id")
	if id == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "missing session id"})
		return
	}
	deleted := a.exercise.DeleteSession(id)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": deleted, "id": id})
}
