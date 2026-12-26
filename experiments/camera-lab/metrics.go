package main

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

type appMetrics struct {
	CPUPercent float64 `json:"cpuPercent"`
	RSSMB      float64 `json:"rssMB"`
	Goroutines int     `json:"goroutines"`
	UptimeSecs float64 `json:"uptimeSeconds"`
	WindowSecs float64 `json:"windowSeconds"` // period the CPU value covers
}

type containerMetrics struct {
	Service    string  `json:"service"`
	Name       string  `json:"name"`
	Running    bool    `json:"running"`
	CPUPercent float64 `json:"cpuPercent"`
	MemUsageMB float64 `json:"memUsageMB"`
	MemLimitMB float64 `json:"memLimitMB"`
	MemPercent float64 `json:"memPercent"`
	NetIO      string  `json:"netIO,omitempty"`
	PIDs       string  `json:"pids,omitempty"`
	Error      string  `json:"error,omitempty"`
}

type metricsResponse struct {
	Time       time.Time          `json:"time"`
	App        appMetrics         `json:"app"`
	Containers []containerMetrics `json:"containers"`
	GPU        string             `json:"gpu"`
	// Totals since the start.
	Inferences    map[string]uint64 `json:"inferences"`
	StreamSeconds float64           `json:"streamSeconds"`
}

type metricsTracker struct {
	mu       sync.Mutex
	started  time.Time
	prevCPU  float64
	prevTime time.Time
}

func newMetricsTracker() *metricsTracker {
	now := time.Now()
	// Counting from the start makes the first reading an average, not zero.
	return &metricsTracker{started: now, prevTime: now}
}

func (m *metricsTracker) sample() appMetrics {
	var ru syscall.Rusage
	cpuTotal := 0.0
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err == nil {
		cpuTotal = float64(ru.Utime.Sec+ru.Stime.Sec) + float64(ru.Utime.Usec+ru.Stime.Usec)/1e6
	}
	rssMB := 0.0
	if data, err := readProcSelfStatm(); err == nil && len(data) >= 2 {
		if pages, err := strconv.Atoi(data[1]); err == nil {
			rssMB = float64(pages*os.Getpagesize()) / (1024 * 1024)
		}
	}
	now := time.Now()
	m.mu.Lock()
	window := now.Sub(m.prevTime).Seconds()
	cpuPercent := 0.0
	if !m.prevTime.IsZero() && now.After(m.prevTime) {
		cpuPercent = (cpuTotal - m.prevCPU) / now.Sub(m.prevTime).Seconds() * 100
		if cpuPercent < 0 {
			cpuPercent = 0
		}
	}
	m.prevCPU = cpuTotal
	m.prevTime = now
	value := appMetrics{
		CPUPercent: cpuPercent,
		RSSMB:      rssMB,
		Goroutines: runtime.NumGoroutine(),
		UptimeSecs: now.Sub(m.started).Seconds(),
		WindowSecs: window,
	}
	m.mu.Unlock()
	return value
}

func readProcSelfStatm() ([]string, error) {
	data, err := os.ReadFile("/proc/self/statm")
	if err != nil {
		return nil, err
	}
	return strings.Fields(string(data)), nil
}

func (a *App) handleMetrics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	// Several browser tabs can poll at once; share one reading between them.
	a.metricsMu.Lock()
	defer a.metricsMu.Unlock()
	if !a.metricsCacheAt.IsZero() && time.Since(a.metricsCacheAt) < 10*time.Second {
		writeJSON(w, http.StatusOK, a.metricsCache)
		return
	}
	response := metricsResponse{
		Time:       time.Now().UTC(),
		App:        a.metrics.sample(),
		Containers: a.docker.collect(r.Context()),
		GPU:        "not used (CPU-only ONNX Runtime)",

		Inferences:    a.motion.shared.stats.snapshot(),
		StreamSeconds: a.live.openTime(time.Now()).Seconds(),
	}
	a.metricsCache = response
	a.metricsCacheAt = time.Now()
	writeJSON(w, http.StatusOK, response)
}

var labContainers = []struct {
	service string
	name    string
}{
	{"go2rtc", "nodeherder-camera-lab-go2rtc"},
	{"person-detector", "nodeherder-camera-lab-person-detector"},
}

func collectContainerMetrics() []containerMetrics {
	targets := labContainers
	result := make([]containerMetrics, len(targets))
	for i, target := range targets {
		result[i] = containerMetrics{Service: target.service, Name: target.name}
	}

	// Find which containers are running; docker stats errors for stopped ones.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	psCmd := exec.CommandContext(ctx, "docker", "ps", "--filter", "name=nodeherder-camera-lab", "--format", "{{.Names}}")
	psOut, psErr := psCmd.Output()
	running := map[string]bool{}
	if psErr == nil {
		for _, line := range strings.Split(strings.TrimSpace(string(psOut)), "\n") {
			running[strings.TrimSpace(line)] = true
		}
	}
	var names []string
	for _, target := range targets {
		if running[target.name] {
			names = append(names, target.name)
		}
	}
	if len(names) == 0 {
		for i := range result {
			if psErr != nil {
				result[i].Error = "docker unavailable"
			} else {
				result[i].Error = "not running"
			}
		}
		return result
	}

	statsCtx, statsCancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer statsCancel()
	args := append([]string{"stats", "--no-stream", "--format", "{{json .}}"}, names...)
	statsCmd := exec.CommandContext(statsCtx, "docker", args...)
	statsOut, statsErr := statsCmd.Output()
	statsByName := map[string]containerMetrics{}
	for _, line := range strings.Split(strings.TrimSpace(string(statsOut)), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var raw map[string]any
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			continue
		}
		get := func(key string) string {
			if value, ok := raw[key]; ok {
				return strings.TrimSpace(toString(value))
			}
			return ""
		}
		name := get("Name")
		memUsage, memLimit := parseMemUsage(get("MemUsage"))
		metrics := containerMetrics{
			Name:       name,
			Running:    true,
			CPUPercent: parsePercent(get("CPUPerc")),
			MemUsageMB: memUsage,
			MemLimitMB: memLimit,
			MemPercent: parsePercent(get("MemPerc")),
			NetIO:      get("NetIO"),
			PIDs:       get("PIDs"),
		}
		statsByName[name] = metrics
	}
	for i, target := range targets {
		result[i] = containerMetrics{Service: target.service, Name: target.name}
		if metrics, ok := statsByName[target.name]; ok {
			metrics.Service = target.service
			result[i] = metrics
		} else if !running[target.name] {
			result[i].Error = "not running"
		} else if statsErr != nil {
			result[i].Error = "stats unavailable"
		}
	}
	return result
}

func toString(value any) string {
	switch v := value.(type) {
	case string:
		return v
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	default:
		return ""
	}
}

func parsePercent(value string) float64 {
	value = strings.TrimSuffix(strings.TrimSpace(value), "%")
	parsed, _ := strconv.ParseFloat(value, 64)
	return parsed
}

func parseMemUsage(value string) (float64, float64) {
	parts := strings.Split(value, "/")
	if len(parts) != 2 {
		return 0, 0
	}
	return parseSizeMB(parts[0]), parseSizeMB(parts[1])
}

func parseSizeMB(value string) float64 {
	value = strings.TrimSpace(value)
	var multiplier float64 = 0
	switch {
	case strings.HasSuffix(value, "GiB"):
		multiplier = 1024
		value = strings.TrimSuffix(value, "GiB")
	case strings.HasSuffix(value, "MiB"):
		multiplier = 1
		value = strings.TrimSuffix(value, "MiB")
	case strings.HasSuffix(value, "KiB"):
		multiplier = 1.0 / 1024
		value = strings.TrimSuffix(value, "KiB")
	case strings.HasSuffix(value, "GB"):
		multiplier = 1000
		value = strings.TrimSuffix(value, "GB")
	case strings.HasSuffix(value, "MB"):
		multiplier = 1
		value = strings.TrimSuffix(value, "MB")
	case strings.HasSuffix(value, "kB"):
		multiplier = 1.0 / 1000
		value = strings.TrimSuffix(value, "kB")
	case strings.HasSuffix(value, "B"):
		multiplier = 0 // bytes; handle below
		value = strings.TrimSuffix(value, "B")
	}
	value = strings.TrimSpace(value)
	parsed, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return 0
	}
	if multiplier == 0 {
		return parsed / (1024 * 1024)
	}
	return parsed * multiplier
}
