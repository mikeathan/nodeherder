package api

import (
	"encoding/json"
	"net/http"

	"node-herder/internal/integrations"
)

// AutomationSignalCatalog reads the sanitized integration signal catalog without provider I/O.
type AutomationSignalCatalog interface {
	SignalCatalog() (integrations.SignalCatalogDTO, error)
}

// NewAutomationSignalsHandler exposes configured integration signal descriptors and projected
// values to the authenticated automation editor. The route is protected by the router's session
// middleware; the handler adds no provider work, credentials or raw resource payloads.
func NewAutomationSignalsHandler(catalog AutomationSignalCatalog) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "private, no-store")
		if catalog == nil {
			writeJSONError(w, http.StatusServiceUnavailable, "integration signals are unavailable")
			return
		}
		result, err := catalog.SignalCatalog()
		if err != nil {
			writeJSONError(w, http.StatusServiceUnavailable, "integration signals are unavailable")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(result); err != nil {
			// Headers are already committed; a broken client cannot be answered with a new status.
			return
		}
	})
}
