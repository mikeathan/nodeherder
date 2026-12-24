package main

import (
	"bufio"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	CameraHost              string
	CameraID                string
	CameraName              string
	RTSPPort                int
	RTSPPaths               []string
	ONVIFPorts              []int
	ListenAddr              string
	RestreamerURL           string
	DetectorURL             string
	MotionStreamPath        string
	MotionIntervalMs        int
	MotionThreshold         float64
	MotionPixelDelta        int
	MotionMinBlobCells      int // smallest connected change that triggers; 0 disables
	MotionCooldownSeconds   int
	MotionMaxEvents         int
	MotionBurstFrames       int
	MotionBurstWindowMs     int
	MotionWindowFrames      int
	EventPersonThreshold    float64
	OverlayPersonThreshold  float64
	DetectorClasses         []string
	IgnoreRegions           []regionRect
	Zones                   []zoneRegion
	EventDataDir            string
	EventRetentionHours     int
	EventMaxMediaMB         int
	EventMinFreeMB          int
	StoreEventSnapshots     bool
	EventCleanupIntervalMin int
	StopStackOnExit         bool
	ExerciseFPS             int
	InsightFPS              int
	ExerciseMaxSeconds      int
	ExerciseRetentionDays   int // 0 keeps workouts up to maxExerciseSessions
	InsightPresenceEnabled  bool
	InsightPostureEnabled   bool
	InsightGestureEnabled   bool
	InsightRestEnabled      bool
	PostureBaseline         *postureBaseline
	SettingsFile            string
	PTZEnabled              bool
	CameraViewFile          string // normal view; empty keeps it in memory
	SignalsFile             string // camera signal settings; empty keeps them in memory
	ONVIFEventSource        string // first mode, until one is chosen on the page
	ONVIFCallbackAddr       string // local address for camera notifications; empty selects it
	TLSCertFile             string
	TLSKeyFile              string
	User                    string
	Password                string
	LabPassword             passwordHash // opens the web page
}

func loadConfig() Config {
	loadDotEnv(".env")

	cfg := Config{
		RTSPPort:                envInt("CAMERA_RTSP_PORT", 554),
		RTSPPaths:               envPaths("CAMERA_RTSP_PATHS", []string{"/stream1", "/stream2"}),
		ONVIFPorts:              envPorts("CAMERA_ONVIF_PORTS", []int{2020, 443}),
		ListenAddr:              envOrDefault("LISTEN_ADDR", "127.0.0.1:8787"),
		RestreamerURL:           envOrDefault("RESTREAMER_URL", "http://127.0.0.1:1984"),
		DetectorURL:             envOrDefault("DETECTOR_URL", "http://127.0.0.1:8095"),
		MotionStreamPath:        envOrDefault("MOTION_STREAM_PATH", "/stream8"),
		MotionIntervalMs:        envInt("MOTION_INTERVAL_MS", 1000),
		MotionThreshold:         envFloat("MOTION_THRESHOLD", 0.03),
		MotionPixelDelta:        envInt("MOTION_PIXEL_DELTA", 25),
		MotionMinBlobCells:      envIntOrZero("MOTION_MIN_BLOB_CELLS", 8),
		MotionCooldownSeconds:   envInt("MOTION_COOLDOWN_SECONDS", 10),
		MotionMaxEvents:         envInt("MOTION_MAX_EVENTS", 200),
		MotionBurstFrames:       envInt("MOTION_BURST_FRAMES", 3),
		MotionBurstWindowMs:     envInt("MOTION_BURST_WINDOW_MS", 3500),
		MotionWindowFrames:      envInt("MOTION_WINDOW_FRAMES", 4),
		EventPersonThreshold:    envFloat("EVENT_PERSON_THRESHOLD", 0.40),
		OverlayPersonThreshold:  envFloat("OVERLAY_PERSON_THRESHOLD", 0.45),
		DetectorClasses:         envDetectorClasses("DETECTOR_CLASSES"),
		EventDataDir:            envOrDefault("EVENT_DATA_DIR", "data"),
		EventRetentionHours:     envInt("EVENT_RETENTION_HOURS", 72),
		EventMaxMediaMB:         envInt("EVENT_MAX_MEDIA_MB", 100),
		EventMinFreeMB:          envIntOrZero("EVENT_MIN_FREE_MB", 500),
		StoreEventSnapshots:     envBool("STORE_EVENT_SNAPSHOTS", false),
		EventCleanupIntervalMin: envInt("EVENT_CLEANUP_INTERVAL_MIN", 10),
		StopStackOnExit:         envBool("STOP_STACK_ON_EXIT", true),
		ExerciseFPS:             envInt("EXERCISE_FPS", 8),
		InsightFPS:              envInt("INSIGHT_FPS", 6),
		ExerciseMaxSeconds:      envInt("EXERCISE_MAX_SECONDS", 600),
		ExerciseRetentionDays:   envIntOrZero("EXERCISE_RETENTION_DAYS", 365),
		InsightPresenceEnabled:  envBool("INSIGHT_PRESENCE_ENABLED", false),
		InsightPostureEnabled:   envBool("INSIGHT_POSTURE_ENABLED", false),
		InsightGestureEnabled:   envBool("INSIGHT_GESTURE_ENABLED", false),
		InsightRestEnabled:      envBool("INSIGHT_REST_ENABLED", false),
		SettingsFile:            envOrDefault("LAB_SETTINGS_FILE", "settings.json"),
		PTZEnabled:              envBool("PTZ_ENABLED", false),
		CameraViewFile:          envOrDefault("CAMERA_VIEW_FILE", "camera-view.json"),
		SignalsFile:             envOrDefault("CAMERA_SIGNALS_FILE", "camera-signals.json"),
		ONVIFEventSource:        envOrDefault("ONVIF_EVENT_SOURCE", modePixel),
		ONVIFCallbackAddr:       os.Getenv("ONVIF_CALLBACK_ADDR"),
		TLSCertFile:             os.Getenv("TLS_CERT_FILE"),
		TLSKeyFile:              os.Getenv("TLS_KEY_FILE"),
	}
	cfg.setCameraHost(envOrDefault("CAMERA_HOST", "192.168.50.169"))
	return cfg
}

// setCameraHost also derives the default ID and name shown on events.
func (c *Config) setCameraHost(host string) {
	c.CameraHost = host
	c.CameraID = envOrDefault("CAMERA_ID", "camera-"+strings.ReplaceAll(host, ".", "-"))
	c.CameraName = envOrDefault("CAMERA_NAME", host)
}

func (c Config) hasCredentials() bool {
	return c.User != "" && c.Password != ""
}

func loadDotEnv(path string) {
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		value = strings.Trim(value, `"'`)
		if key == "" {
			continue
		}
		if _, exists := os.LookupEnv(key); !exists {
			_ = os.Setenv(key, value)
		}
	}
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envInt(key string, fallback int) int {
	value, err := strconv.Atoi(os.Getenv(key))
	if err != nil || value <= 0 {
		return fallback
	}
	return value
}

// envIntOrZero is envInt for settings where an explicit 0 means "off".
func envIntOrZero(key string, fallback int) int {
	if strings.TrimSpace(os.Getenv(key)) == "0" {
		return 0
	}
	return envInt(key, fallback)
}

func envBool(key string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(key)))
	if value == "" {
		return fallback
	}
	switch value {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}

func envFloat(key string, fallback float64) float64 {
	value, err := strconv.ParseFloat(os.Getenv(key), 64)
	if err != nil {
		return fallback
	}
	return value
}

func envPorts(key string, fallback []int) []int {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	var ports []int
	for _, part := range strings.Split(raw, ",") {
		port, err := strconv.Atoi(strings.TrimSpace(part))
		if err == nil && port > 0 && port < 65536 {
			ports = append(ports, port)
		}
	}
	if len(ports) == 0 {
		return fallback
	}
	return ports
}

func envPaths(key string, fallback []string) []string {
	raw := strings.TrimSpace(os.Getenv(key))
	if raw == "" {
		return fallback
	}
	var paths []string
	for _, part := range strings.Split(raw, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.HasPrefix(part, "/") {
			part = "/" + part
		}
		paths = append(paths, part)
	}
	if len(paths) == 0 {
		return fallback
	}
	return paths
}
