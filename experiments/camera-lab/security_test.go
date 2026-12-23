package main

import (
	"context"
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
	hash, err := hashPassword("web-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	forwarded := ""
	handler := newApp(Config{LabPassword: hash}).requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Get("Authorization")
	}))
	get := func(password string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		if password != "" {
			request.SetBasicAuth("anyone", password)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder
	}
	if rec := get(""); rec.Code != http.StatusUnauthorized || rec.Header().Get("WWW-Authenticate") == "" {
		t.Fatalf("expected a login challenge, got %d", rec.Code)
	}
	if rec := get("web-password"); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with auth, got %d", rec.Code)
	}
	if forwarded != "" {
		t.Fatal("the lab password must not reach handlers or the restreamer")
	}
	if rec := get("wrong-password"); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for a wrong password, got %d", rec.Code)
	}
}

func TestPasswordVerifierRemembersOnlyTheRightPassword(t *testing.T) {
	hash, err := hashPassword("web-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	verifier := newPasswordVerifier(hash)
	verifier.penalty = 0
	ctx := context.Background()
	if !verifier.verify(ctx, "web-password") {
		t.Fatal("right password rejected")
	}
	verifier.slot <- struct{}{} // a remembered password must not need the slow check
	if !verifier.verify(ctx, "web-password") {
		t.Fatal("remembered password rejected")
	}
	<-verifier.slot
	if verifier.verify(ctx, "web-passwore") {
		t.Fatal("wrong password accepted")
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
