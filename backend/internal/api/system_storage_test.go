package api_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"node-herder/internal/api"
)

func TestSystemStorageHandlerReadsCurrentRetention(t *testing.T) {
	t.Setenv("DATA_DIR", t.TempDir())
	t.Setenv("LOGS_DIR", t.TempDir())
	days := 30
	handler := api.NewSystemStorageHandler(func() int { return days })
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
	// A fresh handler (no cache) sees a changed setting; previously the value was fixed at startup.
	days = 7
	handler = api.NewSystemStorageHandler(func() int { return days })
	if got := read(); got != 7 {
		t.Fatalf("metricsRetentionDays = %d, want 7 after a retention change", got)
	}
}
