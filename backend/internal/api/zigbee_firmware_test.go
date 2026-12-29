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

type fakeFirmwareUpdateService struct {
	requested  []string
	requestErr error
}

func (f *fakeFirmwareUpdateService) RequestUpdate(deviceID string) error {
	f.requested = append(f.requested, deviceID)
	return f.requestErr
}

type fakeFirmwareAbortService struct {
	requested  []string
	requestErr error
}

func (f *fakeFirmwareAbortService) RequestAbort(deviceID string) error {
	f.requested = append(f.requested, deviceID)
	return f.requestErr
}

func firmwareActionRouter(t *testing.T, handler http.Handler, path string) (*Router, string) {
	t.Helper()
	t.Setenv("JWT_SECRET_KEY", "firmware-action-api-test")
	t.Setenv("FRONTEND_ALLOWED_ORIGINS", "https://ui.example.test,")
	jwt := auth.NewJWTService(auth.WithDefaultJWTConfig())
	token, err := jwt.GenerateJWT("operator", "operator@example.test")
	if err != nil {
		t.Fatal(err)
	}
	router := NewRouter()
	router.UseGlobal(CORS)
	router.UseProtected(auth.Auth(jwt, nil))
	router.POST(path, handler)
	return router, token
}

func TestFirmwareUpdateAndAbortAPIContracts(t *testing.T) {
	t.Setenv("FRONTEND_ALLOWED_ORIGINS", "https://ui.example.test,")
	for _, tc := range []struct {
		name       string
		path       string
		status     string
		handler    func(*fakeFirmwareUpdateService, *fakeFirmwareAbortService) http.Handler
		record     func(*fakeFirmwareUpdateService, *fakeFirmwareAbortService) []string
		serviceErr func(*fakeFirmwareUpdateService, *fakeFirmwareAbortService, error)
	}{
		{
			name: "update", path: "/api/zigbee/firmware/update", status: "requesting",
			handler: func(u *fakeFirmwareUpdateService, _ *fakeFirmwareAbortService) http.Handler {
				return newZigbeeFirmwareUpdateHandler(u)
			},
			record:     func(u *fakeFirmwareUpdateService, _ *fakeFirmwareAbortService) []string { return u.requested },
			serviceErr: func(u *fakeFirmwareUpdateService, _ *fakeFirmwareAbortService, err error) { u.requestErr = err },
		},
		{
			name: "abort", path: "/api/zigbee/firmware/update/abort", status: "aborting",
			handler: func(_ *fakeFirmwareUpdateService, a *fakeFirmwareAbortService) http.Handler {
				return newZigbeeFirmwareAbortHandler(a)
			},
			record:     func(_ *fakeFirmwareUpdateService, a *fakeFirmwareAbortService) []string { return a.requested },
			serviceErr: func(_ *fakeFirmwareUpdateService, a *fakeFirmwareAbortService, err error) { a.requestErr = err },
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			updateSvc, abortSvc := &fakeFirmwareUpdateService{}, &fakeFirmwareAbortService{}
			router, token := firmwareActionRouter(t, tc.handler(updateSvc, abortSvc), tc.path)
			if w := integrationRequest(router, http.MethodPost, tc.path, "", false, `{"deviceId":"0x1"}`, nil); w.Code != http.StatusUnauthorized {
				t.Fatalf("unauthenticated = %d", w.Code)
			}
			for _, headers := range []map[string]string{
				nil,
				{"X-NodeHerder-Request": "1"},
				{"Origin": "https://evil.example.test", "X-NodeHerder-Request": "1"},
				{"Origin": "https://ui.example.test"},
			} {
				w := integrationRequest(router, http.MethodPost, tc.path, token, true, `{"deviceId":"0x1"}`, headers)
				if w.Code != http.StatusForbidden || len(tc.record(updateSvc, abortSvc)) != 0 {
					t.Fatalf("cookie CSRF admitted status=%d body=%s", w.Code, w.Body.String())
				}
			}
			for _, body := range []string{"", `{}`, `{"deviceId":"  "}`, `{"deviceId":"0x1","extra":true}`, `{"deviceId":"0x1"} {}`, `not json`} {
				w := integrationRequest(router, http.MethodPost, tc.path, token, false, body, nil)
				if w.Code != http.StatusBadRequest || !bodyHasError(w.Body.Bytes(), "invalid_request") {
					t.Fatalf("invalid body %q -> %d %s", body, w.Code, w.Body.String())
				}
			}
			w := integrationRequest(router, http.MethodPost, tc.path, token, true, `{"deviceId":" 0x1 "}`, map[string]string{
				"Origin": "https://ui.example.test", "X-NodeHerder-Request": "1",
			})
			if w.Code != http.StatusAccepted || w.Header().Get("Cache-Control") != "private, no-store" {
				t.Fatalf("accepted = %d headers=%v body=%s", w.Code, w.Header(), w.Body.String())
			}
			var payload struct {
				DeviceID string `json:"deviceId"`
				Status   string `json:"status"`
			}
			if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload.DeviceID != "0x1" || payload.Status != tc.status {
				t.Fatalf("accepted body = %s err=%v", w.Body.String(), err)
			}
			if got := tc.record(updateSvc, abortSvc); len(got) != 1 || got[0] != "0x1" {
				t.Fatalf("service requested = %v", got)
			}
		})
	}
}

func TestFirmwareUpdateAndAbortAPIErrorCategories(t *testing.T) {
	common := []struct {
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
		{"check in progress", firmware.ErrCheckInProgress, http.StatusConflict, "check_in_progress"},
		{"mqtt unavailable", firmware.ErrMQTTUnavailable, http.StatusServiceUnavailable, "mqtt_unavailable"},
		{"closed", firmware.ErrServiceClosed, http.StatusServiceUnavailable, "service_unavailable"},
	}
	updateCases := append([]struct {
		name   string
		err    error
		status int
		body   string
	}{}, common...)
	updateCases = append(updateCases,
		struct {
			name   string
			err    error
			status int
			body   string
		}{"not available", firmware.ErrUpdateNotAvailable, http.StatusConflict, "update_not_available"},
		struct {
			name   string
			err    error
			status int
			body   string
		}{"busy", firmware.ErrUpdateBusy, http.StatusConflict, "update_busy"},
		struct {
			name   string
			err    error
			status int
			body   string
		}{"battery low", firmware.ErrBatteryLow, http.StatusConflict, "battery_low"},
	)
	for _, tc := range updateCases {
		t.Run("update/"+tc.name, func(t *testing.T) {
			svc := &fakeFirmwareUpdateService{requestErr: tc.err}
			router, token := firmwareActionRouter(t, newZigbeeFirmwareUpdateHandler(svc), "/api/zigbee/firmware/update")
			w := integrationRequest(router, http.MethodPost, "/api/zigbee/firmware/update", token, false, `{"deviceId":"0x1"}`, nil)
			if w.Code != tc.status || !bodyHasError(w.Body.Bytes(), tc.body) {
				t.Fatalf("response = %d %s", w.Code, w.Body.String())
			}
		})
	}
	abortCases := append([]struct {
		name   string
		err    error
		status int
		body   string
	}{}, common...)
	abortCases = append(abortCases,
		struct {
			name   string
			err    error
			status int
			body   string
		}{"not allowed", firmware.ErrAbortNotAllowed, http.StatusConflict, "abort_not_allowed"},
		struct {
			name   string
			err    error
			status int
			body   string
		}{"abort in progress", firmware.ErrAbortInProgress, http.StatusConflict, "abort_in_progress"},
	)
	for _, tc := range abortCases {
		t.Run("abort/"+tc.name, func(t *testing.T) {
			svc := &fakeFirmwareAbortService{requestErr: tc.err}
			router, token := firmwareActionRouter(t, newZigbeeFirmwareAbortHandler(svc), "/api/zigbee/firmware/update/abort")
			w := integrationRequest(router, http.MethodPost, "/api/zigbee/firmware/update/abort", token, false, `{"deviceId":"0x1"}`, nil)
			if w.Code != tc.status || !bodyHasError(w.Body.Bytes(), tc.body) {
				t.Fatalf("response = %d %s", w.Code, w.Body.String())
			}
		})
	}

	t.Run("nil concrete handlers", func(t *testing.T) {
		for _, tc := range []struct {
			path    string
			handler http.Handler
		}{
			{"/api/zigbee/firmware/update", NewZigbeeFirmwareUpdateHandler(nil)},
			{"/api/zigbee/firmware/update/abort", NewZigbeeFirmwareAbortHandler(nil)},
		} {
			router, token := firmwareActionRouter(t, tc.handler, tc.path)
			w := integrationRequest(router, http.MethodPost, tc.path, token, false, `{"deviceId":"0x1"}`, nil)
			if w.Code != http.StatusServiceUnavailable || !bodyHasError(w.Body.Bytes(), "service_unavailable") {
				t.Fatalf("%s nil service = %d %s", tc.path, w.Code, w.Body.String())
			}
		}
	})
}
