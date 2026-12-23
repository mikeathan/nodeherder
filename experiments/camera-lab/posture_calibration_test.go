package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestBaselineForNeedsSamePositionAndView(t *testing.T) {
	saved := addBaseline(nil, postureBaseline{Position: positionSitting, View: viewFront, TorsoLeanDeg: 8})
	saved = addBaseline(saved, postureBaseline{Position: positionSitting, View: viewLeft, TorsoLeanDeg: -60})
	saved = addBaseline(saved, postureBaseline{Position: positionStanding, View: viewFront})
	if len(saved.usable()) != 3 {
		t.Fatalf("got %d postures", len(saved.usable()))
	}
	if got := baselineFor(saved, positionSitting, viewFront); got == nil || got.TorsoLeanDeg != 8 {
		t.Fatalf("got %s", got)
	}
	if got := baselineFor(saved, positionUnclear, viewFront); got != nil {
		t.Fatalf("an unclear position was compared with %s", got)
	}
	if got := baselineFor(saved, positionSitting, viewBack); got != nil {
		t.Fatalf("a back view was compared with %s", got)
	}
	saved = addBaseline(saved, postureBaseline{Position: positionSitting, View: viewFront, TorsoLeanDeg: 9})
	if len(saved.usable()) != 3 || baselineFor(saved, positionSitting, viewFront).TorsoLeanDeg != 9 {
		t.Fatal("the same posture must be replaced")
	}
	old := &postureBaseline{Position: positionSitting, ShoulderWidth: 0.07, TorsoLength: 0.085}
	if len(old.usable()) != 0 || len(addBaseline(old, postureBaseline{Position: positionSitting, View: viewFront}).usable()) != 1 {
		t.Fatal("postures of earlier versions must not be used")
	}
}

func TestBaselineFromRecording(t *testing.T) {
	sample := func(lean float64, view bodyView) calibrationSample {
		return calibrationSample{postureReading{Valid: true, TorsoLeanDeg: lean, TorsoLength: 0.1, ShoulderMidY: 0.7}, view}
	}
	steady := []calibrationSample{sample(9, viewFront), sample(10, viewFront), sample(75, viewFront), sample(11, viewFront), sample(10, viewFront)}
	if got, err := baselineFrom(positionSitting, steady); err != nil || got.TorsoLeanDeg != 10 || got.View != viewFront {
		t.Fatalf("one bad frame changed the result: %+v %v", got, err)
	}
	for name, samples := range map[string][]calibrationSample{
		"nobody":  nil,
		"moving":  {sample(-20, viewFront), sample(0, viewFront), sample(20, viewFront), sample(40, viewFront)},
		"turning": {sample(10, viewFront), sample(10, viewLeft), sample(10, viewFront), sample(10, viewLeft)},
	} {
		if _, err := baselineFrom(positionSitting, samples); err == nil {
			t.Errorf("%s was saved", name)
		}
	}
}

func TestCalibrateSavesTheNamedPosition(t *testing.T) {
	app := newApp(Config{InsightPostureEnabled: true,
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
	})
	app.insights.running = true
	app.insights.calibrationWait, app.insights.calibrationTime = 50*time.Millisecond, 150*time.Millisecond
	post := func(query string) int {
		request := httptest.NewRequest(http.MethodPost, "/api/insights/calibrate"+query, nil)
		request.Header.Set("X-Camera-Lab", "1")
		response := httptest.NewRecorder()
		app.handleInsightsCalibrate(response, request)
		return response.Code
	}
	if code := post("?position=lying"); code != http.StatusBadRequest {
		t.Fatalf("got %d", code)
	}
	if code := post("?position=sitting"); code != http.StatusAccepted {
		t.Fatalf("got %d", code)
	}
	if code := post("?position=standing"); code != http.StatusConflict {
		t.Fatalf("two recordings at once: %d", code)
	}
	reading := postureReading{Valid: true, TorsoLeanDeg: 8, TorsoLength: 0.1, ShoulderMidY: 0.7, ShoulderWidth: 0.08}
	deadline := time.Now().Add(3 * time.Second)
	for app.insights.Status().Calibration.State != calibrationSaved {
		if time.Now().After(deadline) {
			t.Fatalf("not saved: %+v", app.insights.Status().Calibration)
		}
		app.insights.recordCalibration(reading, viewFront)
		time.Sleep(10 * time.Millisecond)
	}
	if got := baselineFor(app.configSnapshot().PostureBaseline, positionSitting, viewFront); got == nil || got.TorsoLeanDeg != 8 {
		t.Fatalf("got %s", got)
	}
	if got := app.insights.takeDeclared(); got != positionSitting {
		t.Fatalf("declared %q", got)
	}
	if got := app.insights.takeDeclared(); got != positionUnclear {
		t.Fatalf("declared twice: %q", got)
	}
}

func TestCancelledRecordingIsNotSaved(t *testing.T) {
	reading := postureReading{Valid: true, TorsoLeanDeg: 8, TorsoLength: 0.1, ShoulderMidY: 0.7, ShoulderWidth: 0.08}
	for name, cancel := range map[string]func(*App){
		"stack stopped": func(a *App) { a.insights.Stop() },
		"posture off":   func(a *App) { a.insights.UpdateSettings(Config{}) },
		"reset":         func(a *App) { a.insights.cancelCalibration() },
	} {
		t.Run(name, func(t *testing.T) {
			app := newApp(Config{InsightPostureEnabled: true, DetectorURL: "http://127.0.0.1:1"})
			app.insights.running = true
			app.insights.calibrationWait, app.insights.calibrationTime = time.Hour, time.Hour
			var saved bool
			save := func(_ postureBaseline, wanted func() bool) error { saved = wanted(); return nil }
			if err := app.insights.startCalibration(positionSitting, save); err != nil {
				t.Fatal(err)
			}
			running := app.insights.calibration
			running.state = calibrationRecording
			for range 5 {
				app.insights.recordCalibration(reading, viewFront)
			}
			cancel(app)
			// The timer may have fired just before.
			app.insights.finishCalibration(running, save)
			if saved || app.insights.takeDeclared() != positionUnclear || app.insights.calibration.busy() {
				t.Fatal("a cancelled recording was saved")
			}
		})
	}
}
