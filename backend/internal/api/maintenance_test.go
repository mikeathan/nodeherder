package api_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"node-herder/internal/api"
	"node-herder/internal/automations"
	"node-herder/internal/fs"
	"node-herder/internal/ratelimiter"
	"node-herder/internal/spatialhistory"
	"node-herder/internal/systemhealth"
	"node-herder/mocks"
	"node-herder/models/logging"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func purgeRequest(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/history/purge", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.NewPurgeMetricsHandler(ratelimiter.NewWindowRateLimiter(10, time.Minute), mocks.NewMockAppStore()).ServeHTTP(w, req)
	return w
}

func TestPurgeMetricsValidatesCutoff(t *testing.T) {
	cases := []struct {
		name string
		body string
		want int
	}{
		{"missing", `{}`, http.StatusBadRequest},
		{"malformed", `{"before":"yesterday"}`, http.StatusBadRequest},
		{"future", `{"before":"2999-01-01T00:00:00Z"}`, http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := purgeRequest(t, tc.body).Code; got != tc.want {
				t.Fatalf("status = %d, want %d", got, tc.want)
			}
		})
	}
}

func TestPurgeMetricsAcceptsExplicitPastCutoff(t *testing.T) {
	before := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	w := purgeRequest(t, `{"before":"`+before+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var response api.PurgeMetricsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.PurgedBefore != before {
		t.Fatalf("purgedBefore = %q, want %q", response.PurgedBefore, before)
	}
}

type fakeSpatialPurger struct {
	calls  int
	before time.Time
	err    error
}

func (f *fakeSpatialPurger) PurgeSpatialHistory(before time.Time) error {
	f.calls++
	f.before = before
	return f.err
}

func spatialPurgeRequest(t *testing.T, handler http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/spatial/history/purge", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestPurgeSpatialHistoryAcceptsPastCutoffAndInvalidatesUsage(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "spatial.db")
	if err := os.WriteFile(path, make([]byte, 40), 0o600); err != nil {
		t.Fatal(err)
	}
	usage := systemhealth.NewStorageUsageProvider(dir, t.TempDir(), nil, 7)
	initial := usage.Usage().Entries[1].Bytes
	if initial != 40 {
		t.Fatalf("initial spatial usage = %d, want 40", initial)
	}
	purger := &fakeSpatialPurger{}
	handler := api.NewPurgeSpatialHistoryHandler(ratelimiter.NewWindowRateLimiter(5, time.Minute), purger, usage)
	before := time.Now().UTC().Add(-24 * time.Hour).Truncate(time.Second).Format(time.RFC3339)
	// Shrink the file so a stale cached report would remain visible unless invalidated.
	if err := os.WriteFile(path, make([]byte, 10), 0o600); err != nil {
		t.Fatal(err)
	}
	w := spatialPurgeRequest(t, handler, `{"before":"`+before+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var response api.PurgeSpatialHistoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.PurgedBefore != before || response.PurgedAt == "" {
		t.Fatalf("response = %+v", response)
	}
	if purger.calls != 1 || purger.before.Format(time.RFC3339) != before {
		t.Fatalf("purger calls=%d before=%s", purger.calls, purger.before)
	}
	if got := usage.Usage().Entries[1].Bytes; got != 10 {
		t.Fatalf("usage after purge = %d, want 10", got)
	}
}

func TestPurgeSpatialHistoryValidatesCutoff(t *testing.T) {
	cases := []struct {
		name        string
		contentType string
		body        string
		want        int
	}{
		{"missing", "application/json", `{}`, http.StatusBadRequest},
		{"malformed", "application/json", `{"before":"yesterday"}`, http.StatusBadRequest},
		{"future", "application/json", `{"before":"2999-01-01T00:00:00Z"}`, http.StatusBadRequest},
		{"non-json content type", "text/plain", `{"before":"2026-01-01T00:00:00Z"}`, http.StatusUnsupportedMediaType},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			purger := &fakeSpatialPurger{}
			handler := api.NewPurgeSpatialHistoryHandler(ratelimiter.NewWindowRateLimiter(10, time.Minute), purger, nil)
			req := httptest.NewRequest(http.MethodPost, "/api/spatial/history/purge", bytes.NewBufferString(tc.body))
			req.Header.Set("Content-Type", tc.contentType)
			w := httptest.NewRecorder()
			handler.ServeHTTP(w, req)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d: %s", w.Code, tc.want, w.Body.String())
			}
			if purger.calls != 0 {
				t.Fatalf("invalid request called purger %d times", purger.calls)
			}
		})
	}
}

func TestPurgeSpatialHistoryRateLimitsAndBoundsErrors(t *testing.T) {
	before := time.Now().UTC().Add(-24 * time.Hour).Format(time.RFC3339)
	body := `{"before":"` + before + `"}`

	limitedPurger := &fakeSpatialPurger{}
	limited := api.NewPurgeSpatialHistoryHandler(ratelimiter.NewWindowRateLimiter(1, time.Minute), limitedPurger, nil)
	if w := spatialPurgeRequest(t, limited, body); w.Code != http.StatusOK {
		t.Fatalf("first status = %d", w.Code)
	}
	if w := spatialPurgeRequest(t, limited, body); w.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", w.Code)
	}
	if limitedPurger.calls != 1 {
		t.Fatalf("rate-limited calls = %d, want 1", limitedPurger.calls)
	}

	unavailable := api.NewPurgeSpatialHistoryHandler(
		ratelimiter.NewWindowRateLimiter(5, time.Minute),
		&fakeSpatialPurger{err: spatialhistory.ErrUnavailable},
		nil,
	)
	if w := spatialPurgeRequest(t, unavailable, body); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503", w.Code)
	}

	failing := api.NewPurgeSpatialHistoryHandler(
		ratelimiter.NewWindowRateLimiter(5, time.Minute),
		&fakeSpatialPurger{err: errors.New("secret disk error")},
		nil,
	)
	w := spatialPurgeRequest(t, failing, body)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("failure status = %d, want 500", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret disk error") {
		t.Fatalf("failure leaked internal detail: %s", w.Body.String())
	}
}

type fakeAutomationHistoryTotals struct {
	calls       int
	runs        int
	automations int
}

func (f *fakeAutomationHistoryTotals) AutomationHistoryTotals() (int, int) {
	f.calls++
	return f.runs, f.automations
}

func TestAutomationHistorySummaryReturnsAuthoritativeCounts(t *testing.T) {
	totals := &fakeAutomationHistoryTotals{runs: 9, automations: 4}
	handler := api.NewAutomationHistorySummaryHandler(totals)
	req := httptest.NewRequest(http.MethodGet, "/api/automations/history/summary", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var response api.ClearAutomationHistoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.Runs != 9 || response.Automations != 4 || totals.calls != 1 {
		t.Fatalf("response=%+v calls=%d", response, totals.calls)
	}
	unavailable := api.NewAutomationHistorySummaryHandler(nil)
	req = httptest.NewRequest(http.MethodGet, "/api/automations/history/summary", nil)
	w = httptest.NewRecorder()
	unavailable.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503", w.Code)
	}
}

type fakeAutomationHistoryClearer struct {
	calls  int
	result automations.AutomationHistoryClearResult
	err    error
}

func (f *fakeAutomationHistoryClearer) ClearAllAutomationHistory() (automations.AutomationHistoryClearResult, error) {
	f.calls++
	return f.result, f.err
}

func clearAutomationHistoryRequest(handler http.Handler) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/automations/history/clear", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	return w
}

func TestClearAutomationHistoryReturnsCounts(t *testing.T) {
	clearer := &fakeAutomationHistoryClearer{result: automations.AutomationHistoryClearResult{Runs: 7, Automations: 3}}
	handler := api.NewClearAutomationHistoryHandler(ratelimiter.NewWindowRateLimiter(5, time.Minute), clearer)
	w := clearAutomationHistoryRequest(handler)
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	var response api.ClearAutomationHistoryResponse
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if response.Runs != 7 || response.Automations != 3 || clearer.calls != 1 {
		t.Fatalf("response=%+v calls=%d", response, clearer.calls)
	}
}

func TestClearAutomationHistoryRateLimitsAndBoundsErrors(t *testing.T) {
	limited := &fakeAutomationHistoryClearer{result: automations.AutomationHistoryClearResult{Runs: 1, Automations: 1}}
	handler := api.NewClearAutomationHistoryHandler(ratelimiter.NewWindowRateLimiter(1, time.Minute), limited)
	if w := clearAutomationHistoryRequest(handler); w.Code != http.StatusOK {
		t.Fatalf("first status = %d", w.Code)
	}
	if w := clearAutomationHistoryRequest(handler); w.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", w.Code)
	}
	if limited.calls != 1 {
		t.Fatalf("rate-limited calls = %d, want 1", limited.calls)
	}

	unavailable := api.NewClearAutomationHistoryHandler(ratelimiter.NewWindowRateLimiter(5, time.Minute), nil)
	if w := clearAutomationHistoryRequest(unavailable); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503", w.Code)
	}

	failing := api.NewClearAutomationHistoryHandler(
		ratelimiter.NewWindowRateLimiter(5, time.Minute),
		&fakeAutomationHistoryClearer{err: errors.New("secret database path")},
	)
	w := clearAutomationHistoryRequest(failing)
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("failure status = %d, want 500", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret database path") {
		t.Fatalf("failure leaked internal detail: %s", w.Body.String())
	}
}

func TestLogFileDeleteRemovesNamedArchive(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "nodeherder.log"), []byte("log"), 0o600); err != nil {
		t.Fatalf("write fixture: %v", err)
	}
	t.Chdir(dir)
	file := "nodeherder.log"
	fsys := fs.NewFileSystem(fs.WithFileWalker(mocks.NewMockWalker([]string{file})))
	body, err := json.Marshal(logging.NewFileLogRequest(file, logging.DeleteAction))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/logfile", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.NewLogFileHandler(fsys).ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Fatalf("file still exists or stat failed: %v", err)
	}
}

func TestLogFileDeleteRejectsTraversal(t *testing.T) {
	fsys := fs.NewFileSystem()
	body, _ := json.Marshal(logging.NewFileLogRequest("../secret.log", logging.DeleteAction))
	req := httptest.NewRequest(http.MethodPost, "/api/logfile", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	api.NewLogFileHandler(fsys).ServeHTTP(w, req)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", w.Code)
	}
}
