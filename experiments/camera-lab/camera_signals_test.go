package main

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// connectedSignals returns signals in the given mode with a proven subscription.
func connectedSignals(mode string, now time.Time, kinds ...signalKind) *cameraSignals {
	signals := newCameraSignals("", mode, defaultDetectorClasses)
	signals.SetCamera("fake", nil)
	signals.Subscribed(now.Add(time.Hour))
	signals.Apply([]cameraSignal{{Kind: signalMotion}}, nil, now)
	report(signals, now, kinds...)
	return signals
}

func report(signals *cameraSignals, now time.Time, kinds ...signalKind) {
	for _, kind := range kinds {
		signals.Apply([]cameraSignal{{Kind: kind, Active: true, Topic: "topic", Rule: "rule"}}, nil, now)
	}
}

func trust(t *testing.T, signals *cameraSignals, kinds ...signalKind) {
	t.Helper()
	if _, err := signals.Update(signalChange{Trusted: &kinds}); err != nil {
		t.Fatal(err)
	}
}

func TestSignalEndsWithoutAnEndReport(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now, signalPerson)
	if !signals.Active(signalPerson, now.Add(signalHold)) || signals.Active(signalPerson, now.Add(signalHold+time.Second)) {
		t.Fatal("a signal must last for the hold time and no longer")
	}
	signals.Apply([]cameraSignal{{Kind: signalPerson, Topic: "topic", Rule: "rule"}}, nil, now.Add(time.Second))
	if signals.Active(signalPerson, now.Add(time.Second)) {
		t.Fatal("an end report must end the signal at once")
	}
}

func TestSilentCameraIsNoLongerUsed(t *testing.T) {
	now := time.Now()
	signals := connectedSignals(modeONVIF, now)
	for i := range maxSilentMisses {
		if !signals.FindsMotion(now) {
			t.Fatalf("gave up after %d misses", i)
		}
		signals.Missed(now)
	}
	if status := signals.Status(now); status.State != "fallback" || signals.FindsMotion(now) {
		t.Fatalf("got %+v", status)
	}
	report(signals, now.Add(time.Minute), signalMotion)
	if signals.FindsMotion(now.Add(time.Minute)) {
		t.Fatal("one report during the pause must not end it")
	}
	later := now.Add(silentPause)
	if report(signals, later, signalMotion); !signals.FindsMotion(later) {
		t.Fatal("a report after the pause must be used again")
	}
}

func TestLearnedSignalsBelongToOneCamera(t *testing.T) {
	path := filepath.Join(t.TempDir(), "signals.json")
	signals := newCameraSignals(path, modeONVIF, defaultDetectorClasses)
	signals.SetCamera("first", nil)
	report(signals, time.Now(), signalPerson)
	trust(t, signals, signalPerson)
	if again := newCameraSignals(path, modePixel, nil); again.Mode() != modePixel || len(again.settings.Trusted) != 1 {
		t.Fatal("a mode that nobody chose on the page must follow the start configuration")
	}
	mode := modeONVIF
	if _, err := signals.Update(signalChange{Mode: &mode}); err != nil {
		t.Fatal(err)
	}

	restarted := newCameraSignals(path, modePixel, defaultDetectorClasses)
	restarted.SetCamera("first", nil)
	if restarted.Mode() != modeONVIF || len(restarted.settings.Trusted) != 1 {
		t.Fatalf("settings were not kept: %+v", restarted.settings)
	}
	restarted.SetCamera("second", nil)
	if len(restarted.settings.Trusted) != 0 || len(restarted.settings.Received) != 0 || restarted.Mode() != modeONVIF {
		t.Fatalf("another camera must be learned again: %+v", restarted.settings)
	}
}

func TestSignalSettingsRequests(t *testing.T) {
	app := newApp(Config{})
	report(app.signals, time.Now(), signalPerson)
	post := func(body string, header bool) int {
		request := httptest.NewRequest(http.MethodPost, "/api/camera/signals", strings.NewReader(body))
		if header {
			request.Header.Set("X-Camera-Lab", "1")
		}
		recorder := httptest.NewRecorder()
		app.handleCameraSignals(recorder, request)
		return recorder.Code
	}
	if post(`{"trusted":["person"]}`, false) == http.StatusOK {
		t.Fatal("a request from another site was accepted")
	}
	for body, want := range map[string]int{
		`{"trusted":["person"]}`:  http.StatusOK,
		`{"mode":"cloud"}`:        http.StatusBadRequest,
		`{"trusted":["vehicle"]}`: http.StatusBadRequest, // never received
		`{"local":["lineCross"]}`: http.StatusBadRequest, // no local method
		`{"local":["motion"]}`:    http.StatusOK,
	} {
		if got := post(body, true); got != want {
			t.Errorf("%s: got %d, want %d", body, got, want)
		}
	}
	if post(`{"mode":"shadow"}`, true); len(app.signals.settings.Trusted) != 1 {
		t.Fatal("an omitted field must keep its value")
	}
	if post(`{"trusted":[]}`, true); len(app.signals.settings.Trusted) != 0 {
		t.Fatal("an empty list must clear trust")
	}
}

func TestUnknownItemsAreBounded(t *testing.T) {
	signals := newCameraSignals("", modeShadow, nil)
	for i := range 2 * maxUnknownItems {
		signals.Apply(nil, []string{strings.Repeat("x", i+1)}, time.Now())
	}
	if len(signals.unknown) != maxUnknownItems || signals.Status(time.Now()).State == "active" {
		t.Fatalf("kept %d names", len(signals.unknown))
	}
}
