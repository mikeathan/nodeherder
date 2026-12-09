package api_test

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"node-herder/internal/api"
	"node-herder/internal/backup"
	"node-herder/internal/ratelimiter"
	"node-herder/models/settings"
	"node-herder/repository"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type failingSnapshot struct{ err error }

func (f failingSnapshot) Snapshot() (storage.Snapshot, error) { return storage.Snapshot{}, f.err }

func TestSystemBackupStreamsArchive(t *testing.T) {
	file := filepath.Join(t.TempDir(), "revoked-sessions.json")
	if err := os.WriteFile(file, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := backup.NewService("2.2.0", t.TempDir(), backup.Source{Name: "revoked-sessions.json", File: file})
	handler := api.NewSystemBackupHandler(service)

	request := httptest.NewRequest(http.MethodGet, "/api/system/backup", nil)
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/gzip" {
		t.Fatalf("content type = %q", contentType)
	}
	if disposition := recorder.Header().Get("Content-Disposition"); !strings.Contains(disposition, "nodeherder-backup-2.2.0-") {
		t.Fatalf("disposition = %q", disposition)
	}
	if cache := recorder.Header().Get("Cache-Control"); cache != "no-store" {
		t.Fatalf("cache-control = %q", cache)
	}

	gz, err := gzip.NewReader(recorder.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = gz.Close() }()
	reader := tar.NewReader(gz)
	first, err := reader.Next()
	if err != nil {
		t.Fatal(err)
	}
	if first.Name != "manifest.json" {
		t.Fatalf("first entry = %q", first.Name)
	}
	if _, err := io.ReadAll(reader); err != nil {
		t.Fatal(err)
	}
}

// backupArchiveBytes builds a spec-089 archive in memory for handler tests.
func backupArchiveBytes(t *testing.T, manifest backup.Manifest, entries map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(raw)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(raw); err != nil {
		t.Fatal(err)
	}
	for name, data := range entries {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func validBackupArchive(t *testing.T) []byte {
	t.Helper()
	return backupArchiveBytes(t, backup.Manifest{
		ArchiveVersion: backup.ArchiveVersion,
		AppVersion:     "3.2.0",
		CreatedAt:      "2026-12-09T00:00:00Z",
		Sources:        []string{"settings.db"},
	}, map[string][]byte{"data/settings.db": []byte("db-bytes")})
}

func TestBackupRestoreValidateReportsManifestWithoutStaging(t *testing.T) {
	dataDir := t.TempDir()
	maintenance := api.NewBackupMaintenance(nil, nil, nil, nil, dataDir)

	request := httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/validate", bytes.NewReader(validBackupArchive(t)))
	recorder := httptest.NewRecorder()
	api.NewBackupRestoreValidateHandler(maintenance).ServeHTTP(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	var summary api.BackupManifestSummary
	if err := json.Unmarshal(recorder.Body.Bytes(), &summary); err != nil {
		t.Fatal(err)
	}
	if summary.AppVersion != "3.2.0" || summary.CreatedAt != "2026-12-09T00:00:00Z" {
		t.Fatalf("summary = %+v", summary)
	}
	if _, err := os.Stat(backup.StagedRestorePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("validate must not stage, stat err = %v", err)
	}
}

func TestBackupRestoreStageThenDiscard(t *testing.T) {
	dataDir := t.TempDir()
	maintenance := api.NewBackupMaintenance(nil, nil, nil, nil, dataDir)

	request := httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/stage", bytes.NewReader(validBackupArchive(t)))
	recorder := httptest.NewRecorder()
	api.NewBackupRestoreStageHandler(maintenance).ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK {
		t.Fatalf("stage status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	stagedPath := backup.StagedRestorePath(dataDir)
	contents, err := os.ReadFile(stagedPath)
	if err != nil {
		t.Fatalf("staged file missing: %v", err)
	}
	if string(contents) == "" {
		t.Fatal("staged file empty")
	}

	statusRecorder := httptest.NewRecorder()
	api.NewBackupStatusHandler(maintenance).ServeHTTP(statusRecorder, httptest.NewRequest(http.MethodGet, "/api/system/backup/status", nil))
	var status api.BackupStatusResponse
	if err := json.Unmarshal(statusRecorder.Body.Bytes(), &status); err != nil {
		t.Fatal(err)
	}
	if !status.StagedRestore.Present {
		t.Fatalf("status should report staged restore: %+v", status)
	}

	discardRecorder := httptest.NewRecorder()
	api.NewBackupRestoreDiscardHandler(maintenance).ServeHTTP(discardRecorder, httptest.NewRequest(http.MethodDelete, "/api/system/backup/restore/staged", nil))
	if discardRecorder.Code != http.StatusOK {
		t.Fatalf("discard status = %d, body %s", discardRecorder.Code, discardRecorder.Body.String())
	}
	if _, err := os.Stat(stagedPath); !os.IsNotExist(err) {
		t.Fatalf("staged file should be discarded, stat err = %v", err)
	}
}

func TestBackupRestoreRejectsInvalidAndKeyBearingArchives(t *testing.T) {
	dataDir := t.TempDir()
	maintenance := api.NewBackupMaintenance(nil, nil, nil, nil, dataDir)
	stage := api.NewBackupRestoreStageHandler(maintenance)

	garbage := httptest.NewRecorder()
	stage.ServeHTTP(garbage, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/stage", strings.NewReader("not an archive")))
	if garbage.Code != http.StatusBadRequest {
		t.Fatalf("garbage status = %d, want 400, body %s", garbage.Code, garbage.Body.String())
	}

	keyed := backupArchiveBytes(t, backup.Manifest{
		ArchiveVersion: backup.ArchiveVersion,
		IncludeKeys:    true,
	}, map[string][]byte{"data/settings.db": []byte("db"), "keys/integration/secret": []byte("k")})
	keyedRecorder := httptest.NewRecorder()
	stage.ServeHTTP(keyedRecorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/stage", bytes.NewReader(keyed)))
	if keyedRecorder.Code != http.StatusConflict {
		t.Fatalf("keyed status = %d, want 409, body %s", keyedRecorder.Code, keyedRecorder.Body.String())
	}
	if _, err := os.Stat(backup.StagedRestorePath(dataDir)); !os.IsNotExist(err) {
		t.Fatalf("rejected archives must not stage, stat err = %v", err)
	}
}

// TestBackupStreamingRoutesAreProtectedAndUnboundedByDefaultLimit proves
// BE-05/NH-03 at the router level: protected middleware runs before the body
// is read, and POSTStreaming routes are not wrapped in the 1 MiB limit — the
// handler's own 2 GiB cap governs instead.
func TestBackupStreamingRoutesAreProtectedAndUnboundedByDefaultLimit(t *testing.T) {
	router := api.NewRouter()
	router.UseProtected(func(http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusUnauthorized) })
	})
	streamingHandlerCalled := false
	router.POSTStreaming("/api/system/backup/restore/validate", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		streamingHandlerCalled = true
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if len(body) != 2<<20 {
			t.Errorf("streaming body length = %d, want 2 MiB (not limited to 1 MiB)", len(body))
		}
		w.WriteHeader(http.StatusOK)
	}))
	router.POST("/api/system/backup/config", http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Error("protected config handler called without auth")
	}))

	// Unauthorized: never reaches either handler, even with a streaming body.
	response := httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/validate", strings.NewReader("x")))
	if response.Code != http.StatusUnauthorized || streamingHandlerCalled {
		t.Fatalf("unauthorized streaming status = %d, called = %v", response.Code, streamingHandlerCalled)
	}
	response = httptest.NewRecorder()
	router.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/system/backup/config", strings.NewReader("x")))
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("unauthorized config status = %d, want 401", response.Code)
	}

	// Authorized: a fresh router with permissive protected middleware; the
	// 2 MiB body passes the streaming wrapper untouched. (Middleware is
	// composed once when routes are registered.)
	openRouter := api.NewRouter()
	openRouter.UseProtected(func(next http.Handler) http.Handler { return next })
	openRouter.POSTStreaming("/api/system/backup/restore/validate", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		streamingHandlerCalled = true
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		if len(body) != 2<<20 {
			t.Errorf("streaming body length = %d, want 2 MiB (not limited to 1 MiB)", len(body))
		}
		w.WriteHeader(http.StatusOK)
	}))
	response = httptest.NewRecorder()
	openRouter.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/validate", strings.NewReader(strings.Repeat("x", 2<<20))))
	if response.Code != http.StatusOK || !streamingHandlerCalled {
		t.Fatalf("streaming status = %d, called = %v; want 200/true", response.Code, streamingHandlerCalled)
	}
}

func TestBackupConfigHandlerPersistsAndValidates(t *testing.T) {
	repo, err := repository.NewFileSettingsRepoFromFile(filepath.Join(t.TempDir(), "settings.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = repo.Close() }()
	cache, err := settings.NewAppConfigCache(repo, nil)
	if err != nil {
		t.Fatal(err)
	}
	maintenance := api.NewBackupMaintenance(nil, cache, nil, nil, t.TempDir())
	handler := api.NewBackupConfigHandler(maintenance)

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/config",
		strings.NewReader(`{"enabled":true,"retentionCount":3}`)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, body %s", recorder.Code, recorder.Body.String())
	}
	saved := cache.LoadBackupConfig()
	if !saved.Enabled || saved.RetentionCount != 3 {
		t.Fatalf("saved config = %+v, want enabled/3", saved)
	}

	invalid := httptest.NewRecorder()
	handler.ServeHTTP(invalid, httptest.NewRequest(http.MethodPost, "/api/system/backup/config",
		strings.NewReader(`{"enabled":true,"retentionCount":99}`)))
	if invalid.Code != http.StatusBadRequest {
		t.Fatalf("invalid status = %d, want 400, body %s", invalid.Code, invalid.Body.String())
	}

	// Missing fields and unknown fields are rejected, matching the OpenAPI schema.
	for _, body := range []string{
		`{"retentionCount":3}`,
		`{"enabled":true}`,
		`{"enabled":true,"retentionCount":3,"bogus":1}`,
	} {
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/config", strings.NewReader(body)))
		if recorder.Code != http.StatusBadRequest {
			t.Fatalf("body %s: status = %d, want 400, body %s", body, recorder.Code, recorder.Body.String())
		}
	}
	if saved := cache.LoadBackupConfig(); saved.RetentionCount != 3 {
		t.Fatalf("invalid save must not persist, got %+v", saved)
	}
}

func TestBackupValidateThenStageHaveSeparateRateLimits(t *testing.T) {
	dataDir := t.TempDir()
	maintenance := api.NewBackupMaintenance(nil, nil,
		ratelimiter.NewWindowRateLimiter(1, 10*time.Second),
		ratelimiter.NewWindowRateLimiter(1, 10*time.Second), dataDir)
	archive := validBackupArchive(t)

	validate := api.NewBackupRestoreValidateHandler(maintenance)
	stage := api.NewBackupRestoreStageHandler(maintenance)

	recorder := httptest.NewRecorder()
	validate.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/validate", bytes.NewReader(archive)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("validate status = %d, body %s", recorder.Code, recorder.Body.String())
	}

	// The normal UI flow stages immediately after validating; a shared limiter
	// would 429 here (review M1).
	recorder = httptest.NewRecorder()
	stage.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/stage", bytes.NewReader(archive)))
	if recorder.Code != http.StatusOK {
		t.Fatalf("stage-after-validate status = %d, body %s", recorder.Code, recorder.Body.String())
	}

	// Each endpoint throttles independently on its second rapid call.
	recorder = httptest.NewRecorder()
	validate.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/validate", bytes.NewReader(archive)))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("second validate status = %d, want 429", recorder.Code)
	}
	recorder = httptest.NewRecorder()
	stage.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/stage", bytes.NewReader(archive)))
	if recorder.Code != http.StatusTooManyRequests {
		t.Fatalf("second stage status = %d, want 429", recorder.Code)
	}
}

func TestBackupUploadTooLarge(t *testing.T) {
	maintenance := api.NewBackupMaintenance(nil, nil, nil, nil, t.TempDir())
	maintenance.UploadLimit = 8

	recorder := httptest.NewRecorder()
	api.NewBackupRestoreStageHandler(maintenance).ServeHTTP(recorder,
		httptest.NewRequest(http.MethodPost, "/api/system/backup/restore/stage", bytes.NewReader(validBackupArchive(t))))
	if recorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want 413, body %s", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "archive_too_large") {
		t.Fatalf("body = %s, want archive_too_large category", recorder.Body.String())
	}
}

func TestSystemBackupReportsBusy(t *testing.T) {
	file := filepath.Join(t.TempDir(), "revoked-sessions.json")
	if err := os.WriteFile(file, []byte("[]"), 0o600); err != nil {
		t.Fatal(err)
	}
	service := backup.NewService("test", t.TempDir(), backup.Source{Name: "revoked-sessions.json", File: file})
	first, err := service.Prepare()
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()

	recorder := httptest.NewRecorder()
	api.NewSystemBackupHandler(service).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/system/backup", nil))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409", recorder.Code)
	}
}

func TestSystemBackupReportsPreparationFailure(t *testing.T) {
	service := backup.NewService("test", t.TempDir(), backup.Source{Name: "settings.db", Snapshotter: failingSnapshot{err: errors.New("unavailable")}})
	recorder := httptest.NewRecorder()
	api.NewSystemBackupHandler(service).ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/system/backup", nil))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", recorder.Code)
	}
}
