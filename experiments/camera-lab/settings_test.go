package main

import (
	"path/filepath"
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
