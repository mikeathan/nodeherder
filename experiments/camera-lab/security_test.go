package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"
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

func TestSignIn(t *testing.T) {
	hash, err := hashPassword("web-password")
	if err != nil {
		t.Fatalf("hash: %v", err)
	}
	forwarded := ""
	handler := newApp(Config{LabPassword: hash}).requireAuth(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded = r.Header.Get("Cookie")
		w.WriteHeader(http.StatusTeapot)
	}))
	send := func(method, path, password string, cookie *http.Cookie) *http.Response {
		request := httptest.NewRequest(method, path, strings.NewReader(url.Values{"password": {password}}.Encode()))
		request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if cookie != nil {
			request.AddCookie(cookie)
		}
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, request)
		return recorder.Result()
	}
	if res := send(http.MethodGet, "/", "", nil); res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != "/login" {
		t.Fatalf("page should lead to sign-in, got %d", res.StatusCode)
	}
	if res := send(http.MethodGet, "/api/config", "", nil); res.StatusCode != http.StatusUnauthorized {
		t.Fatalf("API should reject, got %d", res.StatusCode)
	}
	if res := send(http.MethodGet, "/login", "", nil); res.StatusCode != http.StatusOK {
		t.Fatalf("login page unavailable: %d", res.StatusCode)
	}
	if res := send(http.MethodPost, "/login", "wrong-password", nil); res.StatusCode != http.StatusUnauthorized || len(res.Cookies()) != 0 {
		t.Fatalf("wrong password accepted: %d", res.StatusCode)
	}
	res := send(http.MethodPost, "/login", "web-password", nil)
	if res.StatusCode != http.StatusSeeOther || len(res.Cookies()) != 1 {
		t.Fatalf("sign-in failed: %d", res.StatusCode)
	}
	cookie := res.Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatalf("session cookie is not protected: %+v", cookie)
	}
	if res := send(http.MethodGet, "/api/config", "", cookie); res.StatusCode != http.StatusTeapot || forwarded != "" {
		t.Fatalf("session rejected or forwarded: %d %q", res.StatusCode, forwarded)
	}
}

func TestSessionValidity(t *testing.T) {
	auth := newLabAuth(passwordHash{Salt: make([]byte, 16), Hash: []byte("first")})
	changed := newLabAuth(passwordHash{Salt: make([]byte, 16), Hash: []byte("second")})
	now := time.Now()
	valid := auth.sessionToken(now.Add(time.Hour))
	_, signature, _ := strings.Cut(valid, ".")
	tests := []struct {
		name  string
		auth  *labAuth
		token string
		want  bool
	}{
		{"valid", auth, valid, true},
		{"expired", auth, auth.sessionToken(now.Add(-time.Hour)), false},
		{"extended expiry", auth, strconv.FormatInt(now.Add(48*time.Hour).Unix(), 10) + "." + signature, false},
		{"password changed", changed, valid, false},
		{"garbage", auth, "x", false},
	}
	for _, test := range tests {
		request := httptest.NewRequest(http.MethodGet, "/", nil)
		request.AddCookie(&http.Cookie{Name: sessionCookie, Value: test.token})
		if got := test.auth.validSession(request, now); got != test.want {
			t.Errorf("%s: got %v want %v", test.name, got, test.want)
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

func TestWriteJSONKeepsKeysAndNumbers(t *testing.T) {
	clearSecrets()
	t.Cleanup(clearSecrets)
	registerSecrets("camera", "1234")
	rec := httptest.NewRecorder()
	writeJSON(rec, http.StatusOK, map[string]any{"cameraName": "n", "count": 1234567, "list": []string{"a\"1234\\", "camera"}})
	want := `{"cameraName":"n","count":1234567,"list":["a\"***\\","***"]}`
	if got := strings.TrimSpace(rec.Body.String()); got != want {
		t.Fatalf("got %s want %s", got, want)
	}
}
