package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
)

var cocoClasses = []string{
	"person", "bicycle", "car", "motorcycle", "airplane", "bus", "train", "truck", "boat", "traffic light",
	"fire hydrant", "stop sign", "parking meter", "bench", "bird", "cat", "dog", "horse", "sheep", "cow",
	"elephant", "bear", "zebra", "giraffe", "backpack", "umbrella", "handbag", "tie", "suitcase", "frisbee",
	"skis", "snowboard", "sports ball", "kite", "baseball bat", "baseball glove", "skateboard", "surfboard",
	"tennis racket", "bottle", "wine glass", "cup", "fork", "knife", "spoon", "bowl", "banana", "apple",
	"sandwich", "orange", "broccoli", "carrot", "hot dog", "pizza", "donut", "cake", "chair", "couch",
	"potted plant", "bed", "dining table", "toilet", "tv", "laptop", "mouse", "remote", "keyboard",
	"cell phone", "microwave", "oven", "toaster", "sink", "refrigerator", "book", "clock", "vase",
	"scissors", "teddy bear", "hair drier", "toothbrush",
}

var cocoClassSet = func() map[string]bool {
	result := make(map[string]bool, len(cocoClasses))
	for _, name := range cocoClasses {
		result[name] = true
	}
	return result
}()

func defaultDetectorClasses() []string {
	return []string{"person", "cat", "dog"}
}

func parseDetectorClassList(raw string) []string {
	var classes []string
	seen := map[string]bool{}
	for _, part := range strings.Split(raw, ",") {
		name := strings.ToLower(strings.TrimSpace(part))
		if name == "" || !cocoClassSet[name] || seen[name] {
			continue
		}
		seen[name] = true
		classes = append(classes, name)
		if len(classes) >= 20 {
			break
		}
	}
	if len(classes) == 0 {
		return defaultDetectorClasses()
	}
	return classes
}

func envDetectorClasses(key string) []string {
	raw := os.Getenv(key)
	if strings.TrimSpace(raw) == "" {
		return defaultDetectorClasses()
	}
	return parseDetectorClassList(raw)
}

type regionRect struct {
	X1 float64 `json:"x1"`
	Y1 float64 `json:"y1"`
	X2 float64 `json:"x2"`
	Y2 float64 `json:"y2"`
}

type zoneRegion struct {
	Name string  `json:"name"`
	X1   float64 `json:"x1"`
	Y1   float64 `json:"y1"`
	X2   float64 `json:"x2"`
	Y2   float64 `json:"y2"`
}

type runtimeSettings struct {
	MotionThreshold        float64          `json:"motionThreshold"`
	MotionPixelDelta       int              `json:"motionPixelDelta"`
	MotionMinBlobCells     int              `json:"motionMinBlobCells"`
	MotionIntervalMs       int              `json:"motionIntervalMs"`
	MotionCooldownSeconds  int              `json:"motionCooldownSeconds"`
	MotionWindowFrames     int              `json:"motionWindowFrames"`
	MotionBurstFrames      int              `json:"motionBurstFrames"`
	MotionBurstWindowMs    int              `json:"motionBurstWindowMs"`
	EventPersonThreshold   float64          `json:"eventPersonThreshold"`
	OverlayPersonThreshold float64          `json:"overlayPersonThreshold"`
	DetectorClasses        []string         `json:"detectorClasses"`
	EventRetentionHours    int              `json:"eventRetentionHours"`
	MotionMaxEvents        int              `json:"motionMaxEvents"`
	EventMaxMediaMB        int              `json:"eventMaxMediaMB"`
	EventMinFreeMB         int              `json:"eventMinFreeMB"`
	StoreEventSnapshots    bool             `json:"storeEventSnapshots"`
	IgnoreRegions          []regionRect     `json:"ignoreRegions"`
	Zones                  []zoneRegion     `json:"zones"`
	InsightPresenceEnabled bool             `json:"presenceEnabled"`
	InsightPostureEnabled  bool             `json:"postureEnabled"`
	InsightGestureEnabled  bool             `json:"gestureEnabled"`
	InsightRestEnabled     bool             `json:"restEnabled"`
	PostureBaseline        *postureBaseline `json:"postureBaseline,omitempty"`
}

func settingsFromConfig(cfg Config) runtimeSettings {
	return runtimeSettings{
		MotionThreshold:        cfg.MotionThreshold,
		MotionPixelDelta:       cfg.MotionPixelDelta,
		MotionMinBlobCells:     cfg.MotionMinBlobCells,
		MotionIntervalMs:       cfg.MotionIntervalMs,
		MotionCooldownSeconds:  cfg.MotionCooldownSeconds,
		MotionWindowFrames:     cfg.MotionWindowFrames,
		MotionBurstFrames:      cfg.MotionBurstFrames,
		MotionBurstWindowMs:    cfg.MotionBurstWindowMs,
		EventPersonThreshold:   cfg.EventPersonThreshold,
		OverlayPersonThreshold: cfg.OverlayPersonThreshold,
		DetectorClasses:        append([]string(nil), cfg.DetectorClasses...),
		EventRetentionHours:    cfg.EventRetentionHours,
		MotionMaxEvents:        cfg.MotionMaxEvents,
		EventMaxMediaMB:        cfg.EventMaxMediaMB,
		EventMinFreeMB:         cfg.EventMinFreeMB,
		StoreEventSnapshots:    cfg.StoreEventSnapshots,
		IgnoreRegions:          append([]regionRect(nil), cfg.IgnoreRegions...),
		Zones:                  append([]zoneRegion(nil), cfg.Zones...),
		InsightPresenceEnabled: cfg.InsightPresenceEnabled,
		InsightPostureEnabled:  cfg.InsightPostureEnabled,
		InsightGestureEnabled:  cfg.InsightGestureEnabled,
		InsightRestEnabled:     cfg.InsightRestEnabled,
		PostureBaseline:        copyPostureBaseline(cfg.PostureBaseline),
	}
}

func (b postureBaseline) validate() error {
	for _, value := range []float64{
		b.ShoulderTiltDeg, b.TorsoLeanDeg, b.HeadTiltDeg, b.ShoulderMidY, b.ShoulderWidth,
		b.NeckGap, b.LeanOffset, b.EarTiltDeg, b.CVADeg,
	} {
		if math.IsNaN(value) || math.IsInf(value, 0) || math.Abs(value) > 90 {
			return errors.New("postureBaseline values must be finite and within their angle range")
		}
	}
	if b.ShoulderWidth < 0 || b.ShoulderWidth > 1 || b.ShoulderMidY < 0 || b.ShoulderMidY > 1 {
		return errors.New("postureBaseline normalized positions must be within 0..1")
	}
	return nil
}

func copyPostureBaseline(baseline *postureBaseline) *postureBaseline {
	if baseline == nil {
		return nil
	}
	copyBaseline := *baseline
	if baseline.CalibratedAt != nil {
		at := *baseline.CalibratedAt
		copyBaseline.CalibratedAt = &at
	}
	copyBaseline.Others = slices.Clone(baseline.Others)
	return &copyBaseline
}

func validateSettings(s *runtimeSettings) error {
	if s.MotionThreshold < 0.001 || s.MotionThreshold > 1 {
		return errors.New("motionThreshold must be between 0.001 and 1")
	}
	if s.MotionPixelDelta < 1 || s.MotionPixelDelta > 255 {
		return errors.New("motionPixelDelta must be between 1 and 255")
	}
	if s.MotionMinBlobCells < 0 || s.MotionMinBlobCells > motionGridWidth*motionGridHeight {
		return fmt.Errorf("motionMinBlobCells must be between 0 and %d", motionGridWidth*motionGridHeight)
	}
	if s.MotionIntervalMs < 250 || s.MotionIntervalMs > 60000 {
		return errors.New("motionIntervalMs must be between 250 and 60000")
	}
	if s.MotionCooldownSeconds < 0 || s.MotionCooldownSeconds > 3600 {
		return errors.New("motionCooldownSeconds must be between 0 and 3600")
	}
	if s.MotionWindowFrames < 1 || s.MotionWindowFrames > 10 {
		return errors.New("motionWindowFrames must be between 1 and 10")
	}
	if s.MotionBurstFrames < 1 || s.MotionBurstFrames > 5 {
		return errors.New("motionBurstFrames must be between 1 and 5")
	}
	if s.MotionBurstWindowMs < 1000 || s.MotionBurstWindowMs > 30000 {
		return errors.New("motionBurstWindowMs must be between 1000 and 30000")
	}
	if s.EventPersonThreshold < 0.01 || s.EventPersonThreshold > 0.99 {
		return errors.New("eventPersonThreshold must be between 0.01 and 0.99")
	}
	if s.OverlayPersonThreshold < 0.01 || s.OverlayPersonThreshold > 0.99 {
		return errors.New("overlayPersonThreshold must be between 0.01 and 0.99")
	}
	if len(s.DetectorClasses) == 0 {
		return errors.New("detectorClasses must not be empty")
	}
	if len(s.DetectorClasses) > 20 {
		return errors.New("detectorClasses supports at most 20 classes")
	}
	seenClasses := map[string]bool{}
	for _, name := range s.DetectorClasses {
		if !cocoClassSet[name] {
			return fmt.Errorf("unknown detector class: %q", name)
		}
		if seenClasses[name] {
			return fmt.Errorf("duplicate detector class: %q", name)
		}
		seenClasses[name] = true
	}
	if s.EventRetentionHours < 1 || s.EventRetentionHours > 8760 {
		return errors.New("eventRetentionHours must be between 1 and 8760")
	}
	if s.MotionMaxEvents < 1 || s.MotionMaxEvents > 10000 {
		return errors.New("motionMaxEvents must be between 1 and 10000")
	}
	if s.EventMaxMediaMB < 1 || s.EventMaxMediaMB > 100000 {
		return errors.New("eventMaxMediaMB must be between 1 and 100000")
	}
	if s.EventMinFreeMB < 0 || s.EventMinFreeMB > 100000 {
		return errors.New("eventMinFreeMB must be between 0 and 100000")
	}
	if len(s.IgnoreRegions) > 64 {
		return errors.New("ignoreRegions supports at most 64 regions")
	}
	if len(s.Zones) > 64 {
		return errors.New("zones supports at most 64 regions")
	}
	if s.PostureBaseline != nil {
		if len(s.PostureBaseline.Others) > maxOtherBaselines {
			return fmt.Errorf("postureBaseline supports at most %d others", maxOtherBaselines)
		}
		for _, baseline := range append([]postureBaseline{*s.PostureBaseline}, s.PostureBaseline.Others...) {
			if err := baseline.validate(); err != nil {
				return err
			}
		}
	}
	for i, region := range s.IgnoreRegions {
		if err := validateRect(region.X1, region.Y1, region.X2, region.Y2); err != nil {
			return fmt.Errorf("ignoreRegions[%d]: %w", i, err)
		}
	}
	for i, zone := range s.Zones {
		if strings.TrimSpace(zone.Name) == "" {
			return fmt.Errorf("zones[%d]: name must not be empty", i)
		}
		if err := validateRect(zone.X1, zone.Y1, zone.X2, zone.Y2); err != nil {
			return fmt.Errorf("zones[%d]: %w", i, err)
		}
	}
	return nil
}

func validateRect(x1, y1, x2, y2 float64) error {
	if x1 < 0 || y1 < 0 || x2 > 1 || y2 > 1 || x1 >= x2 || y1 >= y2 {
		return errors.New("rectangle must be normalized 0..1 with x1<x2 and y1<y2")
	}
	return nil
}

func applySettingsToConfig(cfg *Config, s runtimeSettings) {
	cfg.MotionThreshold = s.MotionThreshold
	cfg.MotionPixelDelta = s.MotionPixelDelta
	cfg.MotionMinBlobCells = s.MotionMinBlobCells
	cfg.MotionIntervalMs = s.MotionIntervalMs
	cfg.MotionCooldownSeconds = s.MotionCooldownSeconds
	cfg.MotionWindowFrames = s.MotionWindowFrames
	cfg.MotionBurstFrames = s.MotionBurstFrames
	cfg.MotionBurstWindowMs = s.MotionBurstWindowMs
	cfg.EventPersonThreshold = s.EventPersonThreshold
	cfg.OverlayPersonThreshold = s.OverlayPersonThreshold
	cfg.DetectorClasses = append([]string(nil), s.DetectorClasses...)
	cfg.EventRetentionHours = s.EventRetentionHours
	cfg.MotionMaxEvents = s.MotionMaxEvents
	cfg.EventMaxMediaMB = s.EventMaxMediaMB
	cfg.EventMinFreeMB = s.EventMinFreeMB
	cfg.StoreEventSnapshots = s.StoreEventSnapshots
	cfg.IgnoreRegions = append([]regionRect(nil), s.IgnoreRegions...)
	cfg.Zones = append([]zoneRegion(nil), s.Zones...)
	cfg.InsightPresenceEnabled = s.InsightPresenceEnabled
	cfg.InsightPostureEnabled = s.InsightPostureEnabled
	cfg.InsightGestureEnabled = s.InsightGestureEnabled
	cfg.InsightRestEnabled = s.InsightRestEnabled
	cfg.PostureBaseline = copyPostureBaseline(s.PostureBaseline)
}

func loadSettingsFile(path string, defaults runtimeSettings) (runtimeSettings, bool, error) {
	if path == "" {
		return runtimeSettings{}, false, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return runtimeSettings{}, false, nil
		}
		return runtimeSettings{}, false, err
	}
	// Unmarshal over defaults so settings files from older versions inherit
	// newly added fields instead of failing validation with zero values.
	settings := defaults
	if err := json.Unmarshal(data, &settings); err != nil {
		return runtimeSettings{}, false, fmt.Errorf("parse settings: %w", err)
	}
	if settings.IgnoreRegions == nil {
		settings.IgnoreRegions = []regionRect{}
	}
	if settings.Zones == nil {
		settings.Zones = []zoneRegion{}
	}
	if len(settings.DetectorClasses) == 0 {
		settings.DetectorClasses = defaultDetectorClasses()
	}
	if err := validateSettings(&settings); err != nil {
		return runtimeSettings{}, false, err
	}
	return settings, true, nil
}

func saveSettingsFile(path string, settings runtimeSettings) error {
	if path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil && filepath.Dir(path) != "." {
		return err
	}
	data, err := json.MarshalIndent(settings, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, append(data, '\n'))
}

func (a *App) handleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, settingsFromConfig(a.configSnapshot()))
	case http.MethodPost:
		if !requireMutation(w, r) {
			return
		}
		a.settingsMu.Lock()
		defer a.settingsMu.Unlock()
		cfg := a.configSnapshot()
		var settings runtimeSettings
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10))
		if err := decoder.Decode(&settings); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid settings JSON"})
			return
		}
		if settings.PostureBaseline == nil {
			// The settings form does not carry the calibration; keep it.
			settings.PostureBaseline = copyPostureBaseline(cfg.PostureBaseline)
		}
		// The page has no editor for these; an empty list still clears them.
		if settings.IgnoreRegions == nil {
			settings.IgnoreRegions = append([]regionRect{}, cfg.IgnoreRegions...)
		}
		if settings.Zones == nil {
			settings.Zones = append([]zoneRegion{}, cfg.Zones...)
		}
		if len(settings.DetectorClasses) == 0 {
			settings.DetectorClasses = defaultDetectorClasses()
		}
		if err := validateSettings(&settings); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		if err := saveSettingsFile(cfg.SettingsFile, settings); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "save settings: " + err.Error()})
			return
		}
		a.cfgMu.Lock()
		applySettingsToConfig(&a.cfg, settings)
		updated := a.cfg
		a.cfgMu.Unlock()
		before := settingsFromConfig(cfg)
		before.StoreEventSnapshots = settings.StoreEventSnapshots
		if reflect.DeepEqual(before, settingsFromConfig(updated)) {
			// Only picture saving changed; keep the running checks going.
			a.motion.SetStoreSnapshots(settings.StoreEventSnapshots)
			log.Printf("settings: save pictures=%v", settings.StoreEventSnapshots)
			writeJSON(w, http.StatusOK, settingsFromConfig(updated))
			return
		}
		a.motion.UpdateSettings(updated)
		a.exercise.UpdateRetention(updated.EventRetentionHours)
		a.overlay.SetDetection(settings.OverlayPersonThreshold, settings.DetectorClasses)
		a.insights.UpdateSettings(updated)
		log.Printf("settings: updated (motion threshold=%.3f event threshold=%.2f overlay threshold=%.2f classes=%s retention=%dh maxEvents=%d maxMedia=%dMB ignore=%d zones=%d insights=%v/%v/%v/%v)",
			settings.MotionThreshold, settings.EventPersonThreshold, settings.OverlayPersonThreshold,
			strings.Join(settings.DetectorClasses, ","),
			settings.EventRetentionHours, settings.MotionMaxEvents, settings.EventMaxMediaMB,
			len(settings.IgnoreRegions), len(settings.Zones),
			settings.InsightPresenceEnabled, settings.InsightPostureEnabled, settings.InsightGestureEnabled, settings.InsightRestEnabled)
		writeJSON(w, http.StatusOK, settingsFromConfig(updated))
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

// updateInsightSettings persists only the vision-insight toggles using the
// current saved runtime settings as the base, so changing an insight toggle
// never resets unrelated motion/zone settings from the settings form.
func (a *App) updateInsightSettings(presence, posture, gesture, rest bool) (Config, error) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	cfg := a.configSnapshot()
	settings := settingsFromConfig(cfg)
	settings.InsightPresenceEnabled = presence
	settings.InsightPostureEnabled = posture
	settings.InsightGestureEnabled = gesture
	settings.InsightRestEnabled = rest
	if err := validateSettings(&settings); err != nil {
		return Config{}, err
	}
	if err := saveSettingsFile(cfg.SettingsFile, settings); err != nil {
		return Config{}, fmt.Errorf("save settings: %w", err)
	}
	a.cfgMu.Lock()
	applySettingsToConfig(&a.cfg, settings)
	updated := a.cfg
	a.cfgMu.Unlock()
	a.insights.UpdateSettings(updated)
	return updated, nil
}

// setPostureBaseline persists the calibrated upright posture reference so it
// survives a restart; the running checks use it at once.
func (a *App) setPostureBaseline(baseline *postureBaseline) (Config, error) {
	return a.updatePostureBaseline(func(*postureBaseline) *postureBaseline { return baseline })
}

func (a *App) updatePostureBaseline(change func(saved *postureBaseline) *postureBaseline) (Config, error) {
	a.settingsMu.Lock()
	defer a.settingsMu.Unlock()
	cfg := a.configSnapshot()
	settings := settingsFromConfig(cfg)
	settings.PostureBaseline = copyPostureBaseline(change(cfg.PostureBaseline))
	if err := validateSettings(&settings); err != nil {
		return Config{}, err
	}
	if err := saveSettingsFile(cfg.SettingsFile, settings); err != nil {
		return Config{}, fmt.Errorf("save settings: %w", err)
	}
	a.cfgMu.Lock()
	applySettingsToConfig(&a.cfg, settings)
	updated := a.cfg
	a.cfgMu.Unlock()
	a.insights.SetPostureBaseline(updated.PostureBaseline)
	return updated, nil
}
