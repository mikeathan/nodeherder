package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"node-herder/internal/notify"
	"node-herder/internal/ratelimiter"
	"node-herder/models/settings"
	"node-herder/utils"
)

// NotifyMaintenance bundles the notify HTTP dependencies: settings
// persistence plus the delivery dispatcher. Either may be nil in tests or
// degraded wiring; handlers answer bounded 503 categories instead of
// panicking (backup-maintenance precedent).
type NotifyMaintenance struct {
	Config interface {
		SaveNotifyConfig(*settings.NotifyConfig) error
		LoadNotifyConfig() *settings.NotifyConfig
	}
	Dispatcher *notify.Dispatcher
	// BroadcastConvergence pushes the saved appConfig to every connected
	// session so other tabs converge like hub-settings saves do (review
	// M4). Nil keeps the handler HTTP-only (tests/older wiring).
	BroadcastConvergence func()
}

// NotifyConfigRequest is the POST body for saving notification settings.
// Pointer booleans distinguish "absent" (invalid) from an explicit false.
type NotifyConfigRequest struct {
	Enabled      *bool  `json:"enabled"`
	ServerURL    string `json:"serverUrl"`
	Topic        string `json:"topic"`
	HealthAlerts *bool  `json:"healthAlerts"`
}

// NotifyTestRequest is accepted (and ignored beyond decoding) so clients
// can POST an empty JSON object; the test message content is hub-owned.
type NotifyTestRequest struct{}

// NewNotifyStatusHandler serves GET /api/system/notify/status: delivery
// counters and the bounded last-error category only — never the topic,
// server URL credentials, or provider detail.
func NewNotifyStatusHandler(m *NotifyMaintenance) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if m == nil || m.Dispatcher == nil {
			writeNotifyError(w, http.StatusServiceUnavailable, "notify_unavailable")
			return
		}
		writeNotifyJSON(w, http.StatusOK, m.Dispatcher.Status())
	}
}

// NewNotifyConfigHandler serves POST /api/system/notify/config. Saving
// validates fully before persisting; the reply is the saved projection
// (topic included for the authenticated saver, like other settings saves).
func NewNotifyConfigHandler(m *NotifyMaintenance, limiter *ratelimiter.WindowRateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.Allow() {
			writeNotifyError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		var request NotifyConfigRequest
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil || request.Enabled == nil || request.HealthAlerts == nil {
			writeNotifyError(w, http.StatusBadRequest, "invalid_notify_config")
			return
		}
		config := &settings.NotifyConfig{
			Enabled:      *request.Enabled,
			ServerURL:    request.ServerURL,
			Topic:        request.Topic,
			HealthAlerts: *request.HealthAlerts,
		}
		if err := settings.ValidateNotifyConfig(config); err != nil {
			writeNotifyError(w, http.StatusBadRequest, "invalid_notify_config")
			return
		}
		if m == nil || m.Config == nil {
			writeNotifyError(w, http.StatusServiceUnavailable, "notify_config_unavailable")
			return
		}
		if err := m.Config.SaveNotifyConfig(config); err != nil {
			utils.LogErrorf("notify config save failed: %v", err)
			writeNotifyError(w, http.StatusInternalServerError, "notify_config_save_failed")
			return
		}
		if m.BroadcastConvergence != nil {
			m.BroadcastConvergence()
		}
		writeNotifyJSON(w, http.StatusOK, m.Config.LoadNotifyConfig())
	}
}

// NewNotifyTestHandler serves POST /api/system/notify/test: one real
// delivery attempt through the configured channel. Outcomes map to
// bounded categories (409 disabled/not_configured, 502 send_failed);
// the provider response is never echoed (it could carry topic/server
// detail), and success is reported only after the hub's attempt returns.
func NewNotifyTestHandler(m *NotifyMaintenance, limiter *ratelimiter.WindowRateLimiter) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.Allow() {
			writeNotifyError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		if m == nil || m.Dispatcher == nil {
			writeNotifyError(w, http.StatusServiceUnavailable, "notify_unavailable")
			return
		}
		var request NotifyTestRequest
		r.Body = http.MaxBytesReader(w, r.Body, 1<<10)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil && r.ContentLength > 0 {
			writeNotifyError(w, http.StatusBadRequest, "invalid_notify_test")
			return
		}
		sent, err := m.Dispatcher.SendObserved(r.Context(), notify.Message{
			Title:    "NodeHerder test",
			Body:     "Notifications are working.",
			Priority: 3,
		})
		switch {
		case err == nil && sent:
			writeNotifyJSON(w, http.StatusOK, map[string]bool{"sent": true})
		case err == nil:
			// Dedupe-suppressed: nothing was transmitted by this attempt,
			// so the endpoint must not claim delivery (spec 105 AC-01).
			writeNotifyJSON(w, http.StatusOK, map[string]bool{"sent": false, "suppressed": true})
		case errors.Is(err, notify.ErrDisabled):
			writeNotifyError(w, http.StatusConflict, "disabled")
		case errors.Is(err, notify.ErrNotConfigured):
			writeNotifyError(w, http.StatusConflict, "not_configured")
		default:
			writeNotifyError(w, http.StatusBadGateway, "send_failed")
		}
	}
}

func writeNotifyJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeNotifyError(w http.ResponseWriter, status int, category string) {
	writeNotifyJSON(w, status, map[string]string{"error": category})
}
