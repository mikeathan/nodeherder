package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestRedactSecrets(t *testing.T) {
	clearSecrets()
	t.Cleanup(clearSecrets)
	registerSecrets("camuser", "p#ssw0rd")
	encodedUser, encodedPassword := encodeRTSPUserInfo("camuser", "p#ssw0rd")
	input := "rtsp://camuser:p#ssw0rd@host " + encodedUser + " " + encodedPassword
	got := redactSecrets(input)
	for _, secret := range []string{"camuser", "p#ssw0rd", encodedUser, encodedPassword} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret leaked in redacted output: %q", got)
		}
	}
}

func TestWriteJSONRedactsSecrets(t *testing.T) {
	clearSecrets()
	t.Cleanup(clearSecrets)
	registerSecrets("camuser", "p#ssw0rd")
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]string{"error": `url rtsp://camuser:p#ssw0rd@host`})
	if strings.Contains(rec.Body.String(), "camuser") || strings.Contains(rec.Body.String(), "p#ssw0rd") {
		t.Fatalf("writeJSON leaked a secret: %s", rec.Body.String())
	}
	if !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("writeJSON produced invalid JSON: %s", rec.Body.String())
	}
}

func TestRequireAuth(t *testing.T) {
	app := newApp(Config{WebUser: "lab", WebPassword: "web-pass"})
	handler := app.requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", rec.Code)
	}
	if rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatal("expected WWW-Authenticate challenge")
	}

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("lab", "web-pass")
	rec = httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with auth, got %d", rec.Code)
	}
}

func TestIsLoopbackListen(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:8787", "localhost:8787", "[::1]:8787"} {
		if !isLoopbackListen(addr) {
			t.Fatalf("%s should be loopback", addr)
		}
	}
	for _, addr := range []string{"0.0.0.0:8787", ":8787", "192.168.1.10:8787"} {
		if isLoopbackListen(addr) {
			t.Fatalf("%s should not be loopback", addr)
		}
	}
}

func TestWriteJSONRedactsJSONEscapedSecrets(t *testing.T) {
	clearSecrets()
	t.Cleanup(clearSecrets)
	password := `zz"q\z`
	registerSecrets("camera-user", password)
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]string{"error": "failed for " + password})
	if strings.Contains(rec.Body.String(), "zz") {
		t.Fatalf("writeJSON leaked JSON-escaped secret: %s", rec.Body.String())
	}
	if !json.Valid(rec.Body.Bytes()) {
		t.Fatalf("writeJSON produced invalid JSON: %s", rec.Body.String())
	}
}

func TestRestreamerProxyAllowlist(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(r.URL.Path))
	}))
	defer upstream.Close()
	app := newApp(Config{RestreamerURL: upstream.URL})
	routes := app.routes()

	for _, path := range []string{"/restreamer/api/config", "/restreamer/api/streams", "/restreamer/api/stream.mp4"} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s should be blocked, got %d", path, rec.Code)
		}
	}
	for _, path := range []string{"/restreamer/stream.html", "/restreamer/video-stream.js", "/restreamer/video-rtc.js"} {
		rec := httptest.NewRecorder()
		routes.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s should be allowed, got %d", path, rec.Code)
		}
	}
}
