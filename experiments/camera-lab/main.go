package main

import (
	"bufio"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed index.html login.html
var webFiles embed.FS

type App struct {
	cfgMu           sync.RWMutex
	settingsMu      sync.Mutex
	metricsMu       sync.Mutex
	cfg             Config
	metricsCache    metricsResponse
	metricsCacheAt  time.Time
	onvif           *onvifClient
	live            *liveManager
	pose            *poseGateway
	motion          *motionDetector
	overlay         *liveOverlay
	exercise        *exerciseManager
	insights        *insightManager
	signals         *cameraSignals
	onvifEvents     *onvifEventManager
	view            *cameraView
	ptz             *ptzManager
	metrics         *metricsTracker
	docker          *dockerStats // guarded by metricsMu
	restreamerProxy http.Handler
	restreamerMu    sync.Mutex
	mu              sync.Mutex
	snapURI         map[string]snapshotEntry
}

type snapshotEntry struct {
	snapshotURI string
	streamPath  string
	encoding    string
	expires     time.Time
}

type TCPResult struct {
	Port  int    `json:"port"`
	Open  bool   `json:"open"`
	Error string `json:"error,omitempty"`
}

type ProbeResult struct {
	Host      string             `json:"host"`
	CheckedAt time.Time          `json:"checkedAt"`
	TCP       []TCPResult        `json:"tcp"`
	RTSP      []RTSPStreamResult `json:"rtsp"`
	ONVIF     ONVIFResult        `json:"onvif"`
}

type ConfigResponse struct {
	Host             string   `json:"host"`
	RTSPPort         int      `json:"rtspPort"`
	RTSPPaths        []string `json:"rtspPaths"`
	ONVIFPorts       []int    `json:"onvifPorts"`
	CredentialsReady bool     `json:"credentialsReady"`
}

func newApp(cfg Config) *App {
	app := &App{
		cfg:     cfg,
		onvif:   newONVIFClient(cfg.User, cfg.Password),
		live:    newLiveManager(cfg),
		metrics: newMetricsTracker(),
		docker:  newDockerStats(dockerSocketPath()),
		snapURI: map[string]snapshotEntry{},
	}
	app.signals = newCameraSignals(cfg.SignalsFile, cfg.ONVIFEventSource, func() []string {
		return app.configSnapshot().DetectorClasses
	})
	app.onvifEvents = newONVIFEventManager(app.configSnapshot, app.signals)
	canTurn := func() bool { return cfg.PTZEnabled || app.signals.Tracking() }
	app.view = newCameraView(cfg.CameraViewFile, canTurn, app.signals.Tracking)
	app.ptz = newPTZManager(app.configSnapshot, app.view, canTurn, func() bool {
		return !app.signals.LastActive().IsZero() && time.Since(app.signals.LastActive()) < signalHold
	})
	activity := newSceneActivity()
	shared := newSharedDetector()
	app.motion = newMotionDetector(cfg, app.live, activity, shared)
	app.overlay = newLiveOverlay(app.live, cfg, shared)
	app.pose = newPoseGateway(cfg, app.live, activity)
	app.pose.stats = shared.stats
	app.exercise = newExerciseManager(cfg, app.pose)
	app.insights = newInsightManager(cfg, app.live, app.pose, activity, shared)
	app.motion.signals, app.motion.view = app.signals, app.view
	app.insights.signals, app.insights.view = app.signals, app.view
	target, err := url.Parse(cfg.RestreamerURL)
	if err != nil {
		app.restreamerProxy = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "invalid restreamer URL"})
		})
	} else {
		proxy := httputil.NewSingleHostReverseProxy(target)
		proxy.ErrorHandler = func(w http.ResponseWriter, r *http.Request, err error) {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": "restreamer unavailable; run 'go run . stack up'"})
		}
		app.restreamerProxy = http.StripPrefix("/restreamer", proxy)
	}
	return app
}

func (a *App) configSnapshot() Config {
	a.cfgMu.RLock()
	defer a.cfgMu.RUnlock()
	return a.cfg
}

func (a *App) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/", a.handleIndex)
	mux.HandleFunc("/api/config", a.handleConfig)
	mux.HandleFunc("/api/probe", a.handleProbe)
	mux.HandleFunc("/api/snapshot", a.handleSnapshot)
	mux.HandleFunc("/api/stream.mjpeg", a.handleStreamMJPEG)
	mux.HandleFunc("/api/stream/status", a.handleStreamStatus)
	mux.HandleFunc("/api/live/overlay", a.handleLiveOverlay)
	mux.HandleFunc("/api/metrics", a.handleMetrics)
	mux.HandleFunc("/api/stack/status", a.handleStackStatus)
	mux.HandleFunc("/api/stack/start", a.handleStackStart)
	mux.HandleFunc("/api/stack/stop", a.handleStackStop)
	mux.HandleFunc("/api/motion/status", a.handleMotionStatus)
	mux.HandleFunc("/api/motion/start", a.handleMotionStart)
	mux.HandleFunc("/api/motion/stop", a.handleMotionStop)
	mux.HandleFunc("/api/events", a.handleEvents)
	mux.HandleFunc("/api/events/snapshot", a.handleEventSnapshot)
	mux.HandleFunc("/api/events/delete", a.handleEventDelete)
	mux.HandleFunc("/api/events/clear", a.handleEventsClear)
	mux.HandleFunc("/api/events/manual", a.handleEventManual)
	mux.HandleFunc("/api/settings", a.handleSettings)
	mux.HandleFunc("/api/camera/signals", a.handleCameraSignals)
	mux.HandleFunc("/api/camera/ptz", a.handlePTZ)
	mux.HandleFunc("/api/insights/status", a.handleInsightsStatus)
	mux.HandleFunc("/api/insights/stream", a.handleInsightsStream)
	mux.HandleFunc("/api/insights/feedback", a.handleInsightsFeedback)
	mux.HandleFunc("/api/insights/settings", a.handleInsightsSettings)
	mux.HandleFunc("/api/insights/calibrate", a.handleInsightsCalibrate)
	mux.HandleFunc("/api/insights/calibrate/reset", a.handleInsightsCalibrateReset)
	mux.HandleFunc("/api/exercise/types", a.handleExerciseTypes)
	mux.HandleFunc("/api/exercise/start", a.handleExerciseStart)
	mux.HandleFunc("/api/exercise/stop", a.handleExerciseStop)
	mux.HandleFunc("/api/exercise/status", a.handleExerciseStatus)
	mux.HandleFunc("/api/exercise/sessions", a.handleExerciseSessions)
	mux.HandleFunc("/api/exercise/sessions/delete", a.handleExerciseSessionDelete)
	mux.HandleFunc("/api/logs", a.handleLogs)
	mux.HandleFunc("/api/stack/logs", a.handleStackLogs)
	mux.HandleFunc("/restreamer/", a.handleRestreamerAsset)
	mux.HandleFunc("/restreamer", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/restreamer/stream.html?src=tapo_sub&mode=mse", http.StatusTemporaryRedirect)
	})
	return a.requireAuth(mux)
}

func (a *App) handleIndex(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	data, err := webFiles.ReadFile("index.html")
	if err != nil {
		http.Error(w, "test page unavailable", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

func (a *App) handleConfig(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	cfg := a.configSnapshot()
	writeJSON(w, http.StatusOK, ConfigResponse{
		Host:             cfg.CameraHost,
		RTSPPort:         cfg.RTSPPort,
		RTSPPaths:        cfg.RTSPPaths,
		ONVIFPorts:       cfg.ONVIFPorts,
		CredentialsReady: cfg.hasCredentials(),
	})
}

func (a *App) handleProbe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.runProbe())
}

func (a *App) runProbe() ProbeResult {
	cfg := a.configSnapshot()
	result := ProbeResult{
		Host:      cfg.CameraHost,
		CheckedAt: time.Now().UTC(),
	}
	ports := append([]int{cfg.RTSPPort}, cfg.ONVIFPorts...)
	tcpCh := make(chan TCPResult, len(ports))
	for _, port := range ports {
		go func(port int) {
			tcpCh <- probeTCP(cfg.CameraHost, port)
		}(port)
	}
	rtspCh := make(chan []RTSPStreamResult, 1)
	go func() {
		results := make([]RTSPStreamResult, len(cfg.RTSPPaths))
		var wg sync.WaitGroup
		for i, path := range cfg.RTSPPaths {
			wg.Add(1)
			go func(i int, path string) {
				defer wg.Done()
				results[i] = probeRTSPStream(cfg.CameraHost, cfg.RTSPPort, path, cfg.User, cfg.Password)
			}(i, path)
		}
		wg.Wait()
		rtspCh <- results
	}()
	onvifCh := make(chan ONVIFResult, 1)
	go func() {
		onvifCh <- a.onvif.probe(cfg.CameraHost, cfg.ONVIFPorts)
	}()

	for range ports {
		result.TCP = append(result.TCP, <-tcpCh)
	}
	result.RTSP = <-rtspCh
	result.ONVIF = <-onvifCh
	a.cacheSnapshotURIs(result.ONVIF)
	return result
}

func (a *App) cacheSnapshotURIs(onvif ONVIFResult) {
	if onvif.Endpoint == "" {
		return
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, profile := range onvif.Profiles {
		entry := snapshotEntry{
			snapshotURI: profile.SnapshotURI,
			encoding:    profile.Encoding,
			expires:     time.Now().Add(5 * time.Minute),
		}
		if parsed, err := url.Parse(profile.StreamURI); err == nil {
			entry.streamPath = parsed.Path
		}
		a.snapURI[profile.Token] = entry
	}
}

func (a *App) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	token := r.URL.Query().Get("profile")
	cfg := a.configSnapshot()
	entry := snapshotEntry{streamPath: cfg.MotionStreamPath, encoding: "JPEG"}
	if token != "" || entry.streamPath == "" {
		var err error
		if entry, err = a.resolveSnapshotEntry(token); err != nil {
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
			return
		}
	}
	if a.masksMisplaced(cfg) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": errMasksMisplaced.Error()})
		return
	}
	var data []byte
	var contentType string
	var err error
	if entry.snapshotURI != "" {
		data, contentType, err = fetchSnapshot(a.onvif, entry.snapshotURI)
	} else {
		path := entry.streamPath
		if !strings.EqualFold(entry.encoding, "JPEG") && !strings.Contains(strings.ToLower(path), "jpeg") && !strings.HasSuffix(path, "stream8") {
			path = a.jpegFallbackPath(token)
		}
		if path == "" {
			err = errString("ONVIF has no snapshot URI and no JPEG RTSP profile is available")
		} else {
			data, err = fetchRTSPJPEG(cfg, path)
			contentType = "image/jpeg"
		}
	}
	if err == nil && a.masksMisplaced(cfg) {
		err = errMasksMisplaced // it turned meanwhile
	}
	if err == nil && len(cfg.IgnoreRegions) > 0 {
		data, err = applyPrivacyMasks(data, cfg.IgnoreRegions)
		contentType = "image/jpeg"
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write(data)
}

var errMasksMisplaced = errors.New("the camera is not at its normal view, so privacy masks would cover the wrong area")

// masksMisplaced reports whether privacy masks are set but do not fit the view.
func (a *App) masksMisplaced(cfg Config) bool {
	return len(cfg.IgnoreRegions) > 0 && !a.view.IsNormal(time.Now())
}

func (a *App) resolveSnapshotEntry(token string) (snapshotEntry, error) {
	a.mu.Lock()
	entry, ok := a.snapURI[token]
	if ok && token != "" && time.Now().Before(entry.expires) {
		a.mu.Unlock()
		return entry, nil
	}
	a.mu.Unlock()
	cfg := a.configSnapshot()
	onvif := a.onvif.probe(cfg.CameraHost, cfg.ONVIFPorts)
	if onvif.Error != "" {
		return snapshotEntry{}, errString("ONVIF probe failed: " + onvif.Error)
	}
	a.cacheSnapshotURIs(onvif)
	a.mu.Lock()
	defer a.mu.Unlock()
	if token != "" {
		if entry, ok := a.snapURI[token]; ok {
			return entry, nil
		}
		return snapshotEntry{}, errString("unknown profile token: " + token)
	}
	for _, entry := range a.snapURI {
		if entry.snapshotURI != "" || strings.EqualFold(entry.encoding, "JPEG") {
			return entry, nil
		}
	}
	return snapshotEntry{}, errString("no snapshot-capable profile found")
}

func (a *App) handleStreamMJPEG(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}
	path, err := a.resolveJPEGPath(r.URL.Query().Get("profile"))
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	frames, unsubscribe := a.live.subscribe(path, 0)
	defer unsubscribe()

	w.Header().Set("Content-Type", "multipart/x-mixed-replace; boundary=frame")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	controller := http.NewResponseController(w)
	for {
		select {
		case <-r.Context().Done():
			return
		case frame := <-frames:
			// A viewer that stopped reading must not keep the camera stream open.
			_ = controller.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if _, err := fmt.Fprintf(w, "--frame\r\nContent-Type: image/jpeg\r\nContent-Length: %d\r\n\r\n", len(frame)); err != nil {
				return
			}
			if _, err := w.Write(frame); err != nil {
				return
			}
			if _, err := w.Write([]byte("\r\n")); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

func (a *App) handleMotionStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, a.motion.Status())
}

func (a *App) handleMotionStart(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	if err := a.motion.Start(); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, a.motion.Status())
}

func (a *App) handleMotionStop(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	a.motion.Stop()
	writeJSON(w, http.StatusOK, a.motion.Status())
}

func (a *App) handleEvents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	status := a.motion.Status()
	// Pollers send the revision they already show and get only the status back
	// while it is current. The start time tells restarts apart.
	revision := fmt.Sprintf("%d-%d", a.metrics.started.UnixMilli(), status.Revision)
	response := map[string]any{"status": status, "revision": revision}
	if r.URL.Query().Get("revision") != revision {
		response["events"] = a.motion.Events()
	}
	writeJSON(w, http.StatusOK, response)
}

func (a *App) handleLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"lines": recentLogs()})
}

func (a *App) handleStackLogs(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	output, err := collectStackLogs(5 * time.Second)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"logs": redactSecrets(err.Error())})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"logs": redactSecrets(output)})
}

func (a *App) handleEventDelete(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	rawIDs := r.URL.Query().Get("ids")
	if rawIDs == "" {
		rawIDs = r.URL.Query().Get("id")
	}
	if rawIDs == "" {
		http.NotFound(w, r)
		return
	}
	ids := make([]int64, 0)
	for _, part := range strings.Split(rawIDs, ",") {
		id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid event id"})
			return
		}
		ids = append(ids, id)
	}
	var deletedIDs []int64
	for _, id := range ids {
		if a.motion.DeleteEvent(id) {
			deletedIDs = append(deletedIDs, id)
		}
	}
	log.Printf("storage: deleted events=%v", deletedIDs)
	writeJSON(w, http.StatusOK, map[string]any{"deleted": len(deletedIDs) > 0, "deletedIDs": deletedIDs})
}

func (a *App) handleEventManual(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	cfg := a.configSnapshot()
	misplacedBefore := a.masksMisplaced(cfg)
	frame, err := fetchRTSPJPEGContext(r.Context(), cfg, cfg.MotionStreamPath)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": redactSecrets(err.Error())})
		return
	}
	_, width, height, err := gridFromJPEG(frame)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	}
	picture := frame
	if misplaced := misplacedBefore || a.masksMisplaced(cfg); misplaced {
		picture = nil
	} else if picture, err = applyPrivacyMasks(frame, cfg.IgnoreRegions); err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error()})
		return
	} else {
		frame = picture
	}
	eventID, detectorEnabled := a.motion.recordEventWithSource(picture, 0, time.Now(), width, height, "manual")
	if picture == nil {
		a.motion.withholdPicture(eventID)
	}
	if detectorEnabled {
		a.motion.schedulePersonDetection(eventID, append([]byte(nil), frame...), nil, false)
	}
	log.Printf("motion: manual event id=%d source=manual size=%dx%d", eventID, width, height)
	writeJSON(w, http.StatusOK, map[string]any{"id": eventID, "detector": detectorEnabled, "snapshotStored": a.motion.hasPicture(eventID)})
}

func (a *App) handleEventsClear(w http.ResponseWriter, r *http.Request) {
	if !requireMutation(w, r) {
		return
	}
	count := a.motion.ClearEvents()
	log.Printf("storage: cleared %d event(s)", count)
	writeJSON(w, http.StatusOK, map[string]any{"cleared": count})
}

func (a *App) handleEventSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	id, err := strconv.ParseInt(r.URL.Query().Get("id"), 10, 64)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	data, ok := a.motion.Snapshot(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	if r.URL.Query().Get("download") == "1" {
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=\"event-%d.jpg\"", id))
	}
	_, _ = w.Write(data)
}

func (a *App) handleStreamStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	path, err := a.resolveJPEGPath(r.URL.Query().Get("profile"))
	if err != nil {
		writeJSON(w, http.StatusOK, liveStatus{State: "error", Error: err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, a.live.status(path))
}

func (a *App) resolveJPEGPath(token string) (string, error) {
	// The analyzers' stream is always JPEG, so previews without a profile share
	// that session instead of probing ONVIF on every request.
	if path := a.configSnapshot().MotionStreamPath; token == "" && path != "" {
		return path, nil
	}
	if _, err := a.resolveSnapshotEntry(token); err != nil {
		return "", err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if token != "" {
		if entry, ok := a.snapURI[token]; ok && strings.EqualFold(entry.encoding, "JPEG") && entry.streamPath != "" {
			return entry.streamPath, nil
		}
	}
	for _, entry := range a.snapURI {
		if strings.EqualFold(entry.encoding, "JPEG") && entry.streamPath != "" {
			return entry.streamPath, nil
		}
	}
	return "", errString("no JPEG RTSP profile available")
}

func (a *App) jpegFallbackPath(selectedToken string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	for token, entry := range a.snapURI {
		if token != selectedToken && strings.EqualFold(entry.encoding, "JPEG") && entry.streamPath != "" {
			return entry.streamPath
		}
	}
	return ""
}

func probeTCP(host string, port int) TCPResult {
	conn, err := dialTCP(host, port)
	if err != nil {
		return TCPResult{Port: port, Error: err.Error()}
	}
	_ = conn.Close()
	return TCPResult{Port: port, Open: true}
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	body, err := json.Marshal(value)
	if err != nil {
		http.Error(w, "encode error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(status)
	_, _ = w.Write(append(redactJSON(body), '\n'))
}

func main() {
	setupLogCapture()
	cfg := loadConfig()
	if len(os.Args) > 1 && os.Args[1] == "setup" {
		if err := runSetup(cfg, bufio.NewReader(os.Stdin)); err != nil {
			log.Fatal(err)
		}
		return
	}
	if len(os.Args) > 1 && (os.Args[1] == "stack" || os.Args[1] == "restreamer") {
		action := ""
		if len(os.Args) > 2 {
			action = os.Args[2]
		}
		if action == "" || action == "up" || action == "start" || action == "logs" {
			if err := loadCredentials(&cfg, action != "logs"); err != nil {
				log.Fatal(err)
			}
		}
		if err := runRestreamerCommand(cfg, action); err != nil {
			log.Fatal(err)
		}
		return
	}
	if err := loadCredentials(&cfg, true); err != nil {
		log.Fatal(err)
	}
	if settings, ok, err := loadSettingsFile(cfg.SettingsFile, settingsFromConfig(cfg)); err != nil {
		log.Fatalf("load settings: %v", err)
	} else if ok {
		applySettingsToConfig(&cfg, settings)
		log.Printf("settings: loaded %s", cfg.SettingsFile)
	}
	app := newApp(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	app.startBackground(ctx)

	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           app.routes(),
		ReadHeaderTimeout: 10 * time.Second,
	}
	scheme := "http"
	useTLS := cfg.TLSCertFile != "" && cfg.TLSKeyFile != ""
	if useTLS {
		scheme = "https"
	} else if cfg.TLSCertFile != "" || cfg.TLSKeyFile != "" {
		log.Fatalf("both TLS_CERT_FILE and TLS_KEY_FILE must be set to enable HTTPS")
	}
	log.Printf("camera-lab listening on %s://%s (camera host %s)", scheme, cfg.ListenAddr, cfg.CameraHost)
	errCh := make(chan error, 1)
	go func() {
		var err error
		if useTLS {
			err = server.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
		} else {
			err = server.ListenAndServe()
		}
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
		errCh <- err
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatal(err)
		}
		return
	case <-ctx.Done():
		log.Printf("camera-lab shutting down")
		app.shutdown(cfg)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = server.Shutdown(shutdownCtx)
		cancel()
	}
}

// resumeWithStack starts analysis when the stack is already up. After a host
// reboot the containers may start later than the app, so it retries for a while.
func (a *App) resumeWithStack(ctx context.Context) {
	for deadline := time.Now().Add(5 * time.Minute); time.Now().Before(deadline); {
		status := a.stackStatus()
		if status.MotionRunning && status.InsightsRunning {
			return
		}
		if status.Restreamer.Reachable && status.Detector.Reachable {
			if !status.MotionRunning {
				if err := a.motion.Start(); err != nil {
					log.Printf("startup: could not resume motion detection: %s", err.Error())
				} else {
					log.Printf("startup: resumed motion detection with already-running stack")
				}
			}
			a.insights.Start()
			return
		}
		if !sleepContext(ctx, 3*time.Second) {
			return
		}
	}
}

func (a *App) startBackground(ctx context.Context) {
	interval := time.Duration(a.configSnapshot().EventCleanupIntervalMin) * time.Minute
	if interval <= 0 {
		interval = 10 * time.Minute
	}
	a.onvifEvents.Start(ctx)
	go a.ptz.Watch(ctx)
	go func() {
		a.resumeWithStack(ctx)
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.motion.CleanupStorage()
				a.exercise.CleanupSessions()
				if status := a.motion.Status(); status.LowDisk {
					log.Printf("storage: low disk warning free=%.1fMB", status.DiskFreeMB)
				}
			}
		}
	}()
}

func (a *App) shutdown(cfg Config) {
	a.exercise.Stop()
	a.insights.Stop()
	a.motion.Stop()
	a.onvifEvents.Stop()
	if err := a.ptz.EndMove(); err != nil {
		log.Printf("shutdown: camera may still turn for up to %s", maxMoveTime)
	}
	a.overlay.Disable()
	a.live.Close()
	if cfg.StopStackOnExit && fileExists("vision/docker-compose.yml") {
		if err := runRestreamerQuiet(Config{}, "down", false, 15*time.Second); err != nil {
			log.Printf("shutdown: stack stop failed: %s", redactSecrets(err.Error()))
		} else {
			log.Printf("shutdown: vision stack stopped")
		}
	}
}

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}
