package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"node-herder/internal/api"
	"node-herder/internal/systemhealth"
)

func TestSystemStorageHandlerReadsCurrentRetention(t *testing.T) {
	days := 30
	provider := systemhealth.NewStorageUsageProvider(t.TempDir(), t.TempDir(), func() int { return days }, 2)
	handler := api.NewSystemStorageHandler(provider)
	read := func() int {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/system/storage", nil))
		var body struct {
			MetricsDays int `json:"metricsRetentionDays"`
		}
		if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		return body.MetricsDays
	}
	if got := read(); got != 30 {
		t.Fatalf("metricsRetentionDays = %d, want 30", got)
	}
	// A fresh provider (no cache) sees a changed setting; previously the value was fixed at startup.
	days = 7
	provider = systemhealth.NewStorageUsageProvider(t.TempDir(), t.TempDir(), func() int { return days }, 2)
	handler = api.NewSystemStorageHandler(provider)
	if got := read(); got != 7 {
		t.Fatalf("metricsRetentionDays = %d, want 7 after a retention change", got)
	}
}
