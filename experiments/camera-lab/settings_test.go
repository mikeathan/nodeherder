package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestSettingsValidationAndPersistence(t *testing.T) {
	cfg := Config{
		MotionThreshold:        0.03,
		MotionPixelDelta:       25,
		MotionIntervalMs:       1000,
		MotionCooldownSeconds:  10,
		MotionWindowFrames:     4,
		MotionBurstFrames:      3,
		MotionBurstWindowMs:    3500,
		EventPersonThreshold:   0.40,
		OverlayPersonThreshold: 0.45,
		DetectorClasses:        defaultDetectorClasses(),
		EventRetentionHours:    72,
		MotionMaxEvents:        200,
		EventMaxMediaMB:        100,
		EventMinFreeMB:         500,
	}
	settings := settingsFromConfig(cfg)
	if err := validateSettings(&settings); err != nil {
		t.Fatalf("default settings should be valid: %v", err)
	}
	settings.IgnoreRegions = []regionRect{{X1: 0.1, Y1: 0.2, X2: 0.4, Y2: 0.6}}
	settings.Zones = []zoneRegion{{Name: "door", X1: 0.5, Y1: 0.5, X2: 0.9, Y2: 0.9}}
	if err := validateSettings(&settings); err != nil {
		t.Fatalf("settings with zones should be valid: %v", err)
	}

	path := filepath.Join(t.TempDir(), "settings.json")
	if err := saveSettingsFile(path, settings); err != nil {
		t.Fatalf("save settings: %v", err)
	}
	loaded, ok, err := loadSettingsFile(path, settingsFromConfig(cfg))
	if err != nil || !ok {
		t.Fatalf("load settings: ok=%v err=%v", ok, err)
	}
	if loaded.MotionThreshold != 0.03 || len(loaded.Zones) != 1 || loaded.Zones[0].Name != "door" || len(loaded.IgnoreRegions) != 1 {
		t.Fatalf("unexpected loaded settings: %+v", loaded)
	}
	// Older settings files missing new fields inherit defaults instead of failing.
	legacyPath := filepath.Join(t.TempDir(), "legacy.json")
	if err := writeFileAtomic(legacyPath, []byte(`{"motionThreshold":0.04}`)); err != nil {
		t.Fatalf("write legacy settings: %v", err)
	}
	legacy, ok, err := loadSettingsFile(legacyPath, settingsFromConfig(cfg))
	if err != nil || !ok {
		t.Fatalf("load legacy settings: ok=%v err=%v", ok, err)
	}
	if legacy.MotionThreshold != 0.04 || legacy.EventRetentionHours != 72 || len(legacy.DetectorClasses) != 3 || legacy.InsightPostureEnabled {
		t.Fatalf("legacy settings did not inherit defaults: %+v", legacy)
	}
	settings.InsightPresenceEnabled = true
	settings.InsightGestureEnabled = true
	if err := saveSettingsFile(path, settings); err != nil {
		t.Fatalf("save insight settings: %v", err)
	}
	reloaded, ok, err := loadSettingsFile(path, settingsFromConfig(cfg))
	if err != nil || !ok || !reloaded.InsightPresenceEnabled || !reloaded.InsightGestureEnabled {
		t.Fatalf("insight toggles did not round-trip: ok=%v err=%v settings=%+v", ok, err, reloaded)
	}

	bad := settings
	bad.MotionThreshold = 2
	if err := validateSettings(&bad); err == nil {
		t.Fatal("expected invalid threshold to fail")
	}
	bad = settings
	bad.IgnoreRegions = []regionRect{{X1: 0.6, Y1: 0.2, X2: 0.4, Y2: 0.6}}
	if err := validateSettings(&bad); err == nil {
		t.Fatal("expected inverted region to fail")
	}
	bad = settings
	bad.Zones = []zoneRegion{{Name: " ", X1: 0.1, Y1: 0.1, X2: 0.2, Y2: 0.2}}
	if err := validateSettings(&bad); err == nil {
		t.Fatal("expected empty zone name to fail")
	}
	bad = settings
	bad.DetectorClasses = []string{"person", "dragon"}
	if err := validateSettings(&bad); err == nil {
		t.Fatal("expected unknown detector class to fail")
	}
	bad = settings
	bad.DetectorClasses = []string{}
	if err := validateSettings(&bad); err == nil {
		t.Fatal("expected empty detector classes to fail")
	}
}

func TestBlobTriggerCanBeDisabled(t *testing.T) {
	t.Setenv("MOTION_MIN_BLOB_CELLS", "0")
	if got := loadConfig().MotionMinBlobCells; got != 0 {
		t.Fatalf("explicit 0 must disable the trigger, got %d", got)
	}
}

func TestSavingSettingsKeepsWhatThePageDoesNotEdit(t *testing.T) {
	cfg := loadConfig()
	cfg.SettingsFile = filepath.Join(t.TempDir(), "settings.json")
	cfg.EventDataDir = ""
	cfg.PostureBaseline = &postureBaseline{TorsoLeanDeg: 4}
	cfg.IgnoreRegions = []regionRect{{X1: 0.1, Y1: 0.1, X2: 0.2, Y2: 0.2}}
	cfg.Zones = []zoneRegion{{Name: "door", X1: 0.5, Y1: 0.5, X2: 0.9, Y2: 0.9}}
	app := newApp(cfg)
	body := `{"motionThreshold":0.05,"motionPixelDelta":25,"motionIntervalMs":1000,"motionWindowFrames":4,"motionBurstFrames":3,"motionBurstWindowMs":3500,"eventPersonThreshold":0.4,"overlayPersonThreshold":0.45,"eventRetentionHours":72,"motionMaxEvents":200,"eventMaxMediaMB":100}`
	request := httptest.NewRequest(http.MethodPost, "/api/settings", strings.NewReader(body))
	request.Header.Set("X-Camera-Lab", "1")
	recorder := httptest.NewRecorder()
	app.handleSettings(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("save failed: %d %s", recorder.Code, recorder.Body)
	}
	saved := app.configSnapshot()
	if saved.MotionThreshold != 0.05 || saved.PostureBaseline == nil || saved.PostureBaseline.TorsoLeanDeg != 4 {
		t.Fatalf("calibration lost by saving settings: %+v", saved.PostureBaseline)
	}
	if len(saved.IgnoreRegions) != 1 || len(saved.Zones) != 1 {
		t.Fatalf("masks or zones lost by saving settings: %v %v", saved.IgnoreRegions, saved.Zones)
	}
}
