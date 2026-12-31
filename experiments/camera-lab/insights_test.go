package main

import (
	"bufio"
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func postureLandmarks() []poseLandmark {
	landmarks := make([]poseLandmark, 33)
	for i := range landmarks {
		landmarks[i] = poseLandmark{Visibility: 0}
	}
	landmarks[0] = poseLandmark{X: 0.5, Y: 0.14, Visibility: 1}
	landmarks[7] = poseLandmark{X: 0.45, Y: 0.18, Visibility: 1}
	landmarks[8] = poseLandmark{X: 0.55, Y: 0.18, Visibility: 1}
	landmarks[11] = poseLandmark{X: 0.4, Y: 0.3, Visibility: 1}
	landmarks[12] = poseLandmark{X: 0.6, Y: 0.3, Visibility: 1}
	landmarks[23] = poseLandmark{X: 0.45, Y: 0.6, Visibility: 1}
	landmarks[24] = poseLandmark{X: 0.55, Y: 0.6, Visibility: 1}
	return landmarks
}

func TestMeasurePostureAndFeedback(t *testing.T) {
	good := measurePosture(postureLandmarks(), 640, 360)
	if !good.Valid || good.ShoulderTiltDeg > 0.2 || good.TorsoLeanDeg > 0.2 || good.HeadTiltDeg > 0.2 {
		t.Fatalf("expected upright reading, got %+v", good)
	}
	evaluator := &postureEvaluator{}
	goodFeature := evaluator.Update(good, time.Now())
	if goodFeature.State != "good" || goodFeature.Label != "Upright" || len(goodFeature.Issues) != 0 {
		t.Fatalf("expected good posture feature, got %+v", goodFeature)
	}

	uneven := postureLandmarks()
	uneven[12].Y = 0.38
	reading := measurePosture(uneven, 640, 360)
	if reading.ShoulderTiltDeg < 10 {
		t.Fatalf("expected uneven right shoulder, got %+v", reading)
	}
	evaluator.Reset()
	slouch := evaluator.Update(reading, time.Now())
	if slouch.State != "slouching" || len(slouch.Issues) == 0 || !strings.Contains(slouch.Issues[0], "Right shoulder") || !strings.Contains(slouch.Issues[0], "level your shoulders") {
		t.Fatalf("expected shoulder issue, got %+v", slouch)
	}

	lean := postureLandmarks()
	lean[11].X = 0.47
	lean[12].X = 0.67
	lean[7].X = 0.52
	lean[8].X = 0.62
	lean[0].X = 0.57
	reading = measurePosture(lean, 640, 360)
	if reading.TorsoLeanDeg < 10 {
		t.Fatalf("expected right torso lean, got %+v", reading)
	}
	evaluator.Reset()
	slouch = evaluator.Update(reading, time.Now())
	if len(slouch.Issues) == 0 || !strings.Contains(strings.Join(slouch.Issues, " "), "Torso leans right") {
		t.Fatalf("expected torso lean issue, got %+v", slouch)
	}

	head := postureLandmarks()
	head[7].X = 0.53
	head[8].X = 0.63
	reading = measurePosture(head, 640, 360)
	if !reading.HasHead || reading.HeadTiltDeg < 15 {
		t.Fatalf("expected head tilt, got %+v", reading)
	}
	evaluator.Reset()
	slouch = evaluator.Update(reading, time.Now())
	if len(slouch.Issues) == 0 || !strings.Contains(strings.Join(slouch.Issues, " "), "Head is tilted right") {
		t.Fatalf("expected head issue, got %+v", slouch)
	}

	lost := postureEvaluator{}
	lostFeature := lost.Update(postureReading{}, time.Now())
	if lostFeature.State != "unknown" || len(lostFeature.Issues) == 0 {
		t.Fatalf("expected pose-needed feedback, got %+v", lostFeature)
	}
}

func TestPostureBaselineCompensatesCameraAngle(t *testing.T) {
	baseline := &postureBaseline{ShoulderTiltDeg: 9, TorsoLeanDeg: 11, HeadTiltDeg: 5, HasHead: true}
	evaluator := newPostureEvaluator(baseline)
	upright := postureReading{Valid: true, Confidence: 1, ShoulderTiltDeg: 9, TorsoLeanDeg: 11, HeadTiltDeg: 5, HasHead: true}
	if feature := evaluator.Update(upright, time.Now()); feature.State != "good" || !strings.Contains(feature.Detail, "good posture you saved") {
		t.Fatalf("expected calibrated upright posture to be good, got %+v", feature)
	}
	slouched := upright
	slouched.TorsoLeanDeg = 20
	evaluator.Reset()
	feature := evaluator.Update(slouched, time.Now())
	if feature.State != "slouching" || !strings.Contains(feature.Detail, "Torso leans right") {
		t.Fatalf("expected torso deviation from baseline, got %+v", feature)
	}
}

func TestPresenceHysteresisAndZone(t *testing.T) {
	evaluator := &presenceEvaluator{}
	zones := []zoneRegion{{Name: "desk", X1: 0.2, Y1: 0.4, X2: 0.5, Y2: 0.8}}
	detected := personResult{
		Status:      "done",
		Detected:    true,
		Confidence:  0.85,
		ImageWidth:  640,
		ImageHeight: 360,
		Boxes:       []personBox{{Confidence: 0.85, BBox: [4]float64{100, 100, 300, 300}}},
	}
	start := time.Now().UTC()
	evaluator.Update(start, detected, zones)
	if feature := evaluator.Feature(start); feature.State != "waiting" {
		t.Fatalf("expected hysteresis confirmation on first sample, got %+v", feature)
	}
	evaluator.Update(start.Add(time.Second), detected, zones)
	feature := evaluator.Feature(start.Add(time.Second))
	if feature.State != "present" || !strings.Contains(feature.Detail, "desk") {
		t.Fatalf("expected present in desk zone, got %+v", feature)
	}
	absent := personResult{Status: "done", Detected: false, ImageWidth: 640, ImageHeight: 360}
	evaluator.Update(start.Add(10*time.Second), absent, zones)
	if feature := evaluator.Feature(start.Add(10 * time.Second)); feature.State != "present" {
		t.Fatalf("expected short absence to keep present, got %+v", feature)
	}
	evaluator.Update(start.Add(32*time.Second), absent, zones)
	if feature := evaluator.Feature(start.Add(32 * time.Second)); feature.State != "absent" {
		t.Fatalf("expected absent after grace period, got %+v", feature)
	}
}

func TestGestureDetection(t *testing.T) {
	landmarks := make([]poseLandmark, 33)
	for i := range landmarks {
		landmarks[i] = poseLandmark{X: 0.5, Y: 0.5, Visibility: 1}
	}
	landmarks[11] = poseLandmark{X: 0.4, Y: 0.4, Visibility: 1}
	landmarks[12] = poseLandmark{X: 0.6, Y: 0.4, Visibility: 1}
	landmarks[15] = poseLandmark{X: 0.4, Y: 0.2, Visibility: 1}
	landmarks[16] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 1}
	evaluator := &gestureEvaluator{}
	start := time.Now().UTC()
	if feature := evaluator.Update(observeGesture(landmarks, 640, 360), start); feature.State != "none" {
		t.Fatalf("expected first gesture sample to be debounced, got %+v", feature)
	}
	for i := 1; i < 2; i++ {
		evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(time.Duration(i)*250*time.Millisecond))
	}
	if feature := evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(600*time.Millisecond)); feature.State != "hand_raised" || feature.Label != "Hand raised" {
		t.Fatalf("expected raised hand, got %+v", feature)
	}
	// A single low-confidence/invalid pose must clear pending/active gesture state.
	if feature := evaluator.Update(gestureObservation{}, start.Add(700*time.Millisecond)); feature.State != "unknown" {
		t.Fatalf("expected unknown on lost pose, got %+v", feature)
	}
	if feature := evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(800*time.Millisecond)); feature.State != "none" {
		t.Fatalf("expected debounce after lost pose, got %+v", feature)
	}

	landmarks[16] = poseLandmark{X: 0.6, Y: 0.2, Visibility: 1}
	start = start.Add(time.Second)
	for i := 0; i < 2; i++ {
		evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(time.Duration(i)*250*time.Millisecond))
	}
	if feature := evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(600*time.Millisecond)); feature.State != "hands_up" {
		t.Fatalf("expected hands up, got %+v", feature)
	}

	evaluator.Reset()
	start = start.Add(time.Second)
	xs := []float64{0.0, 0.2, 0.0, 0.2, 0.0, 0.2}
	var last insightFeature
	for i, x := range xs {
		landmarks[15] = poseLandmark{X: 0.4 + x, Y: 0.2, Visibility: 1}
		landmarks[16] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 1}
		last = evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(time.Duration(i)*250*time.Millisecond))
	}
	if last.State != "wave" || last.Label != "Wave" {
		t.Fatalf("expected wave gesture, got %+v", last)
	}

	// Arm-out gestures: one arm extended sideways at shoulder height, then both.
	evaluator.Reset()
	start = start.Add(time.Second)
	landmarks[15] = poseLandmark{X: 0.2, Y: 0.4, Visibility: 1}
	landmarks[16] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 1}
	for i := 0; i < 2; i++ {
		last = evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(time.Duration(i)*250*time.Millisecond))
	}
	if last.State != "arm_out" || !strings.Contains(last.Detail, "Left arm") {
		t.Fatalf("expected left arm out, got %+v", last)
	}
	evaluator.Reset()
	start = start.Add(time.Second)
	landmarks[16] = poseLandmark{X: 0.8, Y: 0.4, Visibility: 1}
	for i := 0; i < 2; i++ {
		last = evaluator.Update(observeGesture(landmarks, 640, 360), start.Add(time.Duration(i)*250*time.Millisecond))
	}
	if last.State != "arms_out" || last.Label != "Arms out" {
		t.Fatalf("expected both arms out, got %+v", last)
	}
}

func TestRestEvaluator(t *testing.T) {
	lying := make([]poseLandmark, 33)
	for i := range lying {
		lying[i] = poseLandmark{Visibility: 0}
	}
	lying[11] = poseLandmark{X: 0.3, Y: 0.5, Visibility: 1}
	lying[12] = poseLandmark{X: 0.32, Y: 0.5, Visibility: 1}
	lying[23] = poseLandmark{X: 0.6, Y: 0.5, Visibility: 1}
	lying[24] = poseLandmark{X: 0.62, Y: 0.5, Visibility: 1}
	evaluator := &restEvaluator{}
	start := time.Now().UTC()
	obs := observeRest(lying, 640, 360, measureBody(lying, 640, 360).position())
	if !obs.Valid || !obs.Lying {
		t.Fatalf("expected lying observation, got %+v", obs)
	}
	if feature := evaluator.Update(obs, start); feature.State != "active" || !strings.Contains(feature.Detail, "confirming rest") {
		t.Fatalf("expected lying confirmation, got %+v", feature)
	}
	if feature := evaluator.Update(obs, start.Add(5*time.Second)); feature.State != "resting" || !strings.Contains(feature.Label, "lying") {
		t.Fatalf("expected lying rest, got %+v", feature)
	}

	upright := make([]poseLandmark, 33)
	for i := range upright {
		upright[i] = poseLandmark{Visibility: 0}
	}
	upright[11] = poseLandmark{X: 0.45, Y: 0.25, Visibility: 1}
	upright[12] = poseLandmark{X: 0.55, Y: 0.25, Visibility: 1}
	upright[23] = poseLandmark{X: 0.46, Y: 0.5, Visibility: 1}
	upright[24] = poseLandmark{X: 0.54, Y: 0.5, Visibility: 1}
	uprightObs := observeRest(upright, 640, 360, positionUnclear)
	evaluator = &restEvaluator{}
	start = time.Now().UTC()
	evaluator.Update(uprightObs, start)
	if feature := evaluator.Update(uprightObs, start.Add(61*time.Second)); feature.State != "still" || feature.Label != "Still" {
		t.Fatalf("sitting quietly is not resting, got %+v", feature)
	}

	moved := upright
	moved[11] = poseLandmark{X: 0.45, Y: 0.25, Visibility: 1}
	moved[12] = poseLandmark{X: 0.55, Y: 0.25, Visibility: 1}
	moved[23] = poseLandmark{X: 0.46, Y: 0.5, Visibility: 1}
	moved[24] = poseLandmark{X: 0.54, Y: 0.5, Visibility: 1}
	evaluator = &restEvaluator{}
	evaluator.Update(uprightObs, start)
	moved[11].X = 0.6
	moved[12].X = 0.7
	moved[23].X = 0.61
	moved[24].X = 0.69
	movedObs := observeRest(moved, 640, 360, positionUnclear)
	if feature := evaluator.Update(movedObs, start.Add(time.Second)); feature.State != "active" || !strings.Contains(feature.Detail, "Movement detected") {
		t.Fatalf("expected movement to keep active, got %+v", feature)
	}
}

func TestPostureExtendedBaselineFeatures(t *testing.T) {
	baseline := &postureBaseline{
		ShoulderTiltDeg: 2,
		TorsoLeanDeg:    3,
		HeadTiltDeg:     1,
		ShoulderMidY:    0.30,
		ShoulderWidth:   0.20,
		NeckGap:         -0.15,
		LeanOffset:      0.00,
		EarTiltDeg:      1,
		CVADeg:          88,
		HasHead:         true,
		HasNeck:         true,
		HasEars:         true,
		Extended:        true,
	}
	upright := postureReading{
		Valid: true, Confidence: 1,
		ShoulderTiltDeg: 2, TorsoLeanDeg: 3, HeadTiltDeg: 1,
		ShoulderMidY: 0.30, ShoulderWidth: 0.20,
		NeckGap: -0.15, LeanOffset: 0.0,
		EarTiltDeg: 1, CVADeg: 88,
		HasHead: true, HasNeck: true, HasEars: true,
	}
	evaluator := newPostureEvaluator(baseline)
	if feature := evaluator.Update(upright, time.Now()); feature.State != "good" {
		t.Fatalf("expected extended baseline upright, got %+v", feature)
	}
	slumped := upright
	slumped.ShoulderMidY = 0.36
	slumped.ShoulderWidth = 0.10
	slumped.NeckGap = -0.09
	slumped.CVADeg = 74
	evaluator.Reset()
	feature := evaluator.Update(slumped, time.Now())
	if feature.State != "slouching" || len(feature.Issues) == 0 {
		t.Fatalf("expected extended posture issue, got %+v", feature)
	}
}

func TestHandGestureMappingAndDebounce(t *testing.T) {
	evaluator := &handGestureEvaluator{}
	now := time.Now().UTC()
	if feature := evaluator.Update(handGestureObservation{Name: "Thumb_Up", Score: 0.9, Handedness: "Right"}, now); feature.State != "none" {
		t.Fatalf("expected first hand gesture sample debounced, got %+v", feature)
	}
	feature := evaluator.Update(handGestureObservation{Name: "Thumb_Up", Score: 0.9, Handedness: "Right"}, now.Add(300*time.Millisecond))
	if feature.State != "hand_thumb_up" || feature.Label != "Thumbs up" || !strings.Contains(feature.Detail, "right hand") {
		t.Fatalf("expected thumbs up, got %+v", feature)
	}
	evaluator.Update(handGestureObservation{}, now.Add(600*time.Millisecond))
	feature = evaluator.Update(handGestureObservation{}, now.Add(900*time.Millisecond))
	if feature.State != "none" {
		t.Fatalf("expected hand gesture to clear, got %+v", feature)
	}
	if state, label := mapHandGesture("Victory"); state != "hand_victory" || label != "Victory" {
		t.Fatalf("unexpected mapping: %s %s", state, label)
	}
}

func TestVisibleHandRegion(t *testing.T) {
	arm := func(elbowY, wristY float64) []poseLandmark {
		landmarks := postureLandmarks()
		landmarks[13] = poseLandmark{X: 0.35, Y: elbowY, Visibility: 0.9}
		landmarks[15] = poseLandmark{X: 0.33, Y: wristY, Visibility: 0.9}
		landmarks[16].Visibility = 0
		return landmarks
	}
	region, visible := visibleHandRegion(arm(0.45, 0.25), 640, 360)
	if !visible || region == nil {
		t.Fatal("expected raised hand")
	}
	if region[0] > 0.33 || region[2] < 0.33 || region[1] > 0.22 || region[3] < 0.22 {
		t.Fatalf("region misses the hand: %v", *region)
	}
	hipY := postureLandmarks()[23].Y
	if _, visible := visibleHandRegion(arm(hipY+0.2, hipY+0.1), 640, 360); !visible {
		t.Fatal("a forearm folded up below the hips counts")
	}
	if _, visible := visibleHandRegion(arm(0.45, 0.95), 640, 360); visible {
		t.Fatal("a hanging hand must be ignored")
	}
	if _, visible := visibleHandRegion(nil, 640, 360); visible {
		t.Fatal("no pose means no hand")
	}
}

func TestHandGestureSurvivesOneMissAtLowRate(t *testing.T) {
	evaluator, now := &handGestureEvaluator{}, time.Now()
	names := []string{"Thumb_Up", "Thumb_Up", "Thumb_Up", "None", "None"}
	want := []string{"none", "hand_thumb_up", "hand_thumb_up", "hand_thumb_up", "none"}
	for i, name := range names {
		at := now.Add(time.Duration(i) * 500 * time.Millisecond)
		if got := evaluator.Update(handGestureObservation{Name: name, Score: 0.9}, at); got.State != want[i] {
			t.Fatalf("sample %d: got %s, want %s", i, got.State, want[i])
		}
	}
}

func TestCameraSeesPersonOnlyWhenTrusted(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name  string
		mode  string
		setup func(*cameraSignals)
		want  bool
	}{
		{"compare only", modeShadow, func(s *cameraSignals) { s.settings.Trusted = []signalKind{signalPerson} }, false},
		{"untrusted", modeONVIF, func(*cameraSignals) {}, false},
		{"set to local", modeONVIF, func(s *cameraSignals) {
			s.settings.Trusted, s.settings.Local = []signalKind{signalPerson}, []signalKind{signalPerson}
		}, false},
		{"trusted", modeONVIF, func(s *cameraSignals) { s.settings.Trusted = []signalKind{signalPerson} }, true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			signals := connectedSignals(test.mode, now)
			signals.classes = func() []string { return []string{"person", "cat"} }
			test.setup(signals)
			report(signals, now, signalPerson)
			if got := cameraSeesPerson(signals, now); got != test.want {
				t.Fatalf("got %v, want %v", got, test.want)
			}
		})
	}
}

func TestEvaluatorsResetAfterInvalidObservation(t *testing.T) {
	posture := &postureEvaluator{}
	posture.Update(postureReading{Valid: true, ShoulderTiltDeg: 0}, time.Now())
	posture.Update(postureReading{Valid: false}, time.Now())
	if len(posture.readings) != 0 {
		t.Fatalf("expected posture readings reset after invalid sample, got %d", len(posture.readings))
	}
	rest := &restEvaluator{}
	start := time.Now().UTC()
	lying := restObservation{Valid: true, Lying: true, Width: 640, Height: 360}
	rest.Update(lying, start)
	rest.Update(restObservation{Valid: false}, start.Add(time.Second))
	if !rest.haveCenter {
		t.Fatal("a single missed pose must not restart the inactivity timer")
	}
	rest.Update(restObservation{Valid: false}, start.Add(restPoseGrace+time.Second))
	if rest.haveCenter || !rest.lyingSince.IsZero() || !rest.lastMoveAt.IsZero() {
		t.Fatalf("expected rest evaluator reset after invalid sample, got %+v", rest)
	}
}

func TestFormatDuration(t *testing.T) {
	if got := formatDuration(65 * time.Second); got != "1m 5s" {
		t.Fatalf("unexpected duration format: %q", got)
	}
	if got := formatDuration(2 * time.Hour); got != "2h 0m" {
		t.Fatalf("unexpected hour format: %q", got)
	}
}

func TestUpdateInsightSettingsPersists(t *testing.T) {
	cfg := Config{
		DetectorURL:             "http://127.0.0.1:1",
		RestreamerURL:           "http://127.0.0.1:1",
		MotionThreshold:         0.03,
		MotionPixelDelta:        25,
		MotionIntervalMs:        1000,
		MotionCooldownSeconds:   10,
		MotionWindowFrames:      4,
		MotionBurstFrames:       3,
		MotionBurstWindowMs:     3500,
		EventPersonThreshold:    0.4,
		OverlayPersonThreshold:  0.45,
		DetectorClasses:         defaultDetectorClasses(),
		EventRetentionHours:     72,
		MotionMaxEvents:         200,
		EventMaxMediaMB:         100,
		EventMinFreeMB:          500,
		EventCleanupIntervalMin: 10,
		ExerciseFPS:             4,
		ExerciseMaxSeconds:      600,
		SettingsFile:            filepath.Join(t.TempDir(), "settings.json"),
	}
	app := newApp(cfg)
	updated, err := app.updateInsightSettings(true, false, true, false)
	if err != nil {
		t.Fatalf("update insight settings: %v", err)
	}
	if !updated.InsightPresenceEnabled || updated.InsightPostureEnabled || !updated.InsightGestureEnabled || updated.InsightRestEnabled {
		t.Fatalf("unexpected updated config: %+v", updated)
	}
	loaded, ok, err := loadSettingsFile(cfg.SettingsFile, settingsFromConfig(cfg))
	if err != nil || !ok {
		t.Fatalf("reload settings: ok=%v err=%v", ok, err)
	}
	if !loaded.InsightPresenceEnabled || loaded.InsightPostureEnabled || !loaded.InsightGestureEnabled || loaded.InsightRestEnabled {
		t.Fatalf("insight toggles not persisted: %+v", loaded)
	}
	calibratedAt := time.Now().UTC()
	if _, err := app.setPostureBaseline(&postureBaseline{
		ShoulderTiltDeg: 8.5,
		TorsoLeanDeg:    9.5,
		HeadTiltDeg:     2,
		HasHead:         true,
		CalibratedAt:    &calibratedAt,
	}); err != nil {
		t.Fatalf("set posture baseline: %v", err)
	}
	reloaded, ok, err := loadSettingsFile(cfg.SettingsFile, settingsFromConfig(cfg))
	if err != nil || !ok || reloaded.PostureBaseline == nil || reloaded.PostureBaseline.ShoulderTiltDeg != 8.5 {
		t.Fatalf("posture baseline not persisted: ok=%v err=%v settings=%+v", ok, err, reloaded)
	}
}

func TestPostureIgnoresDistanceChange(t *testing.T) {
	now := time.Now()
	sample := calibrationSample{measurePosture(postureLandmarks(), 640, 360), viewFront}
	baseline, err := baselineFrom(positionSitting, []calibrationSample{sample, sample, sample})
	if err != nil {
		t.Fatal(err)
	}
	calibrated := newPostureEvaluator(&baseline)

	farther := postureLandmarks()
	for i := range farther {
		farther[i].X = 0.3 + farther[i].X*0.6
		farther[i].Y = 0.3 + farther[i].Y*0.6
	}
	if feature := calibrated.Update(measurePosture(farther, 640, 360), now); feature.State != "good" {
		t.Fatalf("stepping back is not slouching: %+v", feature)
	}
	slumped := postureLandmarks()
	for _, i := range []int{0, 7, 8, 11, 12} {
		slumped[i].Y += 0.08
	}
	calibrated.Reset()
	if feature := calibrated.Update(measurePosture(slumped, 640, 360), now); feature.State != "slouching" {
		t.Fatalf("expected slumped torso to be reported: %+v", feature)
	}
}

func TestRestNoticesSlowMovement(t *testing.T) {
	evaluator := &restEvaluator{}
	start := time.Now()
	var feature insightFeature
	for second := 0; second <= 90; second++ {
		feature = evaluator.Update(restObservation{Valid: true, CenterX: 100 + float64(second), CenterY: 100, Width: 640, Height: 360}, start.Add(time.Duration(second)*time.Second))
	}
	if feature.State != "active" {
		t.Fatalf("slow movement was reported as rest: %+v", feature)
	}
}

func TestSideViewDoesNotFakeGestures(t *testing.T) {
	landmarks := postureLandmarks()
	landmarks[11].X, landmarks[12].X = 0.49, 0.51 // shoulders nearly coincide
	landmarks[15] = poseLandmark{X: 0.46, Y: 0.30, Visibility: 1}
	landmarks[16] = poseLandmark{X: 0.51, Y: 0.27, Visibility: 1}
	if obs := observeGesture(landmarks, 640, 360); obs.LeftOut || obs.RightOut || obs.LeftRaised || obs.RightRaised {
		t.Fatalf("a small hand movement became a gesture: %+v", obs)
	}
}

func TestInsightsStreamPushesChangeAtOnce(t *testing.T) {
	app := newApp(Config{InsightPresenceEnabled: true})
	app.insights.running = true
	server := httptest.NewServer(http.HandlerFunc(app.handleInsightsStream))
	defer server.Close()
	response, err := http.Get(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	reader := bufio.NewReader(response.Body)
	next := func(want string) time.Duration {
		started := time.Now()
		for {
			line, err := reader.ReadString('\n')
			if err != nil {
				t.Fatalf("stream ended before %q: %v", want, err)
			}
			if strings.Contains(line, want) {
				return time.Since(started)
			}
		}
	}
	next("Starting")
	app.insights.setPresence(insightFeature{State: "present", Label: "Present"}, insightFeature{})
	if delay := next("Present"); delay > 500*time.Millisecond {
		t.Fatalf("change took %s", delay)
	}
}

func TestPostureIgnoresUnmeasurableParts(t *testing.T) {
	sideOn := postureLandmarks()
	sideOn[11].X, sideOn[12].X, sideOn[12].Y = 0.49, 0.51, 0.33
	desk := postureLandmarks()
	desk[23] = poseLandmark{X: 0.8, Y: 0.4, Visibility: 0.2}
	desk[24] = poseLandmark{X: 0.9, Y: 0.4, Visibility: 0.2}
	for name, landmarks := range map[string][]poseLandmark{"side view": sideOn, "hips behind desk": desk} {
		reading := measurePosture(landmarks, 640, 360)
		if feature := newPostureEvaluator(nil).Update(reading, time.Now()); feature.State != "good" {
			t.Errorf("%s: %s from %s", name, feature.Detail, reading)
		}
	}
}

func TestFeatureHold(t *testing.T) {
	good, bad := insightFeature{State: "good", Label: "Upright"}, insightFeature{State: "slouching", Label: "Slouching"}
	hold := &featureHold{}
	start := time.Now()
	for _, step := range []struct {
		after   time.Duration
		next    insightFeature
		want    string
		changed bool
	}{
		{0, good, "good", true},
		{time.Second, bad, "good", false},
		{2 * time.Second, good, "good", false}, // a glitch ends without being shown
		{3 * time.Second, bad, "good", false},
		{5 * time.Second, bad, "good", false},
		{6 * time.Second, bad, "slouching", true},
	} {
		got, changed := hold.apply(step.next, start.Add(step.after), 3*time.Second)
		if got.State != step.want || changed != step.changed {
			t.Fatalf("after %s: got %s changed=%v", step.after, got.State, changed)
		}
	}
	none := insightFeature{State: "none", Label: "None"}
	wave := insightFeature{State: "wave", Label: "Wave"}
	gesture := &featureHold{}
	gesture.apply(none, start, gestureConfirm(none))
	if got, _ := gesture.apply(wave, start.Add(time.Second), gestureConfirm(wave)); got.State != "wave" {
		t.Fatal("a gesture must show at once")
	}
	if got, _ := gesture.apply(none, start.Add(2*time.Second), gestureConfirm(none)); got.State != "wave" {
		t.Fatal("a gesture must stay readable")
	}
}

func TestInsightsWaitForModels(t *testing.T) {
	var ready atomic.Bool
	var early atomic.Int64
	detector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pose" && !ready.Load() {
			http.Error(w, "loading", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/detect" && !ready.Load() {
			early.Add(1)
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer detector.Close()
	cfg := Config{MotionStreamPath: "/x", DetectorURL: detector.URL, InsightPresenceEnabled: true, InsightPostureEnabled: true, InsightGestureEnabled: true}
	manager := newApp(cfg).insights
	manager.Start()
	defer manager.Stop()

	deliver := func(until func() bool) bool {
		for range 100 {
			manager.live.mu.Lock()
			session := manager.live.sessions["/x"]
			manager.live.mu.Unlock()
			if session != nil {
				// An hour apart, so every frame is due.
				manager.live.publish(session, []byte{1}, time.Now().Add(time.Hour))
			}
			if until() {
				return true
			}
			time.Sleep(20 * time.Millisecond)
		}
		return false
	}
	if !deliver(func() bool { return strings.Contains(manager.Status().Posture.Detail, "models") }) {
		t.Fatalf("expected to wait for the models: %+v", manager.Status().Posture)
	}
	if status := manager.Status(); status.Presence.State != "waiting" || early.Load() != 0 {
		t.Fatalf("checks ran before the models were ready: %+v", status.Presence)
	}
	ready.Store(true)
	waiting := func() string { manager.mu.Lock(); defer manager.mu.Unlock(); return manager.waitingFor }
	if !deliver(func() bool { return waiting() == "" }) {
		t.Fatalf("still waiting: %q", waiting())
	}
}

func TestPresenceCheckInterval(t *testing.T) {
	tests := []struct {
		name      string
		evaluator presenceEvaluator
		quiet     bool
		want      time.Duration
	}{
		{"motion", presenceEvaluator{known: true, present: true}, false, 0},
		{"unknown", presenceEvaluator{}, true, 0},
		{"confirming", presenceEvaluator{known: true, streak: 1}, true, 0},
		{"present", presenceEvaluator{known: true, present: true, streak: 5}, true, presencePresentRecheck},
		{"absent", presenceEvaluator{known: true}, true, presenceAbsentRecheck},
	}
	for _, test := range tests {
		if got := test.evaluator.checkInterval(test.quiet); got != test.want {
			t.Errorf("%s: got %s want %s", test.name, got, test.want)
		}
	}
}

func TestGestureIgnoresGuessedWrist(t *testing.T) {
	for name, wrist := range map[string][2]float64{"raised": {0.43, 0.55}, "out": {0.55, 0.73}} {
		for visibility, want := range map[float64]bool{0.03: false, 0.8: true} {
			landmarks := make([]poseLandmark, 33)
			for joint, at := range loggedSitting {
				landmarks[joint] = poseLandmark{at[0], at[1], at[2], at[3]}
			}
			landmarks[15] = poseLandmark{X: wrist[0], Y: wrist[1], Visibility: visibility}
			seen := observeGesture(landmarks, 640, 360)
			if got := seen.LeftRaised || seen.LeftOut; got != want {
				t.Errorf("%s with visibility %.2f: got %v", name, visibility, got)
			}
		}
	}
}

func TestBrokenModelIsShownAndDoesNotBlockForever(t *testing.T) {
	detector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/gesture" {
			http.Error(w, "broken", http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer detector.Close()
	cfg := Config{MotionStreamPath: "/x", DetectorURL: detector.URL, InsightPresenceEnabled: true, InsightGestureEnabled: true}
	manager := newApp(cfg).insights
	wait := func(limit time.Duration, until func(string) bool) {
		t.Helper()
		manager.modelWait = limit
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		ready := make(chan bool, 1)
		go func() { ready <- manager.waitUntilReady(ctx, cfg) }()
		for {
			manager.live.mu.Lock()
			session := manager.live.sessions["/x"]
			manager.live.mu.Unlock()
			if session != nil {
				manager.live.publish(session, []byte{1}, time.Now().Add(time.Hour))
			}
			manager.mu.Lock()
			waitingFor := manager.waitingFor
			manager.mu.Unlock()
			if until(waitingFor) {
				cancel()
				<-ready
				return
			}
			select {
			case ok := <-ready:
				if !ok || !until("ready") {
					t.Fatalf("ready=%v while waiting for %q", ok, waitingFor)
				}
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
	}
	wait(time.Hour, func(text string) bool { return strings.Contains(text, "gesture analyzer") })
	wait(0, func(text string) bool { return text == "ready" })
}

// A detector that starts slowly must not use up the time its models get.
func TestSlowDetectorStartDoesNotSkipTheModelWait(t *testing.T) {
	var up atomic.Bool
	var poses atomic.Int64
	detector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/pose" {
			poses.Add(1)
		}
		if !up.Load() || r.URL.Path == "/pose" {
			http.Error(w, "loading", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("{}"))
	}))
	defer detector.Close()
	cfg := Config{MotionStreamPath: "/x", DetectorURL: detector.URL, InsightPostureEnabled: true}
	manager := newApp(cfg).insights
	manager.modelWait = 400 * time.Millisecond
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan bool, 1)
	go func() { ready <- manager.waitUntilReady(ctx, cfg) }()
	defer func() { cancel(); <-ready }()
	publish := func(until func() bool) {
		t.Helper()
		for range 200 {
			manager.live.mu.Lock()
			session := manager.live.sessions["/x"]
			manager.live.mu.Unlock()
			if session != nil {
				manager.live.publish(session, []byte{1}, time.Now().Add(time.Hour))
			}
			if until() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("timed out")
	}
	started := time.Now()
	publish(func() bool { return time.Since(started) > 600*time.Millisecond })
	up.Store(true)
	publish(func() bool { return poses.Load() >= 1 })
	select {
	case <-ready:
		ready <- true
		t.Fatal("the checks started before the model had its time")
	case <-time.After(150 * time.Millisecond):
	}
}

func TestPetsShownApartFromPeople(t *testing.T) {
	see := func(detections ...objectDetection) personResult {
		result := personResult{Status: "done", ImageWidth: 640, ImageHeight: 360}
		result.setDetections(detections)
		return result
	}
	person := objectDetection{Label: "person", Confidence: 0.9, BBox: [4]float64{300, 40, 400, 340}}
	cat := objectDetection{Label: "cat", Confidence: 0.7, BBox: [4]float64{80, 260, 170, 330}}
	zones := []zoneRegion{{Name: "sofa", X1: 0.1, Y1: 0.7, X2: 0.3, Y2: 1}}
	pets := newPetsEvaluator([]string{"person", "cat", "dog"})
	now := time.Now()
	for i, step := range []struct {
		after  time.Duration
		result personResult
		label  string
	}{
		{time.Second, see(person), "None"},
		{time.Second, see(person, cat), "Checking…"},
		{time.Second, see(cat), "Cat"},
		{10 * time.Second, see(person), "Cat"}, // briefly out of sight
		{30 * time.Second, see(person), "None"},
	} {
		now = now.Add(step.after)
		pets.Update(now, step.result, zones)
		if feature := pets.Feature(now); feature.Label != step.label {
			t.Fatalf("step %d: got %q want %q", i, feature.Label, step.label)
		} else if step.label == "Cat" && feature.Detail != "Cat in sofa zone." {
			t.Fatalf("step %d: %q", i, feature.Detail)
		}
	}
	if status := newApp(Config{InsightPresenceEnabled: true, DetectorClasses: []string{"person"}}).insights.Status(); status.Pets.Enabled {
		t.Fatal("the pets card shows although the detector does not look for pets")
	}
}

func TestPresenceFromTheCamera(t *testing.T) {
	now := time.Now()
	presence := &presenceEvaluator{}
	presence.SeenByCamera(now)
	if got := presence.Feature(now).State; got != "present" {
		t.Fatalf("got %s", got)
	}
	// Silence proves nothing; only local checks may end it.
	if got := presence.Feature(now.Add(time.Hour)).State; got != "present" {
		t.Fatalf("silence became %s", got)
	}
	presence.Update(now.Add(time.Minute), personResult{Status: "done"}, nil)
	if got := presence.Feature(now.Add(time.Minute)).State; got != "absent" {
		t.Fatalf("got %s", got)
	}
	for name, test := range map[string]struct {
		cfg  Config
		want bool
	}{
		"person only": {Config{DetectorClasses: []string{"person"}}, true},
		"with pets":   {Config{DetectorClasses: []string{"person", "cat"}}, false},
		"with zones":  {Config{DetectorClasses: []string{"person"}, Zones: []zoneRegion{{Name: "door"}}}, false},
	} {
		if got := cameraAnswersPresence(test.cfg); got != test.want {
			t.Errorf("%s: got %v", name, got)
		}
	}
}
