package main

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseURLPort(t *testing.T) {
	port, err := parseURLPort("http://127.0.0.1:1984")
	if err != nil || port != "1984" {
		t.Fatalf("unexpected result: %q %v", port, err)
	}
	if _, err := parseURLPort("http://127.0.0.1"); err == nil {
		t.Fatal("expected missing port to fail")
	}
}

func TestEncodeRTSPUserInfo(t *testing.T) {
	user, password := encodeRTSPUserInfo("camera user", "p#ss:w@rd")
	if stringsContains(password, "#") || stringsContains(password, "@") || stringsContains(password, ":") {
		t.Fatalf("password was not URL-encoded: %q", password)
	}
	if user != "camera%20user" {
		t.Fatalf("unexpected encoded user: %q", user)
	}
}

func TestDetectorStatusFor(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Fatalf("unexpected path: %s", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"ok":true,"model":"yolox-nano-416","license":"Apache-2.0","threshold":0.35}`))
	}))
	defer server.Close()
	status := detectorStatusFor(server.URL)
	if !status.Reachable || status.Model != "yolox-nano-416" || status.Threshold != 0.35 {
		t.Fatalf("unexpected detector status: %+v", status)
	}
}

func TestSetEnvReplacesExisting(t *testing.T) {
	env := setEnv([]string{"A=1", "CAMERA_USER=old"}, "CAMERA_USER", "new")
	matches := 0
	for _, entry := range env {
		if entry == "CAMERA_USER=old" {
			t.Fatal("old value retained")
		}
		if entry == "CAMERA_USER=new" {
			matches++
		}
	}
	if matches != 1 {
		t.Fatalf("expected one new value, got %d", matches)
	}
}
