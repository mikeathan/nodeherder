package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"node-herder/internal/api"
	"node-herder/internal/systemhealth"
)

func TestSystemHealthHandlerReturnsAggregateSnapshot(t *testing.T) {
	now := time.Now()
	collector := systemhealth.NewCollector(systemhealth.Sources{
		MQTT: func() systemhealth.MQTTTelemetry {
			return systemhealth.MQTTTelemetry{Connected: true, BridgeState: "online"}
		},
	}, "1.2.3", now.Add(-time.Minute))
	handler := api.NewSystemHealthHandler(collector)

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/system/health", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	var body systemhealth.Snapshot
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Status != systemhealth.StateOK || body.Version != "1.2.3" {
		t.Fatalf("body = %+v", body)
	}
	if body.UptimeSeconds != 60 {
		t.Fatalf("uptime = %d, want 60", body.UptimeSeconds)
	}
}
