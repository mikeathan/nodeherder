package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"node-herder/internal/auth"
	"node-herder/internal/meshmap"
	"node-herder/internal/ratelimiter"
)

type fakeMeshMapService struct {
	state       meshmap.State
	requested   int
	requestErr  error
	requestNext meshmap.State
}

func (f *fakeMeshMapService) State() meshmap.State { return f.state }
func (f *fakeMeshMapService) Request() (meshmap.State, error) {
	f.requested++
	if f.requestErr != nil {
		return f.state, f.requestErr
	}
	if f.requestNext.Status != "" {
		f.state = f.requestNext
	}
	return f.state, nil
}

func meshMapAPIFixture(t *testing.T, service meshMapService) (*Router, string) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "mesh-map-api-test")
	t.Setenv("FRONTEND_ALLOWED_ORIGINS", "https://ui.example.test,")
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	handler := newZigbeeNetworkMapHandler(service, ratelimiter.NewDeviceRateLimiter())
	router := NewRouter()
	router.UseGlobal(CORS)
	router.UseProtected(auth.Auth(jwt, nil))
	router.GET("/api/zigbee/network-map", handler)
	router.POST("/api/zigbee/network-map/refresh", handler)
	return router, token
}

func TestMeshMapAPIAuthCSRFAndRefreshContract(t *testing.T) {
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	service := &fakeMeshMapService{
		state: meshmap.State{Status: meshmap.StatusIdle},
		requestNext: meshmap.State{
			Status:      meshmap.StatusRequesting,
			RequestedAt: &now,
		},
	}
	router, token := meshMapAPIFixture(t, service)

	if w := integrationRequest(router, http.MethodGet, "/api/zigbee/network-map", "", false, "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated GET = %d", w.Code)
	}
	if w := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", "", false, "", nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST = %d", w.Code)
	}
	read := integrationRequest(router, http.MethodGet, "/api/zigbee/network-map", token, false, "", nil)
	if read.Code != http.StatusOK || read.Header().Get("Cache-Control") != "private, no-store" {
		t.Fatalf("GET = %d %q", read.Code, read.Header().Get("Cache-Control"))
	}
	var state meshmap.State
	if err := json.Unmarshal(read.Body.Bytes(), &state); err != nil || state.Status != meshmap.StatusIdle {
		t.Fatalf("GET body = %s err=%v", read.Body.String(), err)
	}

	for _, headers := range []map[string]string{
		nil,
		{"X-NodeHerder-Request": "1"},
		{"Origin": "https://evil.example.test", "X-NodeHerder-Request": "1"},
		{"Origin": "https://ui.example.test"},
	} {
		w := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, true, "", headers)
		if w.Code != http.StatusForbidden || service.requested != 0 {
			t.Fatalf("CSRF mutation admitted: status=%d requested=%d", w.Code, service.requested)
		}
	}
	badBody := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, false, `{"unexpected":true}`, nil)
	if badBody.Code != http.StatusBadRequest || service.requested != 0 {
		t.Fatalf("unknown body accepted: %d requested=%d", badBody.Code, service.requested)
	}
	refresh := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, true, "", map[string]string{
		"Origin": "https://ui.example.test", "X-NodeHerder-Request": "1",
	})
	if refresh.Code != http.StatusAccepted || service.requested != 1 {
		t.Fatalf("refresh = %d requested=%d %s", refresh.Code, service.requested, refresh.Body.String())
	}
	if err := json.Unmarshal(refresh.Body.Bytes(), &state); err != nil || state.Status != meshmap.StatusRequesting {
		t.Fatalf("refresh body = %s err=%v", refresh.Body.String(), err)
	}
	// While requesting, a second refresh is a conflict even inside the rate window.
	conflict := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, false, "", nil)
	if conflict.Code != http.StatusConflict || service.requested != 1 {
		t.Fatalf("conflict = %d requested=%d", conflict.Code, service.requested)
	}
}

func TestMeshMapAPIErrorCategoriesAndRateLimit(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		code int
		body string
	}{
		{"in progress", meshmap.ErrRequestInProgress, http.StatusConflict, "request_in_progress"},
		{"mqtt unavailable", meshmap.ErrMQTTUnavailable, http.StatusServiceUnavailable, "mqtt_unavailable"},
		{"closed", meshmap.ErrServiceClosed, http.StatusServiceUnavailable, "service_unavailable"},
		{"unknown transport", errors.New("private detail"), http.StatusServiceUnavailable, "mqtt_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeMeshMapService{state: meshmap.State{Status: meshmap.StatusReady}, requestErr: tc.err}
			router, token := meshMapAPIFixture(t, service)
			w := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, false, "", nil)
			if w.Code != tc.code || !bodyHasError(w.Body.Bytes(), tc.body) {
				t.Fatalf("response = %d %s", w.Code, w.Body.String())
			}
		})
	}

	t.Run("rate limit", func(t *testing.T) {
		service := &fakeMeshMapService{
			state:       meshmap.State{Status: meshmap.StatusReady},
			requestNext: meshmap.State{Status: meshmap.StatusReady},
		}
		router, token := meshMapAPIFixture(t, service)
		w := integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, false, "", nil)
		if w.Code != http.StatusAccepted {
			t.Fatalf("first request status = %d %s", w.Code, w.Body.String())
		}
		w = integrationRequest(router, http.MethodPost, "/api/zigbee/network-map/refresh", token, false, "", nil)
		if w.Code != http.StatusTooManyRequests || !bodyHasError(w.Body.Bytes(), "too_many_requests") {
			t.Fatalf("rate limited = %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("nil service", func(t *testing.T) {
		router, token := meshMapAPIFixture(t, nil)
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			path := "/api/zigbee/network-map"
			if method == http.MethodPost {
				path += "/refresh"
			}
			w := integrationRequest(router, method, path, token, false, "", nil)
			if w.Code != http.StatusServiceUnavailable || !bodyHasError(w.Body.Bytes(), "service_unavailable") {
				t.Fatalf("%s = %d %s", method, w.Code, w.Body.String())
			}
		}
	})
}

func TestMeshMapAPIRejectsUnknownMethodDirectly(t *testing.T) {
	service := &fakeMeshMapService{state: meshmap.State{Status: meshmap.StatusIdle}}
	handler := newZigbeeNetworkMapHandler(service, nil)
	// Direct handler call without auth context is rejected first.
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodDelete, "/api/zigbee/network-map", nil))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated direct = %d", w.Code)
	}
}

func bodyHasError(body []byte, category string) bool {
	var parsed map[string]string
	return json.Unmarshal(body, &parsed) == nil && parsed["error"] == category
}

func TestMeshMapAPINilConcreteServiceDoesNotPanic(t *testing.T) {
	t.Setenv("JWT_SECRET_KEY", "mesh-map-api-nil-test")
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	handler := NewZigbeeNetworkMapHandler(nil, nil)
	router := NewRouter()
	router.UseProtected(auth.Auth(jwt, nil))
	router.GET("/api/zigbee/network-map", handler)
	w := integrationRequest(router, http.MethodGet, "/api/zigbee/network-map", token, false, "", nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil concrete service = %d %s", w.Code, w.Body.String())
	}
}
