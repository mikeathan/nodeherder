package api_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"node-herder/internal/api"
	"node-herder/internal/ratelimiter"
	"node-herder/internal/storage/compaction"
	"node-herder/internal/systemhealth"
	"node-herder/utils/storage"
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

type fakeCompactor struct {
	result storage.CompactionResult
	err    error
	calls  int
}

func (f *fakeCompactor) CompactMetrics() (storage.CompactionResult, error) {
	f.calls++
	return f.result, f.err
}

func TestSystemStorageCompactHandlerReportsFreedBytesAndInvalidatesUsage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.db")
	if err := os.WriteFile(path, make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := systemhealth.NewStorageUsageProvider(dir, t.TempDir(), func() int { return 30 }, 2)
	initial := provider.Usage().Entries[0].Bytes
	compactor := &fakeCompactor{result: storage.CompactionResult{Before: 100, After: 20}}
	handler := api.NewSystemStorageCompactHandler(ratelimiter.NewWindowRateLimiter(1, time.Minute), compactor, provider)

	if err := os.WriteFile(path, make([]byte, 20), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var body struct {
		Before int64 `json:"before"`
		After  int64 `json:"after"`
		Freed  int64 `json:"freed"`
	}
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body.Before != 100 || body.After != 20 || body.Freed != 80 {
		t.Fatalf("body = %+v", body)
	}
	if compactor.calls != 1 {
		t.Fatalf("compaction calls = %d, want 1", compactor.calls)
	}
	if got := provider.Usage().Entries[0].Bytes; got != 20 || initial != 100 {
		t.Fatalf("usage after compaction = %d, initial = %d", got, initial)
	}
}

func TestSystemStorageCompactHandlerRateLimitsRepeatedRequests(t *testing.T) {
	dir := t.TempDir()
	provider := systemhealth.NewStorageUsageProvider(dir, t.TempDir(), func() int { return 30 }, 2)
	compactor := &fakeCompactor{result: storage.CompactionResult{Before: 10, After: 5}}
	handler := api.NewSystemStorageCompactHandler(ratelimiter.NewWindowRateLimiter(1, time.Minute), compactor, provider)
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact", nil))
		if w.Code != want {
			t.Fatalf("request %d status = %d, want %d", i+1, w.Code, want)
		}
	}
	if compactor.calls != 1 {
		t.Fatalf("compaction calls = %d, want 1", compactor.calls)
	}
}

func TestSystemStorageCompactHandlerReturnsBusyWhenSnapshotsDoNotDrain(t *testing.T) {
	dir := t.TempDir()
	provider := systemhealth.NewStorageUsageProvider(dir, t.TempDir(), func() int { return 30 }, 2)
	handler := api.NewSystemStorageCompactHandler(
		ratelimiter.NewWindowRateLimiter(1, time.Minute),
		&fakeCompactor{err: storage.ErrDatabaseBusy},
		provider,
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact", nil))
	if w.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", w.Code)
	}
	var body map[string]string
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "compaction_busy" {
		t.Fatalf("error = %q", body["error"])
	}
}

type fakeDatabaseCompactor struct {
	results []compaction.OnlineResult
	err     error
	calls   int
}

func (f *fakeDatabaseCompactor) CompactAll() ([]compaction.OnlineResult, error) {
	f.calls++
	return f.results, f.err
}

func TestSystemStorageCompactAllHandlerReportsPerDatabaseAndInvalidatesUsage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "metrics.db")
	if err := os.WriteFile(path, make([]byte, 100), 0o600); err != nil {
		t.Fatal(err)
	}
	provider := systemhealth.NewStorageUsageProvider(dir, t.TempDir(), func() int { return 30 }, 2)
	_ = provider.Usage()
	compactor := &fakeDatabaseCompactor{results: []compaction.OnlineResult{
		{ID: "metrics", Label: "Metrics database", Before: 100, After: 20, Freed: 80},
		{ID: "devices", Label: "Device state", Before: 10, After: 10, Freed: 0},
	}}
	handler := api.NewSystemStorageCompactAllHandler(ratelimiter.NewWindowRateLimiter(1, time.Minute), compactor, provider)
	if err := os.WriteFile(path, make([]byte, 20), 0o600); err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact/all", nil))
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", w.Code, w.Body.String())
	}
	var body api.SystemStorageCompactAllResponse
	if err := json.NewDecoder(w.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if len(body.Results) != 2 || body.Before != 110 || body.After != 30 || body.Freed != 80 {
		t.Fatalf("response = %+v", body)
	}
	if compactor.calls != 1 || provider.Usage().Entries[0].Bytes != 20 {
		t.Fatalf("calls=%d usage=%d", compactor.calls, provider.Usage().Entries[0].Bytes)
	}
}

func TestSystemStorageCompactAllHandlerMapsBusyRateAndFailure(t *testing.T) {
	busy := api.NewSystemStorageCompactAllHandler(
		ratelimiter.NewWindowRateLimiter(10, time.Minute),
		&fakeDatabaseCompactor{err: errors.Join(errors.New("wrap"), storage.ErrDatabaseBusy)},
		nil,
	)
	w := httptest.NewRecorder()
	busy.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact/all", nil))
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "compaction_busy") {
		t.Fatalf("busy status=%d body=%s", w.Code, w.Body.String())
	}

	failing := api.NewSystemStorageCompactAllHandler(
		ratelimiter.NewWindowRateLimiter(10, time.Minute),
		&fakeDatabaseCompactor{err: errors.New("secret disk path")},
		nil,
	)
	w = httptest.NewRecorder()
	failing.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact/all", nil))
	if w.Code != http.StatusInternalServerError || !strings.Contains(w.Body.String(), "compaction_failed") {
		t.Fatalf("failure status=%d body=%s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Fatalf("failure leaked detail: %s", w.Body.String())
	}

	limited := api.NewSystemStorageCompactAllHandler(
		ratelimiter.NewWindowRateLimiter(1, time.Minute),
		&fakeDatabaseCompactor{},
		nil,
	)
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		w = httptest.NewRecorder()
		limited.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact/all", nil))
		if w.Code != want {
			t.Fatalf("request %d status = %d, want %d", i+1, w.Code, want)
		}
	}

	unavailable := api.NewSystemStorageCompactAllHandler(ratelimiter.NewWindowRateLimiter(1, time.Minute), nil, nil)
	w = httptest.NewRecorder()
	unavailable.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact/all", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("nil compactor status = %d, want 503", w.Code)
	}
}

func TestSystemStorageCompactHandlerReturnsBoundedFailure(t *testing.T) {
	dir := t.TempDir()
	provider := systemhealth.NewStorageUsageProvider(dir, t.TempDir(), func() int { return 30 }, 2)
	handler := api.NewSystemStorageCompactHandler(
		ratelimiter.NewWindowRateLimiter(1, time.Minute),
		&fakeCompactor{err: errors.New("disk full")},
		provider,
	)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/api/system/storage/compact", nil))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", w.Code)
	}
	raw := w.Body.String()
	var body map[string]string
	if err := json.NewDecoder(strings.NewReader(raw)).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if body["error"] != "compaction_failed" {
		t.Fatalf("error = %q", body["error"])
	}
	if strings.Contains(raw, "disk full") {
		t.Fatal("raw failure leaked into the response")
	}
}
