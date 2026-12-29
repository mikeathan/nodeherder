package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"node-herder/internal/auth"
	"node-herder/internal/firmware"
	"strings"
)

// firmwareCheckRequester is the check handler boundary implemented by
// *firmware.Service. Tests substitute a fake through the unexported constructor.
type firmwareCheckRequester interface {
	Request(deviceID string) error
}

// firmwareUpdateRequester is the install handler boundary.
type firmwareUpdateRequester interface {
	RequestUpdate(deviceID string) error
}

// firmwareAbortRequester is the abort handler boundary.
type firmwareAbortRequester interface {
	RequestAbort(deviceID string) error
}

type firmwareActionHandlers struct {
	request func(deviceID string) error
	status  string
	allowed map[string]bool
}

func newFirmwareActionHandler(request func(string) error, status string) http.Handler {
	return &firmwareActionHandlers{request: request, status: status, allowed: allowedOriginsMap()}
}

// NewZigbeeFirmwareCheckHandler serves the protected per-device Zigbee2MQTT
// OTA check mutation (spec 156).
func NewZigbeeFirmwareCheckHandler(service *firmware.Service) http.Handler {
	var request func(string) error
	if service != nil {
		request = service.Request
	}
	return newFirmwareActionHandler(request, "checking")
}

func newZigbeeFirmwareCheckHandler(service firmwareCheckRequester) http.Handler {
	var request func(string) error
	if service != nil {
		request = service.Request
	}
	return newFirmwareActionHandler(request, "checking")
}

// NewZigbeeFirmwareUpdateHandler serves the protected per-device OTA install
// mutation (spec 157).
func NewZigbeeFirmwareUpdateHandler(service *firmware.Service) http.Handler {
	var request func(string) error
	if service != nil {
		request = service.RequestUpdate
	}
	return newFirmwareActionHandler(request, "requesting")
}

func newZigbeeFirmwareUpdateHandler(service firmwareUpdateRequester) http.Handler {
	var request func(string) error
	if service != nil {
		request = service.RequestUpdate
	}
	return newFirmwareActionHandler(request, "requesting")
}

// NewZigbeeFirmwareAbortHandler serves the protected per-device OTA abort
// mutation (spec 157).
func NewZigbeeFirmwareAbortHandler(service *firmware.Service) http.Handler {
	var request func(string) error
	if service != nil {
		request = service.RequestAbort
	}
	return newFirmwareActionHandler(request, "aborting")
}

func newZigbeeFirmwareAbortHandler(service firmwareAbortRequester) http.Handler {
	var request func(string) error
	if service != nil {
		request = service.RequestAbort
	}
	return newFirmwareActionHandler(request, "aborting")
}

func (h *firmwareActionHandlers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := auth.GetUserFromContext(r); !ok {
		writeFirmwareError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeFirmwareError(w, http.StatusMethodNotAllowed, "method_not_allowed")
		return
	}
	if cookie, err := r.Cookie(auth.CookieNameSession); err == nil && cookie.Value != "" {
		origin := r.Header.Get("Origin")
		if origin == "" || origin == "null" || !h.allowed[origin] || r.Header.Get("X-NodeHerder-Request") != "1" {
			writeFirmwareError(w, http.StatusForbidden, "csrf_rejected")
			return
		}
	}
	if h.request == nil {
		writeFirmwareError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	deviceID, ok := decodeFirmwareCheckRequest(w, r)
	if !ok {
		writeFirmwareError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	if err := h.request(deviceID); err != nil {
		writeFirmwareServiceError(w, err)
		return
	}
	writeFirmwareJSON(w, http.StatusAccepted, map[string]string{
		"deviceId": deviceID,
		"status":   h.status,
	})
}

// decodeFirmwareCheckRequest accepts exactly one JSON object with a non-empty
// deviceId and no unknown or trailing data.
func decodeFirmwareCheckRequest(w http.ResponseWriter, r *http.Request) (string, bool) {
	if r.Body == nil || r.Body == http.NoBody {
		return "", false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	decoder.DisallowUnknownFields()
	var body struct {
		DeviceID string `json:"deviceId"`
	}
	if err := decoder.Decode(&body); err != nil {
		return "", false
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return "", false
	}
	deviceID := strings.TrimSpace(body.DeviceID)
	if deviceID == "" || len(deviceID) > 256 {
		return "", false
	}
	return deviceID, true
}

func writeFirmwareServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, firmware.ErrInvalidDeviceID):
		writeFirmwareError(w, http.StatusBadRequest, "invalid_request")
	case errors.Is(err, firmware.ErrDeviceNotFound):
		writeFirmwareError(w, http.StatusNotFound, "device_not_found")
	case errors.Is(err, firmware.ErrNotZigbeeDevice):
		writeFirmwareError(w, http.StatusNotFound, "not_zigbee_device")
	case errors.Is(err, firmware.ErrNotSupported):
		writeFirmwareError(w, http.StatusConflict, "not_supported")
	case errors.Is(err, firmware.ErrDeviceOffline):
		writeFirmwareError(w, http.StatusConflict, "device_offline")
	case errors.Is(err, firmware.ErrDeviceUpdating):
		writeFirmwareError(w, http.StatusConflict, "device_updating")
	case errors.Is(err, firmware.ErrCheckInProgress):
		writeFirmwareError(w, http.StatusConflict, "check_in_progress")
	case errors.Is(err, firmware.ErrUpdateNotAvailable):
		writeFirmwareError(w, http.StatusConflict, "update_not_available")
	case errors.Is(err, firmware.ErrUpdateBusy):
		writeFirmwareError(w, http.StatusConflict, "update_busy")
	case errors.Is(err, firmware.ErrBatteryLow):
		writeFirmwareError(w, http.StatusConflict, "battery_low")
	case errors.Is(err, firmware.ErrAbortNotAllowed):
		writeFirmwareError(w, http.StatusConflict, "abort_not_allowed")
	case errors.Is(err, firmware.ErrAbortInProgress):
		writeFirmwareError(w, http.StatusConflict, "abort_in_progress")
	case errors.Is(err, firmware.ErrRateLimited):
		writeFirmwareError(w, http.StatusTooManyRequests, "rate_limited")
	case errors.Is(err, firmware.ErrBusy):
		writeFirmwareError(w, http.StatusTooManyRequests, "too_many_requests")
	case errors.Is(err, firmware.ErrMQTTUnavailable):
		writeFirmwareError(w, http.StatusServiceUnavailable, "mqtt_unavailable")
	case errors.Is(err, firmware.ErrServiceClosed):
		writeFirmwareError(w, http.StatusServiceUnavailable, "service_unavailable")
	default:
		writeFirmwareError(w, http.StatusServiceUnavailable, "service_unavailable")
	}
}

func writeFirmwareJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeFirmwareError(w http.ResponseWriter, status int, category string) {
	writeFirmwareJSON(w, status, map[string]string{"error": category})
}
