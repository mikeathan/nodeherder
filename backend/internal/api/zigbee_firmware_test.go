package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"node-herder/internal/auth"
	"node-herder/internal/firmware"
)

type fakeFirmwareService struct {
	requested  []string
	requestErr error
}

func (f *fakeFirmwareService) Request(deviceID string) error {
	f.requested = append(f.requested, deviceID)
	return f.requestErr
}

func firmwareAPIFixture(t *testing.T, service firmwareCheckRequester) (*Router, string) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "firmware-api-test")
	t.Setenv("FRONTEND_ALLOWED_ORIGINS", "https://ui.example.test,")
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	handler := newZigbeeFirmwareCheckHandler(service)
	router := NewRouter()
	router.UseGlobal(CORS)
	router.UseProtected(auth.Auth(jwt, nil))
	router.POST("/api/zigbee/firmware/check", handler)
	return router, token
}

func TestFirmwareCheckAPIAuthCSRFAndContract(t *testing.T) {
	service := &fakeFirmwareService{}
	router, token := firmwareAPIFixture(t, service)
	path := "/api/zigbee/firmware/check"

	if w := integrationRequest(router, http.MethodPost, path, "", false, `{"deviceId":"0x1"}`, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST = %d %s", w.Code, w.Body.String())
	}

	for _, headers := range []map[string]string{
		nil,
		{"X-NodeHerder-Request": "1"},
		{"Origin": "https://evil.example.test", "X-NodeHerder-Request": "1"},
		{"Origin": "https://ui.example.test"},
	} {
		w := integrationRequest(router, http.MethodPost, path, token, true, `{"deviceId":"0x1"}`, headers)
		if w.Code != http.StatusForbidden || !bodyHasError(w.Body.Bytes(), "csrf_rejected") || len(service.requested) != 0 {
			t.Fatalf("cookie mutation admitted: status=%d body=%s requested=%v", w.Code, w.Body.String(), service.requested)
		}
	}

	for _, body := range []string{
		"",
		`{}`,
		`{"deviceId":"   "}`,
		`{"deviceId":1}`,
		`{"deviceId":"0x1","extra":true}`,
		`{"deviceId":"0x1"} {"deviceId":"0x2"}`,
		`{"deviceId":"` + strings.Repeat("x", 300) + `"}`,
		`{"deviceId":"` + strings.Repeat("x", 2000) + `"}`,
		`not json`,
	} {
		w := integrationRequest(router, http.MethodPost, path, token, false, body, nil)
		if w.Code != http.StatusBadRequest || !bodyHasError(w.Body.Bytes(), "invalid_request") || len(service.requested) != 0 {
			t.Fatalf("invalid body %q: status=%d body=%s requested=%v", body, w.Code, w.Body.String(), service.requested)
		}
	}

	// Cookie-authenticated browser mutation with both guards succeeds and is no-store.
	w := integrationRequest(router, http.MethodPost, path, token, true, ` {"deviceId":" 0x1 "} `, map[string]string{
		"Origin": "https://ui.example.test", "X-NodeHerder-Request": "1",
	})
	if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "private, no-store" ||
		w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("accepted response = %d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
	}
	var payload struct {
		DeviceID string `json:"deviceId"`
		Status   string `json:"status"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload.DeviceID != "0x1" || payload.Status != "checking" {
		t.Fatalf("accepted body = %s err=%v", w.Body.String(), err)
	}
	if len(service.requested) != 1 || service.requested[0] != "0x1" {
		t.Fatalf("service requested = %v", service.requested)
	}
}

func TestFirmwareCheckAPIErrorCategories(t *testing.T) {
	path := "/api/zigbee/firmware/check"
	for _, tc := range []struct {
		name   string
		err    error
		status int
		body   string
	}{
		{"invalid id", firmware.ErrInvalidDeviceID, http.StatusBadRequest, "invalid_request"},
		{"not found", firmware.ErrDeviceNotFound, http.StatusNotFound, "device_not_found"},
		{"not zigbee", firmware.ErrNotZigbeeDevice, http.StatusNotFound, "not_zigbee_device"},
		{"not supported", firmware.ErrNotSupported, http.StatusConflict, "not_supported"},
		{"offline", firmware.ErrDeviceOffline, http.StatusConflict, "device_offline"},
		{"updating", firmware.ErrDeviceUpdating, http.StatusConflict, "device_updating"},
		{"in progress", firmware.ErrCheckInProgress, http.StatusConflict, "check_in_progress"},
		{"rate limited", firmware.ErrRateLimited, http.StatusTooManyRequests, "rate_limited"},
		{"busy", firmware.ErrBusy, http.StatusTooManyRequests, "too_many_requests"},
		{"mqtt unavailable", firmware.ErrMQTTUnavailable, http.StatusServiceUnavailable, "mqtt_unavailable"},
		{"closed", firmware.ErrServiceClosed, http.StatusServiceUnavailable, "service_unavailable"},
		{"internal detail", errors.New("secret broker detail"), http.StatusServiceUnavailable, "service_unavailable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			service := &fakeFirmwareService{requestErr: tc.err}
			router, token := firmwareAPIFixture(t, service)
			w := integrationRequest(router, http.MethodPost, path, token, false, `{"deviceId":"0x1"}`, nil)
			if w.Code != tc.status || !bodyHasError(w.Body.Bytes(), tc.body) {
				t.Fatalf("response = %d %s", w.Code, w.Body.String())
			}
			if strings.Contains(w.Body.String(), "secret") {
				t.Fatalf("internal error leaked: %s", w.Body.String())
			}
		})
	}

	t.Run("nil service", func(t *testing.T) {
		router, token := firmwareAPIFixture(t, nil)
		w := integrationRequest(router, http.MethodPost, path, token, false, `{"deviceId":"0x1"}`, nil)
		if w.Code != http.StatusServiceUnavailable || !bodyHasError(w.Body.Bytes(), "service_unavailable") {
			t.Fatalf("nil service = %d %s", w.Code, w.Body.String())
		}
	})
}

func TestFirmwareCheckAPIRejectsDirectRequestsAndMethods(t *testing.T) {
	handler := newZigbeeFirmwareCheckHandler(&fakeFirmwareService{})
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/zigbee/firmware/check", strings.NewReader(`{"deviceId":"0x1"}`)))
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated direct = %d", w.Code)
	}

	t.Setenv("JWT_SECRET_KEY", "firmware-api-method-test")
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	guarded := auth.Auth(jwt, nil)(handler)
	req := httptest.NewRequest(http.MethodGet, "/api/zigbee/firmware/check", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	w = httptest.NewRecorder()
	guarded.ServeHTTP(w, req)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET = %d allow=%q body=%s", w.Code, w.Header().Get("Allow"), w.Body.String())
	}

	t.Setenv("JWT_SECRET_KEY", "firmware-api-concrete-nil-test")
	jwt = auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err = jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter()
	router.UseProtected(auth.Auth(jwt, nil))
	router.POST("/api/zigbee/firmware/check", NewZigbeeFirmwareCheckHandler(nil))
	w = integrationRequest(router, http.MethodPost, "/api/zigbee/firmware/check", token, false, `{"deviceId":"0x1"}`, nil)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil concrete service = %d %s", w.Code, w.Body.String())
	}
}
