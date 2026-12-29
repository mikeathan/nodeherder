package api

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"time"

	"node-herder/internal/ratelimiter"
	"node-herder/utils"
)

// MaxRequestBodyBytes bounds JSON commands, collection reports and imports.
const MaxRequestBodyBytes = 1 << 20

// LimitRequestBody rejects oversized input before any handler changes domain state.
func LimitRequestBody(next http.Handler) http.Handler {
	return limitBody(next, MaxRequestBodyBytes, nil, func(w http.ResponseWriter, tooLarge bool) {
		if tooLarge {
			writeJSONError(w, http.StatusRequestEntityTooLarge, "request body exceeds 1 MiB")
		} else {
			writeJSONError(w, http.StatusBadRequest, "failed to read request body")
		}
	})
}

// limitBody buffers at most limit bytes, then calls next. prepare runs before the
// read; reject writes the caller's envelope for a too-large or unreadable body.
func limitBody(next http.Handler, limit int64, prepare func(http.ResponseWriter), reject func(http.ResponseWriter, bool)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if prepare != nil {
			prepare(w)
		}
		if r.Body == nil || r.Body == http.NoBody {
			next.ServeHTTP(w, r)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, limit))
		_ = r.Body.Close()
		if err != nil {
			var tooLarge *http.MaxBytesError
			reject(w, errors.As(err, &tooLarge))
			return
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		next.ServeHTTP(w, r)
	})
}

// blockedOriginLogInterval limits how often one blocked origin is logged.
const blockedOriginLogInterval = 10 * time.Minute

// CORS answers preflights and adds credentialed CORS headers for FRONTEND_ALLOWED_ORIGINS.
// Other origins get no CORS headers; each is logged locally (never streamed to browsers) at most
// once per blockedOriginLogInterval, so a misbehaving page cannot flood the log or the UI.
func CORS(next http.Handler) http.Handler {
	allowedOrigins := allowedOriginsMap()
	blockedLog := ratelimiter.NewDeviceRateLimiter()
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")

		w.Header().Set("Vary", "Origin")

		if allowedOrigins[origin] {
			w.Header().Set("Access-Control-Allow-Origin", origin)
			w.Header().Set("Access-Control-Allow-Credentials", "true")
			headers := "Content-Type, Authorization, Cache-Control, Connection"
			conditionalRequests := integrationPath(r.URL.Path) || r.URL.Path == "/api/home/layout" || r.URL.Path == "/api/groups"
			if conditionalRequests || esphomePath(r.URL.Path) || r.URL.Path == "/api/zigbee/network-map/refresh" || (r.URL.Path == "/api/zigbee/firmware/check" || r.URL.Path == "/api/zigbee/firmware/update" || r.URL.Path == "/api/zigbee/firmware/update/abort") {
				headers += ", X-NodeHerder-Request"
			}
			if conditionalRequests {
				headers += ", If-Match, If-None-Match"
				w.Header().Set("Access-Control-Expose-Headers", "ETag, Retry-After, Location")
			}
			w.Header().Set("Access-Control-Allow-Headers", headers)
			w.Header().Set("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		} else if origin != "" && blockedLog.AllowWrite(origin, blockedOriginLogInterval) {
			utils.LogLocalWarnf("CORS: Blocked request from origin: %q", origin)
		}

		// Handle preflight
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}

		next.ServeHTTP(w, r)
	})
}

func allowedOriginsMap() map[string]bool {
	allowedOriginUrls := utils.GetFrontendAllowedOrigins()
	allowedOrigins := make(map[string]bool, len(allowedOriginUrls))
	for _, url := range allowedOriginUrls {
		allowedOrigins[url] = true
	}

	return allowedOrigins
}
