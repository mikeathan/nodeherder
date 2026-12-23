package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type restreamerStatus struct {
	Reachable bool     `json:"reachable"`
	Error     string   `json:"error,omitempty"`
	Sources   []string `json:"sources,omitempty"`
}

type detectorStatus struct {
	Reachable bool    `json:"reachable"`
	Model     string  `json:"model,omitempty"`
	License   string  `json:"license,omitempty"`
	Threshold float64 `json:"threshold,omitempty"`
	Error     string  `json:"error,omitempty"`
}

type stackStatus struct {
	Restreamer      restreamerStatus `json:"restreamer"`
	Detector        detectorStatus   `json:"detector"`
	MotionRunning   bool             `json:"motionRunning"`
	InsightsRunning bool             `json:"insightsRunning"`
}

func (a *App) handleStackStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.stackStatus())
}

func (a *App) stackStatus() stackStatus {
	cfg := a.configSnapshot()
	return stackStatus{
		Restreamer:      restreamerStatusFor(cfg.RestreamerURL),
		Detector:        detectorStatusFor(cfg.DetectorURL),
		MotionRunning:   a.motion.Status().Running,
		InsightsRunning: a.insights.Status().Running,
	}
}

func detectorStatusFor(detectorURL string) detectorStatus {
	client := &http.Client{Timeout: 2 * time.Second}
	resp, err := client.Get(strings.TrimRight(detectorURL, "/") + "/healthz")
	if err != nil {
		return detectorStatus{Reachable: false, Error: "person detector unreachable"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return detectorStatus{Reachable: false, Error: fmt.Sprintf("person detector returned HTTP %d", resp.StatusCode)}
	}
	var health struct {
		Model     string  `json:"model"`
		License   string  `json:"license"`
		Threshold float64 `json:"threshold"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&health); err != nil {
		return detectorStatus{Reachable: false, Error: "person detector returned invalid status"}
	}
	return detectorStatus{
		Reachable: true,
		Model:     health.Model,
		License:   health.License,
		Threshold: health.Threshold,
	}
}

func restreamerStatusFor(restreamerURL string) restreamerStatus {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(strings.TrimRight(restreamerURL, "/") + "/api/streams")
	if err != nil {
		return restreamerStatus{Reachable: false, Error: "restreamer unreachable"}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return restreamerStatus{Reachable: false, Error: fmt.Sprintf("restreamer returned HTTP %d", resp.StatusCode)}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 512<<10))
	if err != nil {
		return restreamerStatus{Reachable: false, Error: "read restreamer status failed"}
	}
	// Only return source names; never pass through producer URLs or config.
	var streams map[string]json.RawMessage
	if err := json.Unmarshal(body, &streams); err != nil {
		return restreamerStatus{Reachable: false, Error: "restreamer returned invalid status"}
	}
	sources := make([]string, 0, len(streams))
	for name := range streams {
		sources = append(sources, name)
	}
	sort.Strings(sources)
	return restreamerStatus{Reachable: true, Sources: sources}
}

func (a *App) handleStackStart(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	cfg := a.configSnapshot()
	if !cfg.hasCredentials() {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "camera credentials are not configured"})
		return
	}
	a.restreamerMu.Lock()
	defer a.restreamerMu.Unlock()
	log.Printf("stack: starting vision stack")
	if err := runRestreamerQuiet(cfg, "up", true, 4*time.Minute); err != nil {
		log.Printf("stack: start failed: %s", redactSecrets(err.Error()))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	deadline := time.Now().Add(15 * time.Second)
	status := a.stackStatus()
	for (!status.Restreamer.Reachable || !status.Detector.Reachable) && time.Now().Before(deadline) {
		time.Sleep(250 * time.Millisecond)
		status = a.stackStatus()
	}
	if status.Restreamer.Reachable && status.Detector.Reachable {
		if err := a.motion.Start(); err != nil {
			log.Printf("stack: could not start motion detection: %s", redactSecrets(err.Error()))
		} else {
			log.Printf("stack: motion detection auto-started with stack")
		}
		a.insights.Start()
	}
	status = a.stackStatus()
	log.Printf("stack: started go2rtc=%v detector=%v motion=%v insights=%v", status.Restreamer.Reachable, status.Detector.Reachable, status.MotionRunning, status.InsightsRunning)
	writeJSON(w, http.StatusOK, status)
}

func (a *App) handleStackStop(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	a.restreamerMu.Lock()
	defer a.restreamerMu.Unlock()
	a.exercise.Stop()
	a.insights.Stop()
	a.motion.Stop()
	a.overlay.Disable()
	log.Printf("stack: stopping vision stack (exercise, insights, motion detection and live overlay stopped)")
	if err := runRestreamerQuiet(Config{}, "down", false, 30*time.Second); err != nil {
		log.Printf("stack: stop failed: %s", redactSecrets(err.Error()))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, a.stackStatus())
}

func collectStackLogs(timeout time.Duration) (string, error) {
	composeFile := filepath.Join("vision", "docker-compose.yml")
	if !fileExists(composeFile) {
		return "", fmt.Errorf("%s not found; run from experiments/camera-lab", composeFile)
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", "compose", "-f", composeFile, "logs", "--tail=200", "--no-color")
	output, err := cmd.CombinedOutput()
	if err != nil && len(output) == 0 {
		return "", err
	}
	return strings.TrimSpace(string(output)), nil
}

func runRestreamerQuiet(cfg Config, action string, includeCreds bool, timeout time.Duration) error {
	args, err := restreamerComposeArgs(action)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "docker", args...)
	cmd.Env = restreamerEnv(cfg, includeCreds)
	output, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	detail := strings.TrimSpace(redactSecrets(string(output)))
	if detail == "" {
		return err
	}
	if len(detail) > 400 {
		detail = detail[:400] + "…"
	}
	return errors.New(detail)
}

// handleRestreamerAsset exposes only the static player files and WebSocket
// needed for playback. go2rtc's config/API endpoints stay unreachable through
// the lab proxy.
func (a *App) handleRestreamerAsset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	switch r.URL.Path {
	case "/restreamer/stream.html",
		"/restreamer/video-stream.js",
		"/restreamer/video-rtc.js",
		"/restreamer/api/ws":
		a.restreamerProxy.ServeHTTP(w, r)
	default:
		http.NotFound(w, r)
	}
}

func runRestreamerCommand(cfg Config, action string) error {
	if action == "" {
		action = "up"
	}
	args, err := restreamerComposeArgs(action)
	if err != nil {
		return err
	}
	if (action == "up" || action == "start") && !cfg.hasCredentials() {
		return errors.New("camera credentials missing; set CAMERA_USER/CAMERA_PASSWORD or run 'go run . encrypt'")
	}

	if action == "logs" {
		cmd := exec.Command("docker", args...)
		cmd.Stdin = os.Stdin
		cmd.Env = os.Environ()
		output, err := cmd.CombinedOutput()
		fmt.Fprint(os.Stderr, redactSecrets(string(output)))
		return err
	}

	cmd := exec.Command("docker", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	cmd.Stdin = os.Stdin
	cmd.Env = restreamerEnv(cfg, action == "up" || action == "start")
	if err := cmd.Run(); err != nil {
		return err
	}
	if action == "up" || action == "start" {
		fmt.Fprintln(os.Stderr, "Restreamer started. Use the H.264 preview in the camera-lab page.")
	}
	return nil
}

func restreamerComposeArgs(action string) ([]string, error) {
	switch action {
	case "up", "start", "down", "stop", "status", "logs":
	default:
		return nil, errors.New("usage: go run . restreamer [up|down|status|logs]")
	}
	composeFile := filepath.Join("vision", "docker-compose.yml")
	if !fileExists(composeFile) {
		return nil, fmt.Errorf("%s not found; run from experiments/camera-lab", composeFile)
	}
	args := []string{"compose", "-f", composeFile}
	switch action {
	case "up", "start":
		args = append(args, "up", "-d", "--remove-orphans")
	case "down", "stop":
		args = append(args, "down")
	case "status":
		args = append(args, "ps")
	case "logs":
		args = append(args, "logs", "--tail=100")
	}
	return args, nil
}

func restreamerEnv(cfg Config, includeCreds bool) []string {
	env := os.Environ()
	if !includeCreds {
		return env
	}
	port := os.Getenv("RESTREAMER_PORT")
	if port == "" {
		if parsed, err := parseURLPort(cfg.RestreamerURL); err == nil {
			port = parsed
		}
	}
	encodedUser, encodedPassword := encodeRTSPUserInfo(cfg.User, cfg.Password)
	env = setEnv(env, "CAMERA_HOST", cfg.CameraHost)
	env = setEnv(env, "CAMERA_RTSP_PORT", fmt.Sprintf("%d", cfg.RTSPPort))
	env = setEnv(env, "CAMERA_USER", encodedUser)
	env = setEnv(env, "CAMERA_PASSWORD", encodedPassword)
	if port != "" {
		env = setEnv(env, "RESTREAMER_PORT", port)
	}
	detectorPort := os.Getenv("DETECTOR_PORT")
	if detectorPort == "" {
		if parsed, err := parseURLPort(cfg.DetectorURL); err == nil {
			detectorPort = parsed
		}
	}
	if detectorPort != "" {
		env = setEnv(env, "DETECTOR_PORT", detectorPort)
	}
	return env
}

func encodeRTSPUserInfo(user, password string) (string, string) {
	encoded := url.UserPassword(user, password).String()
	user, password, ok := strings.Cut(encoded, ":")
	if !ok {
		return encoded, ""
	}
	return user, password
}

func setEnv(env []string, key, value string) []string {
	prefix := key + "="
	filtered := env[:0]
	for _, entry := range env {
		if !strings.HasPrefix(entry, prefix) {
			filtered = append(filtered, entry)
		}
	}
	return append(filtered, prefix+value)
}

func parseURLPort(raw string) (string, error) {
	index := strings.LastIndex(raw, ":")
	if index < 0 || index == len(raw)-1 {
		return "", errors.New("no port in URL")
	}
	port := strings.TrimRight(raw[index+1:], "/")
	for _, ch := range port {
		if ch < '0' || ch > '9' {
			return "", errors.New("invalid port")
		}
	}
	return port, nil
}
