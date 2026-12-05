package api

import (
	"io"
	"net/http"
	"node-herder/internal/systemhealth"
	"time"
)

// healthStatus writes the fixed public probe body. These routes intentionally expose no
// version, uptime, component detail, device data or raw errors (NH-03).
func healthStatus(w http.ResponseWriter, status string, code int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_, _ = io.WriteString(w, `{"status":"`+status+`"}`)
}

// NewLivenessHandler reports that the process is serving HTTP. It reads no request
// state and does not touch the broker or storage.
func NewLivenessHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		healthStatus(w, "ok", http.StatusOK)
	})
}

// NewReadinessHandler reports whether the broker link is connected. Optional
// integrations and counters intentionally do not affect readiness (NH-06), because
// they must not become container dependencies.
func NewReadinessHandler(collector *systemhealth.Collector) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		state := systemhealth.MQTTUnknown
		if collector != nil {
			state = collector.MQTTState(time.Now())
		}
		switch state {
		case systemhealth.MQTTConnected:
			healthStatus(w, "ok", http.StatusOK)
		case systemhealth.MQTTDisconnected:
			healthStatus(w, "degraded", http.StatusServiceUnavailable)
		default:
			healthStatus(w, "unknown", http.StatusServiceUnavailable)
		}
	})
}
