package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"node-herder/internal/hublocation"
	"node-herder/internal/ratelimiter"
	"node-herder/utils"
)

// LocationSearcher resolves place queries for the hub-location picker
// (spec 104). The real implementation is hublocation.Service; tests inject
// fakes at this boundary.
type LocationSearcher interface {
	Search(ctx context.Context, query string) ([]hublocation.Place, error)
}

// LocationSearchRequest is the POST body for the hub location search route.
type LocationSearchRequest struct {
	Query string `json:"query"`
}

// LocationSearchResponse is the successful search payload.
type LocationSearchResponse struct {
	Places []hublocation.Place `json:"places"`
}

// NewLocationSearchHandler serves POST /api/system/hub/location/search
// behind the protected middleware. Failures map to bounded categories
// only: upstream detail (URLs, bodies, provider text) never reaches the
// browser (NH-03/BE-05).
func NewLocationSearchHandler(limiter *ratelimiter.WindowRateLimiter, searcher LocationSearcher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.Allow() {
			writeLocationError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		var request LocationSearchRequest
		// Bounded like every other JSON endpoint; the query itself is
		// capped at 80 runes by the service.
		r.Body = http.MaxBytesReader(w, r.Body, 8<<10)
		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&request); err != nil {
			writeLocationError(w, http.StatusBadRequest, "invalid_query")
			return
		}
		if searcher == nil {
			writeLocationError(w, http.StatusServiceUnavailable, "location_search_unavailable")
			return
		}
		places, err := searcher.Search(r.Context(), request.Query)
		if errors.Is(err, hublocation.ErrInvalidQuery) {
			writeLocationError(w, http.StatusBadRequest, "invalid_query")
			return
		}
		if err != nil {
			utils.LogWarnf("hub location search failed: %v", err)
			writeLocationError(w, http.StatusBadGateway, "location_search_unavailable")
			return
		}
		if places == nil {
			places = []hublocation.Place{}
		}
		writeLocationJSON(w, http.StatusOK, LocationSearchResponse{Places: places})
	}
}

func writeLocationJSON(w http.ResponseWriter, status int, payload interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeLocationError(w http.ResponseWriter, status int, category string) {
	writeLocationJSON(w, status, map[string]string{"error": category})
}
