package api

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"node-herder/internal/notify"
	"node-herder/models/settings"
	"strings"
	"sync"
	"testing"
)

type fakeNotifyConfigStore struct {
	mu    sync.Mutex
	saved *settings.NotifyConfig
	saves int
}

func (f *fakeNotifyConfigStore) SaveNotifyConfig(config *settings.NotifyConfig) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.saved = config
	f.saves++
	return nil
}

func (f *fakeNotifyConfigStore) LoadNotifyConfig() *settings.NotifyConfig {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.saved == nil {
		return settings.DefaultNotifyConfig()
	}
	return f.saved
}

func notifyHarness(t *testing.T, ntfyStatus int) (*NotifyMaintenance, *fakeNotifyConfigStore, *int) {
	t.Helper()
	var hits int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		hits++
		status := ntfyStatus
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, `{}`)
	}))
	t.Cleanup(server.Close)

	store := &fakeNotifyConfigStore{}
	dispatcher := notify.NewDispatcher(store.LoadNotifyConfig, nil)
	// Point the saved config at the fake server via the store seed.
	store.saved = &settings.NotifyConfig{
		Enabled: true, ServerURL: server.URL, Topic: "home-alerts", HealthAlerts: true,
	}
	return &NotifyMaintenance{Config: store, Dispatcher: dispatcher}, store, &hits
}

func decodeJSON(t *testing.T, rec *httptest.ResponseRecorder, into interface{}) {
	t.Helper()
	if err := json.NewDecoder(rec.Body).Decode(into); err != nil {
		t.Fatalf("decode response: %v (body %q)", err, rec.Body.String())
	}
}

func TestNotifyConfigHandlerSavesAndEchoes(t *testing.T) {
	maintenance, store, _ := notifyHarness(t, 0)
	resetCalls := 0
	maintenance.OnConfigSaved = func() { resetCalls++ }
	body := `{"enabled":false,"serverUrl":"https://ntfy.example.com","topic":"draft-topic","healthAlerts":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/system/notify/config", strings.NewReader(body))
	rec := httptest.NewRecorder()
	NewNotifyConfigHandler(maintenance, nil)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var saved settings.NotifyConfig
	decodeJSON(t, rec, &saved)
	if saved.Enabled || saved.ServerURL != "https://ntfy.example.com" || saved.Topic != "draft-topic" ||
		saved.DeviceOfflineAlerts || saved.DeviceBatteryAlerts {
		t.Fatalf("echoed config = %+v, want legacy omission defaults off", saved)
	}
	if store.saves != 1 || resetCalls != 1 {
		t.Fatalf("saves/resetCalls = %d/%d, want 1/1", store.saves, resetCalls)
	}
}

func TestNotifyConfigHandlerDeviceAlertsPreserveUpdateAndRejectInvalidTypes(t *testing.T) {
	maintenance, store, _ := notifyHarness(t, 0)
	store.saved.DeviceOfflineAlerts = true
	store.saved.DeviceBatteryAlerts = true

	// A legacy client omits both new fields: currently saved choices survive.
	body := `{"enabled":true,"serverUrl":"https://ntfy.example.com","topic":"home-alerts","healthAlerts":true}`
	req := httptest.NewRequest(http.MethodPost, "/api/system/notify/config", strings.NewReader(body))
	rec := httptest.NewRecorder()
	NewNotifyConfigHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("legacy omission status = %d (body %s)", rec.Code, rec.Body.String())
	}
	var saved settings.NotifyConfig
	decodeJSON(t, rec, &saved)
	if !saved.DeviceOfflineAlerts || !saved.DeviceBatteryAlerts {
		t.Fatalf("legacy omission lost saved device alerts: %+v", saved)
	}

	// Explicit booleans replace each value independently.
	body = `{"enabled":true,"serverUrl":"https://ntfy.example.com","topic":"home-alerts","healthAlerts":true,"deviceOfflineAlerts":false,"deviceBatteryAlerts":true}`
	req = httptest.NewRequest(http.MethodPost, "/api/system/notify/config", strings.NewReader(body))
	rec = httptest.NewRecorder()
	NewNotifyConfigHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("explicit status = %d (body %s)", rec.Code, rec.Body.String())
	}
	decodeJSON(t, rec, &saved)
	if saved.DeviceOfflineAlerts || !saved.DeviceBatteryAlerts {
		t.Fatalf("explicit device alerts = %+v, want offline=false battery=true", saved)
	}

	// Wrong JSON types are rejected without saving.
	before := store.saves
	for _, body = range []string{
		`{"enabled":true,"serverUrl":"https://ntfy.example.com","topic":"home-alerts","healthAlerts":true,"deviceOfflineAlerts":"yes"}`,
		`{"enabled":true,"serverUrl":"https://ntfy.example.com","topic":"home-alerts","healthAlerts":true,"deviceBatteryAlerts":1}`,
	} {
		req = httptest.NewRequest(http.MethodPost, "/api/system/notify/config", strings.NewReader(body))
		rec = httptest.NewRecorder()
		NewNotifyConfigHandler(maintenance, nil)(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("invalid type body %s: status = %d, want 400", body, rec.Code)
		}
	}
	if store.saves != before {
		t.Fatalf("invalid type persisted %d saves, want %d", store.saves, before)
	}
}

func TestNotifyConfigHandlerRejectsInvalid(t *testing.T) {
	maintenance, store, _ := notifyHarness(t, 0)
	cases := []string{
		`{"serverUrl":"https://ntfy.example.com","topic":"x","healthAlerts":true}`,               // missing enabled
		`{"enabled":true,"serverUrl":"https://ntfy.example.com","topic":"","healthAlerts":true}`, // enabled without topic
		`{"enabled":true,"serverUrl":"ftp://x","topic":"ok","healthAlerts":true}`,                // bad scheme
		`{"enabled":true,"serverUrl":"https://ntfy.example.com","topic":"bad topic","healthAlerts":true}`,
		`{`,
	}
	for _, body := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/system/notify/config", strings.NewReader(body))
		rec := httptest.NewRecorder()
		NewNotifyConfigHandler(maintenance, nil)(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400", body, rec.Code)
		}
	}
	if store.saves != 0 {
		t.Fatalf("invalid saves persisted %d times, want 0", store.saves)
	}
}

func TestNotifyTestHandlerSendsThroughDispatcher(t *testing.T) {
	maintenance, _, hits := notifyHarness(t, 0)
	req := httptest.NewRequest(http.MethodPost, "/api/system/notify/test", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	NewNotifyTestHandler(maintenance, nil)(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %s)", rec.Code, rec.Body.String())
	}
	var sent map[string]bool
	decodeJSON(t, rec, &sent)
	if !sent["sent"] || *hits != 1 {
		t.Fatalf("sent=%v hits=%d, want sent with one upstream hit", sent, *hits)
	}
}

func TestNotifyTestHandlerBoundedFailures(t *testing.T) {
	maintenance, store, _ := notifyHarness(t, http.StatusInternalServerError)
	store.saved = &settings.NotifyConfig{Enabled: false, ServerURL: "https://ntfy.example.com", Topic: "x", HealthAlerts: true}

	req := httptest.NewRequest(http.MethodPost, "/api/system/notify/test", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	NewNotifyTestHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("disabled test status = %d, want 409 (body %s)", rec.Code, rec.Body.String())
	}

	// Enabled against an unreachable server: 502 with no topic leakage.
	// (The harness fake returns 500s, but pointing at a closed port also
	// proves transport failures map identically.)
	store.saved = &settings.NotifyConfig{Enabled: true, ServerURL: "http://127.0.0.1:1", Topic: "secret-topic", HealthAlerts: true}
	req = httptest.NewRequest(http.MethodPost, "/api/system/notify/test", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	NewNotifyTestHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusBadGateway {
		t.Fatalf("failing test status = %d, want 502 (body %s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "secret-topic") {
		t.Fatal("test-send failure leaked the topic")
	}
}

func TestNotifyHandlersUnavailableWithoutWiring(t *testing.T) {
	maintenance := &NotifyMaintenance{}
	for name, handler := range map[string]http.HandlerFunc{
		"status": NewNotifyStatusHandler(maintenance),
		"test":   NewNotifyTestHandler(maintenance, nil),
		"config": NewNotifyConfigHandler(maintenance, nil),
	} {
		body := strings.NewReader(`{"enabled":false,"serverUrl":"https://ntfy.example.com","topic":"","healthAlerts":true}`)
		req := httptest.NewRequest(http.MethodPost, "/api/system/notify/test", body)
		rec := httptest.NewRecorder()
		handler(rec, req)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s with nil wiring: status = %d, want 503 (body %s)", name, rec.Code, rec.Body.String())
		}
	}
}

func TestNotifyStatusHandlerReportsCounters(t *testing.T) {
	maintenance, _, _ := notifyHarness(t, 0)
	req := httptest.NewRequest(http.MethodPost, "/api/system/notify/test", strings.NewReader(`{}`))
	rec := httptest.NewRecorder()
	NewNotifyTestHandler(maintenance, nil)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("test send status = %d", rec.Code)
	}

	req = httptest.NewRequest(http.MethodGet, "/api/system/notify/status", nil)
	rec = httptest.NewRecorder()
	NewNotifyStatusHandler(maintenance)(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
	var status notify.Status
	decodeJSON(t, rec, &status)
	if !status.Configured || status.SentCount != 1 || status.LastSentAt == nil {
		t.Fatalf("status = %+v", status)
	}
	if strings.Contains(rec.Body.String(), "home-alerts") {
		t.Fatal("status payload leaked the topic")
	}
}
