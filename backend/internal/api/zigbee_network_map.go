package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"node-herder/internal/auth"
	"node-herder/internal/meshmap"
	"node-herder/internal/ratelimiter"
	"time"
)

// meshMapService is the mesh-map handler boundary implemented by *meshmap.Service.
type meshMapService interface {
	State() meshmap.State
	Request() (meshmap.State, error)
}

const meshMapRefreshInterval = 5 * time.Second

type meshMapHandlers struct {
	service meshMapService
	limiter *ratelimiter.DeviceRateLimiter
	allowed map[string]bool
}

// NewZigbeeNetworkMapHandler serves the protected map-state read and refresh
// mutation. It checks authentication and mutation CSRF/Origin even when called
// outside the router's protected middleware wrapper.
func NewZigbeeNetworkMapHandler(service *meshmap.Service, limiter *ratelimiter.DeviceRateLimiter) http.Handler {
	var boundary meshMapService
	if service != nil {
		boundary = service
	}
	return newZigbeeNetworkMapHandler(boundary, limiter)
}

func newZigbeeNetworkMapHandler(service meshMapService, limiter *ratelimiter.DeviceRateLimiter) http.Handler {
	h := &meshMapHandlers{service: service, limiter: limiter, allowed: allowedOriginsMap()}
	return http.HandlerFunc(h.serve)
}

func (h *meshMapHandlers) serve(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	if _, ok := auth.GetUserFromContext(r); !ok {
		writeMeshMapError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	switch r.Method {
	case http.MethodGet:
		if h.service == nil {
			writeMeshMapError(w, http.StatusServiceUnavailable, "service_unavailable")
			return
		}
		writeMeshMapJSON(w, http.StatusOK, h.service.State())
	case http.MethodPost:
		h.refresh(w, r)
	default:
		w.Header().Set("Allow", "GET, POST")
		writeMeshMapError(w, http.StatusMethodNotAllowed, "method_not_allowed")
	}
}

func (h *meshMapHandlers) refresh(w http.ResponseWriter, r *http.Request) {
	if cookie, err := r.Cookie(auth.CookieNameSession); err == nil && cookie.Value != "" {
		origin := r.Header.Get("Origin")
		if origin == "" || origin == "null" || !h.allowed[origin] || r.Header.Get("X-NodeHerder-Request") != "1" {
			writeMeshMapError(w, http.StatusForbidden, "csrf_rejected")
			return
		}
	}
	if h.service == nil {
		writeMeshMapError(w, http.StatusServiceUnavailable, "service_unavailable")
		return
	}
	if r.Body != nil && r.Body != http.NoBody {
		var body struct{}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			writeMeshMapError(w, http.StatusBadRequest, "invalid_request")
			return
		}
		var extra any
		if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
			writeMeshMapError(w, http.StatusBadRequest, "invalid_request")
			return
		}
	}
	if h.service.State().Status == meshmap.StatusRequesting {
		writeMeshMapError(w, http.StatusConflict, "request_in_progress")
		return
	}
	if h.limiter != nil && !h.limiter.AllowWrite("zigbee-network-map", meshMapRefreshInterval) {
		writeMeshMapError(w, http.StatusTooManyRequests, "too_many_requests")
		return
	}
	state, err := h.service.Request()
	if err != nil {
		switch {
		case errors.Is(err, meshmap.ErrRequestInProgress):
			writeMeshMapError(w, http.StatusConflict, "request_in_progress")
		case errors.Is(err, meshmap.ErrMQTTUnavailable):
			writeMeshMapError(w, http.StatusServiceUnavailable, "mqtt_unavailable")
		case errors.Is(err, meshmap.ErrServiceClosed):
			writeMeshMapError(w, http.StatusServiceUnavailable, "service_unavailable")
		default:
			writeMeshMapError(w, http.StatusServiceUnavailable, "mqtt_unavailable")
		}
		return
	}
	writeMeshMapJSON(w, http.StatusAccepted, state)
}

func writeMeshMapJSON(w http.ResponseWriter, status int, state meshmap.State) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(state)
}

func writeMeshMapError(w http.ResponseWriter, status int, category string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "private, no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": category})
}
