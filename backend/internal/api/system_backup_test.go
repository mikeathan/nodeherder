package api_test

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"node-herder/internal/api"
	"node-herder/internal/backup"
	"node-herder/utils/storage"
	"os"
	"path/filepath"
	"strings"
	"testing"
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
