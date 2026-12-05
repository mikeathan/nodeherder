package api

import (
	"encoding/json"
	"net/http"
	"node-herder/internal/systemhealth"
	"time"
)

// NewSystemHealthHandler returns the aggregate health snapshot. The route is
// authenticated; this handler only serializes the read-only snapshot and never
// exposes raw source errors or household values.
func NewSystemHealthHandler(collector *systemhealth.Collector) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(collector.Snapshot(time.Now()))
	})
}
