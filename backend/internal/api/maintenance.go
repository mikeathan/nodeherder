package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"node-herder/internal/automations"
	"node-herder/internal/ratelimiter"
	"node-herder/internal/spatialhistory"
	"node-herder/internal/systemhealth"
	"node-herder/store"
	"node-herder/utils"
	"time"
)

// PurgeMetricsRequest is the explicit scope for a history delete. `Before` is RFC3339 and
// must not be in the future; the handler never accepts a relative "last N days" value.
type PurgeMetricsRequest struct {
	Before string `json:"before"`
}

// PurgeHistoryResponse reports the accepted cutoff so the UI can confirm what was deleted.
type PurgeHistoryResponse struct {
	PurgedBefore string `json:"purgedBefore"`
	PurgedAt     string `json:"purgedAt"`
}

// PurgeMetricsResponse is the metrics-history purge response wire shape.
type PurgeMetricsResponse = PurgeHistoryResponse

// PurgeSpatialHistoryResponse is the position-history purge response wire shape.
type PurgeSpatialHistoryResponse = PurgeHistoryResponse

// validatePurgeCutoff validates the shared explicit-cutoff contract for history purge
// routes. It writes a plain-text error response and returns false when the request is
// rejected, so callers make no storage changes.
func validatePurgeCutoff(w http.ResponseWriter, r *http.Request) (time.Time, bool) {
	if !utils.IsJSONContentType(r.Header.Get("Content-Type")) {
		http.Error(w, "Content-Type header is not application/json", http.StatusUnsupportedMediaType)
		return time.Time{}, false
	}
	var request PurgeMetricsRequest
	if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
		http.Error(w, "Invalid request body", http.StatusBadRequest)
		return time.Time{}, false
	}
	before, err := time.Parse(time.RFC3339, request.Before)
	if err != nil || before.IsZero() {
		http.Error(w, "before must be an RFC3339 timestamp", http.StatusBadRequest)
		return time.Time{}, false
	}
	now := time.Now()
	if before.After(now) {
		http.Error(w, "before must not be in the future", http.StatusBadRequest)
		return time.Time{}, false
	}
	return before, true
}

// PurgeMetricsHandler deletes readings older than an explicit cutoff. It is a destructive
// operation: the route is authenticated, the cutoff is validated, and the result is logged.
type PurgeMetricsHandler struct {
	limiter *ratelimiter.WindowRateLimiter
	store   store.AppStore
}

// NewPurgeMetricsHandler builds the history purge handler around the application store.
func NewPurgeMetricsHandler(limiter *ratelimiter.WindowRateLimiter, appStore store.AppStore) *PurgeMetricsHandler {
	return &PurgeMetricsHandler{limiter: limiter, store: appStore}
}

func (h *PurgeMetricsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if !h.limiter.Allow() {
		http.Error(w, "Too many purge requests", http.StatusTooManyRequests)
		return
	}
	before, ok := validatePurgeCutoff(w, r)
	if !ok {
		return
	}
	if err := h.store.PurgeMetricsBefore(before); err != nil {
		utils.LogErrorf("PurgeMetricsHandler: purge before %s failed: %s", before.Format(time.RFC3339), err.Error())
		http.Error(w, "Could not delete history", http.StatusInternalServerError)
		return
	}
	utils.LogWarnf("PurgeMetricsHandler: deleted readings before %s", before.Format(time.RFC3339))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(PurgeMetricsResponse{
		PurgedBefore: before.UTC().Format(time.RFC3339),
		PurgedAt:     time.Now().UTC().Format(time.RFC3339),
	})
}

// SpatialHistoryPurger deletes stored position chunks before an explicit cutoff.
type SpatialHistoryPurger interface {
	PurgeSpatialHistory(before time.Time) error
}

// NewPurgeSpatialHistoryHandler builds the authenticated position-history purge action.
// It is rate-limited like metrics purge, serialises with the recorder through the
// controller, invalidates cached storage usage on success, and returns bounded errors.
func NewPurgeSpatialHistoryHandler(limiter *ratelimiter.WindowRateLimiter, purger SpatialHistoryPurger, usage *systemhealth.StorageUsageProvider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			http.Error(w, "Too many purge requests", http.StatusTooManyRequests)
			return
		}
		before, ok := validatePurgeCutoff(w, r)
		if !ok {
			return
		}
		if purger == nil {
			http.Error(w, "Spatial history is unavailable", http.StatusServiceUnavailable)
			return
		}
		if err := purger.PurgeSpatialHistory(before); err != nil {
			if errors.Is(err, spatialhistory.ErrUnavailable) {
				http.Error(w, "Spatial history is unavailable", http.StatusServiceUnavailable)
				return
			}
			utils.LogErrorf("PurgeSpatialHistoryHandler: purge before %s failed: %s", before.Format(time.RFC3339), err.Error())
			http.Error(w, "Could not delete position history", http.StatusInternalServerError)
			return
		}
		if usage != nil {
			usage.Invalidate()
		}
		utils.LogWarnf("PurgeSpatialHistoryHandler: deleted position history before %s", before.Format(time.RFC3339))
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_ = json.NewEncoder(w).Encode(PurgeSpatialHistoryResponse{
			PurgedBefore: before.UTC().Format(time.RFC3339),
			PurgedAt:     time.Now().UTC().Format(time.RFC3339),
		})
	})
}

// AutomationHistoryClearer clears every automation's retained run history.
type AutomationHistoryClearer interface {
	ClearAllAutomationHistory() (automations.AutomationHistoryClearResult, error)
}

// AutomationHistoryTotals reports all retained run history, including recipes
// that are not currently published in the automation inventory.
type AutomationHistoryTotals interface {
	AutomationHistoryTotals() (runs, automations int)
}

// NewAutomationHistorySummaryHandler reports the authoritative bounded counts
// used by the cleanup confirmation before clearing history.
func NewAutomationHistorySummaryHandler(totals AutomationHistoryTotals) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if totals == nil {
			writeAutomationHistoryClearError(w, http.StatusServiceUnavailable, "history_unavailable")
			return
		}
		runs, automationCount := totals.AutomationHistoryTotals()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ClearAutomationHistoryResponse{
			Runs:        runs,
			Automations: automationCount,
		})
	})
}

// ClearAutomationHistoryResponse reports the bounded scope of a clear-all.
type ClearAutomationHistoryResponse struct {
	Runs        int `json:"runs"`
	Automations int `json:"automations"`
}

func writeAutomationHistoryClearError(w http.ResponseWriter, status int, category string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": category})
}

// NewClearAutomationHistoryHandler builds the authenticated all-history clear
// action. It is rate-limited like the other destructive maintenance routes and
// returns counts only, without paths, record content or raw internal errors.
func NewClearAutomationHistoryHandler(limiter *ratelimiter.WindowRateLimiter, clearer AutomationHistoryClearer) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if limiter != nil && !limiter.Allow() {
			writeAutomationHistoryClearError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		if clearer == nil {
			writeAutomationHistoryClearError(w, http.StatusServiceUnavailable, "history_unavailable")
			return
		}
		result, err := clearer.ClearAllAutomationHistory()
		if err != nil {
			utils.LogErrorf("ClearAutomationHistoryHandler: clear all failed: %s", err.Error())
			writeAutomationHistoryClearError(w, http.StatusInternalServerError, "history_clear_failed")
			return
		}
		utils.LogWarnf("ClearAutomationHistoryHandler: cleared %d run records across %d automations", result.Runs, result.Automations)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(ClearAutomationHistoryResponse{
			Runs:        result.Runs,
			Automations: result.Automations,
		})
	})
}
