package api_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"node-herder/internal/api"
	"node-herder/internal/systemhealth"
)

func TestLivenessHandlerReturnsFixedBody(t *testing.T) {
	response := httptest.NewRecorder()
	api.NewLivenessHandler().ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))

	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
	if got := response.Header().Get("Content-Type"); got != "application/json" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := response.Header().Get("Cache-Control"); got != "no-store" {
		t.Fatalf("Cache-Control = %q", got)
	}
	if got := response.Body.String(); got != `{"status":"ok"}` {
		t.Fatalf("body = %q", got)
	}
}

func TestReadinessHandlerFollowsMQTTState(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name       string
		collector  *systemhealth.Collector
		statusCode int
		body       string
	}{
		{
			name: "connected",
			collector: systemhealth.NewCollector(systemhealth.Sources{MQTT: func() systemhealth.MQTTTelemetry {
				return systemhealth.MQTTTelemetry{Connected: true}
			}}, "", now),
			statusCode: http.StatusOK,
			body:       `{"status":"ok"}`,
		},
		{
			name: "disconnected",
			collector: systemhealth.NewCollector(systemhealth.Sources{MQTT: func() systemhealth.MQTTTelemetry {
				return systemhealth.MQTTTelemetry{LastConnectedAt: now.Add(-time.Minute), ConnectAttemptedAt: now.Add(-time.Minute)}
			}}, "", now.Add(-2*time.Minute)),
			statusCode: http.StatusServiceUnavailable,
			body:       `{"status":"degraded"}`,
		},
		{
			name: "startup unknown",
			collector: systemhealth.NewCollector(systemhealth.Sources{MQTT: func() systemhealth.MQTTTelemetry {
				return systemhealth.MQTTTelemetry{ConnectAttemptedAt: now.Add(-time.Second)}
			}}, "", now.Add(-time.Minute)),
			statusCode: http.StatusServiceUnavailable,
			body:       `{"status":"unknown"}`,
		},
		{
			name:       "missing collector",
			collector:  nil,
			statusCode: http.StatusServiceUnavailable,
			body:       `{"status":"unknown"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := httptest.NewRecorder()
			api.NewReadinessHandler(tc.collector).ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))

			if response.Code != tc.statusCode {
				t.Fatalf("status = %d, want %d", response.Code, tc.statusCode)
			}
			if got := response.Body.String(); got != tc.body {
				t.Fatalf("body = %q, want %q", got, tc.body)
			}
			if got := response.Header().Get("Cache-Control"); got != "no-store" {
				t.Fatalf("Cache-Control = %q", got)
			}
		})
	}
}

func TestReadinessRecoversAfterReconnect(t *testing.T) {
	now := time.Now()
	connected := false
	collector := systemhealth.NewCollector(systemhealth.Sources{MQTT: func() systemhealth.MQTTTelemetry {
		if connected {
			return systemhealth.MQTTTelemetry{Connected: true}
		}
		return systemhealth.MQTTTelemetry{LastConnectedAt: now.Add(-time.Minute), ConnectAttemptedAt: now.Add(-time.Minute)}
	}}, "", now.Add(-2*time.Minute))
	handler := api.NewReadinessHandler(collector)

	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusServiceUnavailable {
		t.Fatalf("disconnected status = %d, want 503", response.Code)
	}

	connected = true
	response = httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/readyz", nil))
	if response.Code != http.StatusOK || response.Body.String() != `{"status":"ok"}` {
		t.Fatalf("reconnected status = %d body = %q", response.Code, response.Body.String())
	}
}

func TestHealthRoutesBypassProtectedMiddleware(t *testing.T) {
	router := api.NewRouter()
	router.UseProtected(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t.Error("protected middleware ran for a public probe")
			w.WriteHeader(http.StatusUnauthorized)
		})
	})
	router.PublicGET("/healthz", api.NewLivenessHandler())

	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", response.Code)
	}
}

func TestHealthRoutesExposeNoComponentDetail(t *testing.T) {
	now := time.Now()
	collector := systemhealth.NewCollector(systemhealth.Sources{
		MQTT: func() systemhealth.MQTTTelemetry {
			return systemhealth.MQTTTelemetry{Connected: true, LastError: "connection_lost"}
		},
	}, "1.2.3", now.Add(-time.Minute))

	for _, handler := range []http.Handler{api.NewLivenessHandler(), api.NewReadinessHandler(collector)} {
		response := httptest.NewRecorder()
		handler.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "/", nil))
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		text := strings.ToLower(string(body))
		for _, forbidden := range []string{"version", "uptime", "mqtt", "device", "topic", "error", "path", "1.2.3"} {
			if strings.Contains(text, forbidden) {
				t.Fatalf("body %q contains %q", text, forbidden)
			}
		}
		if len(body) > 256 {
			t.Fatalf("body length = %d, want <= 256", len(body))
		}
	}
}
