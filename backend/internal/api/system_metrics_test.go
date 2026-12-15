package api_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"node-herder/internal/api"
	"node-herder/internal/systemhealth"
)

func TestPrometheusMetricsHandlerServesTextExposition(t *testing.T) {
	collector := systemhealth.NewCollector(systemhealth.Sources{
		MQTT: func() systemhealth.MQTTTelemetry {
			return systemhealth.MQTTTelemetry{Connected: true, BridgeState: "online"}
		},
		Lanes: func() systemhealth.LanesStatus { return systemhealth.LanesStatus{Busy: 2, Capacity: 100} },
	}, "1.2.3", time.Now().Add(-time.Minute))
	handler := api.NewPrometheusMetricsHandler(collector)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d", w.Code)
	}
	if got := w.Header().Get("Content-Type"); got != api.PrometheusMetricsContentType {
		t.Fatalf("Content-Type = %q, want %q", got, api.PrometheusMetricsContentType)
	}
	if got := w.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q, want no-store", got)
	}
	body := w.Body.String()
	if !strings.Contains(body, `nodeherder_info{version="1.2.3"} 1`) || !strings.Contains(body, "nodeherder_mqtt_connected 1") {
		t.Fatalf("unexpected exposition:\n%s", body)
	}
}

func TestPrometheusMetricsHandlerUnavailable(t *testing.T) {
	handler := api.NewPrometheusMetricsHandler(nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", w.Code)
	}
}
