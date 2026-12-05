package api

import (
	"encoding/json"
	"net/http"

	"node-herder/internal/systemhealth"
)

// NewSystemStorageHandler reports read-only data-directory usage from the shared
// cached provider. It never exposes file contents or paths.
func NewSystemStorageHandler(usage *systemhealth.StorageUsageProvider) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(usage.Usage())
	})
}
