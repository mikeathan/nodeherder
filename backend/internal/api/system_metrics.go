package api

import (
	"io"
	"net/http"
	"time"

	"node-herder/internal/systemhealth"
)

// PrometheusMetricsContentType is the Prometheus text exposition content type.
const PrometheusMetricsContentType = "text/plain; version=0.0.4; charset=utf-8"

// NewPrometheusMetricsHandler serves the bounded operational health snapshot in
// Prometheus text exposition format. The route is protected by the standard auth
// middleware; no household values, device names, topics or raw errors are exposed.
func NewPrometheusMetricsHandler(collector *systemhealth.Collector) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if collector == nil {
			http.Error(w, "System health is unavailable", http.StatusServiceUnavailable)
			return
		}
		w.Header().Set("Content-Type", PrometheusMetricsContentType)
		w.Header().Set("Cache-Control", "no-store")
		_, _ = io.WriteString(w, systemhealth.Prometheus(collector.Snapshot(time.Now())))
	})
}
