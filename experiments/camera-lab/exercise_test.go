package main

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestComputeExerciseAngle(t *testing.T) {
	landmarks := make([]poseLandmark, 33)
	for i := range landmarks {
		landmarks[i] = poseLandmark{Visibility: 0}
	}
	// Left side only: hip (23), knee (25), ankle (27) straight and bent.
	landmarks[23] = poseLandmark{X: 0.5, Y: 0.3, Visibility: 1}
	landmarks[25] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 1}
	landmarks[27] = poseLandmark{X: 0.5, Y: 0.7, Visibility: 1}
	squatDef, _ := exerciseDefinitionByName("squat")
	angle, confidence, _, ok := evaluateExercise(squatDef, landmarks, 0, 0, &trackedSide{})
	if !ok || math.Abs(angle-180) > 0.2 || confidence < 0.99 {
		t.Fatalf("expected straight 180 degrees, got angle=%v conf=%v ok=%v", angle, confidence, ok)
	}
	landmarks[27] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 1}
	angle, _, _, ok = evaluateExercise(squatDef, landmarks, 0, 0, &trackedSide{})
	if !ok || math.Abs(angle-90) > 0.2 {
		t.Fatalf("expected 90 degree knee angle, got %v ok=%v", angle, ok)
	}
	// Aspect-ratio correction: normalized landmarks must be scaled by frame size.
	landmarks = make([]poseLandmark, 33)
	landmarks[23] = poseLandmark{X: 0.5, Y: 0.2, Visibility: 1}
	landmarks[25] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 1}
	landmarks[27] = poseLandmark{X: 0.8, Y: 0.8, Visibility: 1}
	angle, _, _, ok = evaluateExercise(squatDef, landmarks, 640, 360, &trackedSide{})
	if !ok || math.Abs(angle-119.3) > 0.5 {
		t.Fatalf("expected aspect-corrected 119.3 degrees at 640x360, got %v ok=%v", angle, ok)
	}
	// Bicep curl: right shoulder (12), elbow (14), wrist (16).
	landmarks = make([]poseLandmark, 33)
	landmarks[12] = poseLandmark{X: 0.5, Y: 0.2, Visibility: 1}
	landmarks[14] = poseLandmark{X: 0.5, Y: 0.4, Visibility: 1}
	landmarks[16] = poseLandmark{X: 0.5, Y: 0.6, Visibility: 1}
	curlDef, _ := exerciseDefinitionByName("bicep_curl")
	angle, _, _, ok = evaluateExercise(curlDef, landmarks, 0, 0, &trackedSide{})
	if !ok || math.Abs(angle-180) > 0.2 {
		t.Fatalf("expected straight arm 180 degrees, got %v ok=%v", angle, ok)
	}
}

func TestExerciseDefinitionsAndJumpingJack(t *testing.T) {
	if len(exerciseDefinitions) < 7 {
		t.Fatalf("expected at least 7 exercises, got %d", len(exerciseDefinitions))
	}
	if _, ok := exerciseDefinitionByName("shoulder_press"); !ok {
		t.Fatal("missing shoulder_press definition")
	}
	landmarks := make([]poseLandmark, 33)
	for i := range landmarks {
		landmarks[i] = poseLandmark{Visibility: 1}
	}
	landmarks[11] = poseLandmark{X: 0.4, Y: 0.4, Visibility: 1}
	landmarks[12] = poseLandmark{X: 0.6, Y: 0.4, Visibility: 1}
	landmarks[13] = poseLandmark{X: 0.2, Y: 0.25, Visibility: 1}
	landmarks[14] = poseLandmark{X: 0.8, Y: 0.25, Visibility: 1}
	landmarks[23] = poseLandmark{X: 0.45, Y: 0.6, Visibility: 1}
	landmarks[24] = poseLandmark{X: 0.55, Y: 0.6, Visibility: 1}
	landmarks[27] = poseLandmark{X: 0.25, Y: 0.9, Visibility: 1}
	landmarks[28] = poseLandmark{X: 0.75, Y: 0.9, Visibility: 1}
	jjDef, _ := exerciseDefinitionByName("jumping_jack")
	angle, conf, ratio, ok := evaluateExercise(jjDef, landmarks, 0, 0, &trackedSide{})
	if !ok || conf < 0.99 || ratio <= 1.35 {
		t.Fatalf("expected wide jumping jack pose, got angle=%v conf=%v ratio=%v ok=%v", angle, conf, ratio, ok)
	}
	if !jjDef.isPeak(angle, ratio) {
		t.Fatalf("expected jumping jack peak at angle=%v ratio=%v", angle, ratio)
	}
	landmarks[25] = poseLandmark{X: 0.45, Y: 0.7, Visibility: 1}
	landmarks[26] = poseLandmark{X: 0.55, Y: 0.7, Visibility: 1}
	landmarks[27] = poseLandmark{X: 0.45, Y: 0.9, Visibility: 1}
	landmarks[28] = poseLandmark{X: 0.55, Y: 0.9, Visibility: 1}
	landmarks[13] = poseLandmark{X: 0.4, Y: 0.65, Visibility: 1}
	landmarks[14] = poseLandmark{X: 0.6, Y: 0.65, Visibility: 1}
	angle, _, ratio, _ = evaluateExercise(jjDef, landmarks, 0, 0, &trackedSide{})
	if !jjDef.isRest(angle, ratio) {
		t.Fatalf("expected jumping jack rest at angle=%v ratio=%v", angle, ratio)
	}
}

func TestExerciseHoldRules(t *testing.T) {
	landmarks := make([]poseLandmark, 33)
	for i := range landmarks {
		landmarks[i] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 1}
	}
	// Horizontal body: shoulders and hips at same y (side view).
	landmarks[11] = poseLandmark{X: 0.3, Y: 0.5, Visibility: 1}
	landmarks[12] = poseLandmark{X: 0.3, Y: 0.52, Visibility: 1}
	landmarks[23] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 1}
	landmarks[24] = poseLandmark{X: 0.6, Y: 0.52, Visibility: 1}
	landmarks[13] = poseLandmark{X: 0.3, Y: 0.65, Visibility: 1}
	landmarks[14] = poseLandmark{X: 0.3, Y: 0.67, Visibility: 1}
	plankDef, _ := exerciseDefinitionByName("plank")
	valid, _, conf, ok := evaluateHold(plankDef, landmarks, 0, 0)
	if !ok || conf < 0.9 || !valid {
		t.Fatalf("expected valid plank, got valid=%v conf=%v ok=%v", valid, conf, ok)
	}
	// Vertical body should not be a valid plank.
	landmarks[11] = poseLandmark{X: 0.5, Y: 0.2, Visibility: 1}
	landmarks[12] = poseLandmark{X: 0.52, Y: 0.2, Visibility: 1}
	landmarks[23] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 1}
	landmarks[24] = poseLandmark{X: 0.52, Y: 0.5, Visibility: 1}
	valid, _, _, _ = evaluateHold(plankDef, landmarks, 0, 0)
	if valid {
		t.Fatal("expected vertical pose to fail plank hold")
	}
	// Wall sit: upright torso and ~90 degree knee angle.
	landmarks[11] = poseLandmark{X: 0.5, Y: 0.25, Visibility: 1}
	landmarks[12] = poseLandmark{X: 0.52, Y: 0.25, Visibility: 1}
	landmarks[23] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 1}
	landmarks[24] = poseLandmark{X: 0.52, Y: 0.5, Visibility: 1}
	landmarks[25] = poseLandmark{X: 0.5, Y: 0.7, Visibility: 1}
	landmarks[26] = poseLandmark{X: 0.52, Y: 0.7, Visibility: 1}
	landmarks[27] = poseLandmark{X: 0.65, Y: 0.7, Visibility: 1}
	landmarks[28] = poseLandmark{X: 0.67, Y: 0.7, Visibility: 1}
	wallSitDef, _ := exerciseDefinitionByName("wall_sit")
	valid, angle, _, ok := evaluateHold(wallSitDef, landmarks, 0, 0)
	if !ok || !valid || angle < 80 || angle > 130 {
		t.Fatalf("expected valid wall sit, valid=%v angle=%v ok=%v", valid, angle, ok)
	}
}

func TestRepTrackerFeedbackAndFiltering(t *testing.T) {
	squatDef, _ := exerciseDefinitionByName("squat")
	tracker := newRepTracker(squatDef)
	start := time.Now().UTC()
	angles := []float64{
		170, 170, 170, // standing; filter warms up
		150, 130, 110, 100, 100, 100, // shallow squat
		3.9,                     // single-frame pose glitch; must not become rep min
		120, 140, 160, 170, 170, // back to standing, rep completes
		170, 170, 170,
		150, 130, 110, 90, 90, 90, // full-depth squat
		120, 140, 160, 170, 170, // completes good rep
	}
	var completed []exerciseRep
	for i, angle := range angles {
		update := tracker.update(angle, 0, 0.9, 0, false, start.Add(time.Duration(i)*250*time.Millisecond))
		if update.Rejected {
			t.Fatalf("unexpected rejected rep at frame %d: %+v", i, update)
		}
		if update.Completed {
			completed = append(completed, update.Rep)
		}
	}
	if len(completed) != 2 {
		t.Fatalf("expected 2 completed reps, got %d: %+v", len(completed), completed)
	}
	if completed[0].Quality != repQualityShallow || completed[0].Feedback != feedbackTooShallow {
		t.Fatalf("expected first rep too shallow, got %+v", completed[0])
	}
	if completed[0].MinAngle < 99 || completed[0].MinAngle > 101 {
		t.Fatalf("expected glitch-filtered min angle near 100, got %v", completed[0].MinAngle)
	}
	if completed[1].Quality != repQualityGood || completed[1].Feedback != feedbackGoodRep {
		t.Fatalf("expected second rep good, got %+v", completed[1])
	}
}

func TestRepTrackerRejectsTooFastRep(t *testing.T) {
	squatDef, _ := exerciseDefinitionByName("squat")
	tracker := newRepTracker(squatDef)
	start := time.Now().UTC()
	angles := []float64{170, 170, 170, 150, 130, 110, 90, 90, 90, 120, 140, 160, 170, 170}
	var rejected, completed bool
	for i, angle := range angles {
		update := tracker.update(angle, 0, 0.9, 0, false, start.Add(time.Duration(i)*50*time.Millisecond))
		rejected = rejected || update.Rejected
		completed = completed || update.Completed
		if update.Rejected && update.Feedback != feedbackTooFast {
			t.Fatalf("unexpected rejection feedback: %+v", update)
		}
	}
	if !rejected || completed {
		t.Fatalf("expected too-fast rep to be rejected and not counted, rejected=%v completed=%v", rejected, completed)
	}
}

func TestRepTrackerIgnoresStandingGlitch(t *testing.T) {
	squatDef, _ := exerciseDefinitionByName("squat")
	tracker := newRepTracker(squatDef)
	start := time.Now().UTC()
	angles := []float64{170, 170, 170, 3.9, 170, 170, 170}
	for i, angle := range angles {
		update := tracker.update(angle, 0, 0.9, 0, false, start.Add(time.Duration(i)*250*time.Millisecond))
		if update.Completed || update.State != "ready" {
			t.Fatalf("standing glitch produced rep transition at frame %d: %+v", i, update)
		}
	}
}

func TestRepTrackerFlagsSloppyTorso(t *testing.T) {
	squatDef, _ := exerciseDefinitionByName("squat")
	tracker := newRepTracker(squatDef)
	start := time.Now().UTC()
	angles := []float64{
		170, 170, 170,
		150, 130, 110, 90, 90, 90, 90, 90, 90,
		120, 140, 160, 170, 170,
	}
	var completed []exerciseRep
	for i, angle := range angles {
		torso := 0.0
		if i >= 6 && i <= 11 {
			torso = 75
		}
		update := tracker.update(angle, 0, 0.9, torso, true, start.Add(time.Duration(i)*250*time.Millisecond))
		if update.Completed {
			completed = append(completed, update.Rep)
		}
	}
	if len(completed) != 1 || completed[0].Quality != repQualitySloppy || completed[0].Feedback != feedbackSloppyRep {
		t.Fatalf("expected sloppy rep with torso flag, got %+v", completed)
	}
	if len(completed[0].Flags) == 0 || completed[0].Flags[0] != "torso" {
		t.Fatalf("expected torso flag, got %+v", completed[0].Flags)
	}
}

func TestExerciseAngleUsesBetterSide(t *testing.T) {
	squatDef, _ := exerciseDefinitionByName("squat")
	landmarks := make([]poseLandmark, 33)
	// Left side straight (170-ish), right side bent 90° but lower visibility.
	landmarks[23] = poseLandmark{X: 0.5, Y: 0.3, Visibility: 0.9}
	landmarks[25] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 0.9}
	landmarks[27] = poseLandmark{X: 0.5, Y: 0.7, Visibility: 0.9}
	landmarks[24] = poseLandmark{X: 0.5, Y: 0.3, Visibility: 0.4}
	landmarks[26] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 0.4}
	landmarks[28] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 0.4}
	angle, conf, _, ok := evaluateExercise(squatDef, landmarks, 0, 0, &trackedSide{})
	if !ok || math.Abs(angle-180) > 0.5 || conf < 0.85 {
		t.Fatalf("expected better left side 180°, got angle=%v conf=%v ok=%v", angle, conf, ok)
	}
}

func TestCallPose(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/pose" || r.Method != http.MethodPost {
			t.Fatalf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Content-Type") != "image/jpeg" {
			t.Fatalf("unexpected content type %q", r.Header.Get("Content-Type"))
		}
		_, _ = w.Write([]byte(`{"model":"mediapipe-pose-landmarker-lite","inferenceMs":42.5,"imageWidth":640,"imageHeight":360,"poseDetected":true,"landmarks":[{"x":0.5,"y":0.5,"z":0,"visibility":0.9}]}`))
	}))
	defer server.Close()
	cfg := Config{DetectorURL: server.URL, EventDataDir: t.TempDir()}
	result, err := requestPose(context.Background(), &http.Client{Timeout: 5 * time.Second}, cfg.DetectorURL, []byte("jpeg"))
	if err != nil {
		t.Fatalf("requestPose: %v", err)
	}
	if !result.PoseDetected || result.InferenceMs != 42.5 || len(result.Landmarks) != 1 || result.Landmarks[0].Visibility != 0.9 {
		t.Fatalf("unexpected pose response: %+v", result)
	}
}

func TestExerciseSessionCleanup(t *testing.T) {
	cfg := Config{EventDataDir: t.TempDir(), EventRetentionHours: 1, ExerciseRetentionDays: 30, ExerciseFPS: 4, ExerciseMaxSeconds: 60}
	manager := newTestExerciseManager(cfg)
	old := exerciseSession{ID: "old", Exercise: "squat", Mode: exerciseModeReps, Status: "completed", StartTime: time.Now().UTC().AddDate(0, 0, -31), Reps: 1}
	recent := exerciseSession{ID: "recent", Exercise: "squat", Mode: exerciseModeReps, Status: "completed", StartTime: time.Now().UTC().AddDate(0, 0, -29), Reps: 2} // far older than events may be
	manager.saveSession(old)
	manager.saveSession(recent)
	reloaded := newTestExerciseManager(cfg)
	// Force the old session into memory to exercise periodic cleanup behavior.
	reloaded.sessions = []exerciseSession{recent, old}
	reloaded.CleanupSessions()
	sessions := reloaded.Sessions()
	if len(sessions) != 1 || sessions[0].ID != "recent" {
		t.Fatalf("expected only recent session after cleanup, got %+v", sessions)
	}
}

func TestExerciseSessionStore(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{EventDataDir: dir, ExerciseFPS: 4, ExerciseMaxSeconds: 60}
	manager := newTestExerciseManager(cfg)
	session := exerciseSession{
		ID:        "session-1",
		Exercise:  "squat",
		Status:    "completed",
		StartTime: time.Now().UTC(),
		Reps:      2,
	}
	manager.saveSession(session)
	reloaded := newTestExerciseManager(cfg)
	sessions := reloaded.Sessions()
	if len(sessions) != 1 || sessions[0].ID != "session-1" || sessions[0].Reps != 2 {
		t.Fatalf("unexpected loaded sessions: %+v", sessions)
	}
	if !reloaded.DeleteSession("session-1") {
		t.Fatal("expected session delete")
	}
	if len(newTestExerciseManager(cfg).Sessions()) != 0 {
		t.Fatal("expected session to be removed from disk")
	}
}

func newTestExerciseManager(cfg Config) *exerciseManager {
	live := newLiveManager(cfg)
	return newExerciseManager(cfg, newPoseGateway(cfg, live, newSceneActivity()))
}

func TestMedianFilterFollowsLargeRealChange(t *testing.T) {
	filter := medianAngleFilter{}
	for _, angle := range []float64{20, 20, 20, 150, 150} {
		filter.add(angle)
	}
	if got := filter.add(150); got != 150 {
		t.Fatalf("filter stuck at %v after a real change", got)
	}
}

func TestRepTrackerRestartsAfterTrackingGap(t *testing.T) {
	definition, _ := exerciseDefinitionByName("squat")
	tracker := newRepTracker(definition)
	start := time.Now()
	at := 0
	feed := func(angles ...float64) (completed bool) {
		for _, angle := range angles {
			update := tracker.update(angle, 0, 0.9, 0, false, start.Add(time.Duration(at)*250*time.Millisecond))
			completed = completed || update.Completed
			at++
		}
		return completed
	}
	feed(170, 170, 170, 90, 90, 90, 90)
	at += 40 // out of frame for 10 s
	if feed(170, 170, 170, 170) {
		t.Fatal("a rep must not span lost tracking")
	}
	if !feed(90, 90, 90, 90, 170, 170, 170, 170) {
		t.Fatal("expected reps to count again after the gap")
	}
}

func TestHoldSurvivesBriefGlitch(t *testing.T) {
	now := time.Now()
	active := &activeExercise{holdActive: true, currentHoldMs: 5000, lastHoldAt: now}
	active.breakHold(now.Add(500 * time.Millisecond))
	if !active.holdActive || active.currentHoldMs != 5000 {
		t.Fatal("a short glitch ended the hold")
	}
	active.breakHold(now.Add(2 * time.Second))
	if active.holdActive || active.currentHoldMs != 0 {
		t.Fatal("a long interruption must end the hold")
	}
}

func TestFinishedSessionStoresAngles(t *testing.T) {
	manager := newTestExerciseManager(Config{})
	manager.finish(&activeExercise{session: exerciseSession{ID: "1"}, minAngle: 82.4, maxAngle: 171.3}, "completed", "")
	if session := manager.Sessions()[0]; session.MinAngle != 82.4 || session.MaxAngle != 171.3 {
		t.Fatalf("angles missing from summary: %+v", session)
	}
}

func TestExerciseRejectsGuessedJoints(t *testing.T) {
	landmarks := make([]poseLandmark, 33)
	for joint, at := range loggedSitting { // knees 0.29, ankles 0.03
		landmarks[joint] = poseLandmark{at[0], at[1], at[2], at[3]}
	}
	squat, _ := exerciseDefinitionByName("squat")
	if angle, confidence, _, ok := evaluateExercise(squat, landmarks, 640, 360, &trackedSide{}); ok && confidence >= 0.35 {
		t.Fatalf("hidden ankles gave %.0f° with confidence %.2f", angle, confidence)
	}
}

func TestHoldRejectsGuessedLegs(t *testing.T) {
	landmarks := make([]poseLandmark, 33)
	for i := range landmarks {
		landmarks[i] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 0.03}
	}
	for joint, x := range map[int]float64{11: 0.3, 12: 0.3, 23: 0.6, 24: 0.6} {
		landmarks[joint] = poseLandmark{X: x, Y: 0.5, Visibility: 1}
	}
	landmarks[13] = poseLandmark{X: 0.3, Y: 0.8, Visibility: 1}
	plank, _ := exerciseDefinitionByName("plank")
	if valid, _, _, _ := evaluateHold(plank, landmarks, 640, 360); valid {
		t.Fatal("hidden legs counted as a plank")
	}
	for _, joint := range []int{25, 27} {
		landmarks[joint].Visibility = 0.9
	}
	if valid, _, _, _ := evaluateHold(plank, landmarks, 640, 360); !valid {
		t.Fatal("one fully visible side is enough")
	}
}

func TestExerciseKeepsMeasuringTheSameSide(t *testing.T) {
	lunge, _ := exerciseDefinitionByName("lunge")
	angle := func(side *trackedSide, leftKnee float64) float64 {
		landmarks := make([]poseLandmark, 33)
		for joint, at := range loggedStanding.legsVisible(0.9) {
			landmarks[joint] = poseLandmark{at[0], at[1], at[2], at[3]}
		}
		landmarks[25].X += 0.1
		landmarks[25].Visibility = leftKnee
		result, _, _, _ := evaluateExercise(lunge, landmarks, 640, 360, side)
		return result
	}
	var side trackedSide
	first := angle(&side, 0.8)
	if next := angle(&side, 0.95); next != first {
		t.Fatalf("changed legs: %.0f° after %.0f°", next, first)
	}
	if hidden := angle(&trackedSide{index: 0, chosen: true}, 0.3); hidden != first {
		t.Fatalf("kept a hidden leg: %.0f°, want %.0f°", hidden, first)
	}
}

func TestHoldsAreNotLyingFlat(t *testing.T) {
	// Side view, head to the left: shoulder, elbow, wrist, hip, knee, ankle.
	type pose [6][2]float64
	flat := pose{{.30, .80}, {.37, .80}, {.44, .81}, {.50, .80}, {.62, .81}, {.75, .82}}
	tests := map[string]struct {
		pose          pose
		plank, hollow bool
	}{
		"lying flat":           {pose: flat},
		"lying, tilted camera": {pose: pose{{.30, .74}, {.37, .76}, {.44, .78}, {.50, .79}, {.62, .84}, {.75, .88}}},
		"propped on elbows":    {pose: pose{{.32, .62}, {.32, .80}, {.25, .81}, {.50, .79}, {.62, .81}, {.75, .82}}},
		"forearm plank":        {pose: pose{{.30, .62}, {.30, .80}, {.23, .81}, {.50, .64}, {.62, .70}, {.75, .77}}, plank: true},
		"high plank":           {pose: pose{{.30, .50}, {.30, .65}, {.30, .80}, {.49, .58}, {.62, .68}, {.75, .77}}, plank: true},
		"hollow hold":          {pose: pose{{.30, .74}, {.37, .74}, {.44, .72}, {.50, .80}, {.62, .75}, {.75, .70}}, hollow: true},
	}
	for name, test := range tests {
		landmarks := make([]poseLandmark, 33)
		for i, joint := range []int{11, 13, 15, 23, 25, 27} {
			for side := range 2 {
				landmarks[joint+side] = poseLandmark{X: test.pose[i][0], Y: test.pose[i][1], Visibility: 0.9}
			}
		}
		for exercise, want := range map[string]bool{"plank": test.plank, "hollow_hold": test.hollow} {
			definition, _ := exerciseDefinitionByName(exercise)
			if got, _, _, _ := evaluateHold(definition, landmarks, 640, 360); got != want {
				t.Errorf("%s as %s: got %v", name, exercise, got)
			}
		}
	}
}

// squatPicture is a calculated person as the camera sees them, 3 m away. depth goes
// from 0, standing, to 1; yaw 0 faces the camera and 90 is sideways.
func squatPicture(depth, yaw, lean, cameraHeight float64) poseResponse {
	rad := math.Pi / 180
	landmarks := make([]poseLandmark, 33)
	place := func(joint int, across, up, forward float64) {
		x := across*math.Cos(yaw*rad) + forward*math.Sin(yaw*rad)
		z := 3 + across*math.Sin(yaw*rad) - forward*math.Cos(yaw*rad)
		pitch := math.Atan2(cameraHeight-0.9, 3)
		y := up - cameraHeight
		seenUp, seenAway := y*math.Cos(pitch)+z*math.Sin(pitch), z*math.Cos(pitch)-y*math.Sin(pitch)
		focal := 320 / math.Tan(44*rad)
		landmarks[joint] = poseLandmark{X: 0.5 + focal*x/seenAway/640, Y: 0.5 - focal*seenUp/seenAway/360, Visibility: 0.95}
	}
	shank, thigh, torso := (2+28*depth)*rad, (3+62*depth)*rad, (3+(lean-3)*depth)*rad
	kneeUp, kneeForward := 0.08+0.42*math.Cos(shank), 0.42*math.Sin(shank)
	hipUp, hipForward := kneeUp+0.42*math.Cos(thigh), kneeForward-0.42*math.Sin(thigh)
	shoulderUp, shoulderForward := hipUp+0.5*math.Cos(torso), hipForward+0.5*math.Sin(torso)
	for side, across := range []float64{1, -1} {
		place(27+side, 0.12*across, 0.08, 0)
		place(25+side, 0.13*across, kneeUp, kneeForward)
		place(23+side, 0.10*across, hipUp, hipForward)
		place(11+side, 0.18*across, shoulderUp, shoulderForward)
		place(7+side, 0.07*across, shoulderUp+0.22, shoulderForward+0.02)
	}
	place(0, 0, shoulderUp+0.2, shoulderForward+0.12)
	return poseResponse{ImageWidth: 640, ImageHeight: 360, PoseDetected: true, Landmarks: landmarks}
}

// doSquats runs 5 squats of 3 s each through the session at 8 fps.
func doSquats(t *testing.T, depth, yaw, lean, cameraHeight float64) (exerciseSession, map[string]bool, string) {
	t.Helper()
	manager := newTestExerciseManager(Config{})
	active := &activeExercise{session: exerciseSession{ID: "1", Exercise: "squat"}}
	active.session.StartTime = time.Now()
	manager.active = active
	samples := make(chan poseSample)
	done := make(chan struct{})
	go func() { defer close(done); manager.run(context.Background(), active, samples) }()
	feedback, hint := map[string]bool{}, ""
	for i := range 5*24 + 16 {
		phase := 0.0
		if i >= 8 && i < 5*24+8 {
			phase = (1 - math.Cos(2*math.Pi*float64(i-8)/24)) / 2
		}
		samples <- poseSample{Time: active.session.StartTime.Add(time.Duration(i) * 125 * time.Millisecond), Response: squatPicture(depth*phase, yaw, lean, cameraHeight)}
		status := manager.Status()
		feedback[status.Feedback] = true
		if status.ViewHint != "" {
			hint = status.ViewHint
		}
	}
	close(samples)
	<-done
	return manager.Sessions()[0], feedback, hint
}

func TestSquatFromTheSide(t *testing.T) {
	for _, cameraHeight := range []float64{1, 2.2} {
		for _, yaw := range []float64{60, 90} {
			session, _, hint := doSquats(t, 1, yaw, 50, cameraHeight)
			if session.Reps != 5 || session.GoodReps != 5 || hint != "" {
				t.Errorf("camera %.1f m, %.0f°: %d reps, %d good, hint %q: %+v", cameraHeight, yaw, session.Reps, session.GoodReps, hint, session.RepList)
			}
			for _, rep := range session.RepList {
				// The first and last part of 3 s is still within the start position.
				if rep.DurationMs < 2000 || rep.DurationMs > 3000 {
					t.Errorf("camera %.1f m, %.0f°: a rep took %d ms", cameraHeight, yaw, rep.DurationMs)
				}
			}
		}
	}
}

func TestSquatFromTheFrontAsksToTurn(t *testing.T) {
	for _, yaw := range []float64{0, 30, 180} {
		if _, _, hint := doSquats(t, 1, yaw, 38, 1); !strings.HasPrefix(hint, "Turn sideways") {
			t.Errorf("%.0f°: hint %q", yaw, hint)
		}
	}
	raise, _ := exerciseDefinitionByName("lateral_raise")
	if raise.viewHint(viewLeft) == "" || raise.viewHint(viewBack) != "" || raise.viewHint("") != "" {
		t.Error("a lateral raise needs the front or the back")
	}
	press, _ := exerciseDefinitionByName("shoulder_press")
	if press.viewHint(viewLeft) != "" || press.viewHint(viewFront) != "" {
		t.Error("no side is known to be better for a shoulder press")
	}
}

func TestShallowSquatIsExplained(t *testing.T) {
	session, feedback, _ := doSquats(t, 0.65, 90, 38, 1)
	if session.Reps != 0 || !feedback[feedbackPartial] {
		t.Errorf("%d reps, feedback %v", session.Reps, feedback)
	}
	if _, feedback, _ := doSquats(t, 0.3, 90, 38, 1); feedback[feedbackPartial] {
		t.Error("a small movement is not a failed repetition")
	}
}

func TestRepTimeLeavesOutWaiting(t *testing.T) {
	squat, _ := exerciseDefinitionByName("squat")
	tracker := newRepTracker(squat)
	var angles []float64
	for range 40 { // 10 s standing
		angles = append(angles, 172)
	}
	angles = append(angles, 150, 120, 90, 90, 120, 150, 172, 172, 172)
	for i, angle := range angles {
		update := tracker.update(angle, 0, 0.9, 0, false, time.Unix(0, 0).Add(time.Duration(i)*250*time.Millisecond))
		if update.Completed {
			if update.Rep.DurationMs != 1750 {
				t.Errorf("rep took %d ms", update.Rep.DurationMs)
			}
			return
		}
	}
	t.Error("rep not counted")
}

func TestHistoryIsBounded(t *testing.T) {
	manager := newTestExerciseManager(Config{})
	for i := range maxExerciseSessions + 1 {
		manager.sessions = append(manager.sessions, exerciseSession{ID: fmt.Sprint(i)})
	}
	manager.CleanupSessions()
	if got := manager.Sessions(); len(got) != maxExerciseSessions || got[0].ID != "0" {
		t.Errorf("kept %d", len(got))
	}
}
