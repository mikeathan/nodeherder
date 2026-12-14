package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"node-herder/internal/ratelimiter"
	"node-herder/internal/storage/compaction"
	"node-herder/internal/systemhealth"
	"node-herder/utils"
	"node-herder/utils/storage"
)

// NewSystemStorageHandler reports read-only data-directory usage from the shared
// cached provider. It never exposes file contents or paths.
func NewSystemStorageHandler(usage *systemhealth.StorageUsageProvider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(usage.Usage())
	})
}

// MetricsCompactor rewrites the metrics database and reports its size before/after.
// The app store implements it; tests may supply a bounded fake.
type MetricsCompactor interface {
	CompactMetrics() (storage.CompactionResult, error)
}

// SystemStorageCompactResponse reports the reclaimed bytes without exposing paths.
type SystemStorageCompactResponse struct {
	Before int64 `json:"before"`
	After  int64 `json:"after"`
	Freed  int64 `json:"freed"`
}

// NewSystemStorageCompactHandler builds the authenticated online-compaction action.
// It is rate-limited like history purge, invalidates the cached usage report on success
// and returns a bounded error category on failure.
func NewSystemStorageCompactHandler(limiter *ratelimiter.WindowRateLimiter, compactor MetricsCompactor, usage *systemhealth.StorageUsageProvider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			writeCompactionError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		result, err := compactor.CompactMetrics()
		if err != nil {
			utils.LogErrorf("SystemStorageCompactHandler: compact metrics failed: %s", err.Error())
			if errors.Is(err, storage.ErrDatabaseBusy) {
				writeCompactionError(w, http.StatusConflict, "compaction_busy")
				return
			}
			writeCompactionError(w, http.StatusInternalServerError, "compaction_failed")
			return
		}
		usage.Invalidate()
		utils.LogInfof("SystemStorageCompactHandler: metrics database %d -> %d bytes", result.Before, result.After)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SystemStorageCompactResponse{
			Before: result.Before,
			After:  result.After,
			Freed:  result.Before - result.After,
		})
	})
}

func writeCompactionError(w http.ResponseWriter, status int, category string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": category})
}

// DatabaseCompactor compacts every supported local key-value database online.
type DatabaseCompactor interface {
	CompactAll() ([]compaction.OnlineResult, error)
}

// SystemStorageCompactAllResponse reports per-database and total compaction bytes.
type SystemStorageCompactAllResponse struct {
	Results []compaction.OnlineResult `json:"results"`
	Before  int64                     `json:"before"`
	After   int64                     `json:"after"`
	Freed   int64                     `json:"freed"`
}

// NewSystemStorageCompactAllHandler builds the authenticated all-database compaction
// action. It is rate-limited like the metrics action, serialises through the injected
// coordinator, invalidates the cached usage report on success and returns bounded error
// categories. Partial failure returns 500/409 without exposing paths or internal errors.
func NewSystemStorageCompactAllHandler(limiter *ratelimiter.WindowRateLimiter, compactor DatabaseCompactor, usage *systemhealth.StorageUsageProvider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !limiter.Allow() {
			writeCompactionError(w, http.StatusTooManyRequests, "too_many_requests")
			return
		}
		if compactor == nil {
			writeCompactionError(w, http.StatusServiceUnavailable, "compaction_unavailable")
			return
		}
		results, err := compactor.CompactAll()
		if err != nil {
			utils.LogErrorf("SystemStorageCompactAllHandler: compact databases failed: %s", err.Error())
			if errors.Is(err, storage.ErrDatabaseBusy) {
				writeCompactionError(w, http.StatusConflict, "compaction_busy")
				return
			}
			writeCompactionError(w, http.StatusInternalServerError, "compaction_failed")
			return
		}
		if results == nil {
			results = []compaction.OnlineResult{}
		}
		before, after, freed := compaction.Total(results)
		if usage != nil {
			usage.Invalidate()
		}
		utils.LogInfof("SystemStorageCompactAllHandler: compacted %d databases %d -> %d bytes", len(results), before, after)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(SystemStorageCompactAllResponse{
			Results: results,
			Before:  before,
			After:   after,
			Freed:   freed,
		})
	})
}
