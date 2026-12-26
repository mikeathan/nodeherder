package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestPTZ(cfg Config) *ptzManager {
	yes, no := func() bool { return true }, func() bool { return false }
	return newPTZManager(func() Config { return cfg }, newCameraView("", yes, no), yes, no)
}

func TestMoveIsBoundedAndStopsByItself(t *testing.T) {
	camera := newFakeCamera(t)
	ptz := newTestPTZ(camera.config(t))
	if err := ptz.Move(context.Background(), -0.5, 0); err != nil {
		t.Fatal(err)
	}
	camera.mu.Lock()
	body := camera.lastBodies["ContinuousMove"]
	camera.mu.Unlock()
	if !strings.Contains(body, "Timeout>PT2S<") || !strings.Contains(body, `x="-0.500"`) || !strings.Contains(body, "ProfileToken>main<") {
		t.Fatalf("got %s", body)
	}
	if ptz.Status(time.Now()).View != viewMoving {
		t.Fatal("the view must count as moving")
	}
	waitFor(t, "automatic stop", func() bool { return camera.count("Stop") == 1 })
	if err := ptz.EndMove(); err != nil || camera.count("Stop") != 1 {
		t.Fatal("there is no move left to end")
	}
	if err := ptz.Stop(context.Background()); err != nil || camera.count("Stop") != 2 {
		t.Fatal("the stop button must always send a stop")
	}
	for _, speed := range []float64{0, 1.5} {
		if ptz.Move(context.Background(), speed, 0) == nil {
			t.Errorf("speed %g was accepted", speed)
		}
	}
}

func TestFailedMoveIsStillStopped(t *testing.T) {
	camera := newFakeCamera(t)
	camera.faults["ContinuousMove"] = "motor busy"
	ptz := newTestPTZ(camera.config(t))
	if err := ptz.Move(context.Background(), 1, 0); err == nil || !strings.Contains(err.Error(), "motor busy") {
		t.Fatalf("got %v", err)
	}
	if err := ptz.EndMove(); err != nil || camera.count("Stop") != 1 {
		t.Fatalf("a move whose answer failed must be stopped too: %v", err)
	}
	camera.set(func() { camera.faults["ContinuousMove"], camera.faults["Stop"] = "", "no" })
	if err := ptz.Move(context.Background(), 1, 0); err != nil {
		t.Fatal(err)
	}
	if ptz.EndMove() == nil || camera.count("Stop") != 1+ptzStopTries || ptz.Status(time.Now()).Error == "" {
		t.Fatal("a failed stop must be retried and shown")
	}
}

func TestMovingNeedsAConfirmedView(t *testing.T) {
	camera := newFakeCamera(t)
	cfg := camera.config(t)
	cfg.IgnoreRegions = []regionRect{{X2: 0.1, Y2: 0.1}}
	ptz := newTestPTZ(cfg)
	ctx := context.Background()
	if err := ptz.Move(ctx, 1, 0); !errors.Is(err, errViewNotSet) {
		t.Fatalf("got %v", err)
	}
	if err := ptz.ConfirmView(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ptz.Move(ctx, 1, 0); err != nil || camera.count("ContinuousMove") != 1 {
		t.Fatalf("got %v", err)
	}
	_ = ptz.EndMove()
	cfg.PTZEnabled = false
	if err := newTestPTZ(cfg).Move(ctx, 1, 0); !errors.Is(err, errPTZDisabled) {
		t.Fatalf("got %v", err)
	}
}

func TestPresets(t *testing.T) {
	camera := newFakeCamera(t)
	ptz := newTestPTZ(camera.config(t))
	ctx := context.Background()
	if err := ptz.SavePreset(ctx, "Door"); err != nil {
		t.Fatal(err)
	}
	if err := ptz.SavePreset(ctx, "Window"); !errors.Is(err, errPresetLimit) || camera.count("SetPreset") != 1 {
		t.Fatalf("got %v", err)
	}
	if ptz.SavePreset(ctx, "<b>") == nil {
		t.Fatal("a name with markup was accepted")
	}
	if err := ptz.GotoPreset(ctx, "2"); err != nil {
		t.Fatal(err)
	}
	if ptz.GotoPreset(ctx, "9") == nil || camera.count("GotoPreset") != 1 {
		t.Fatal("an unknown view was requested")
	}
	if err := ptz.DeletePreset(ctx, "2"); err != nil || len(ptz.Status(time.Now()).Presets) != 1 {
		t.Fatalf("got %v", err)
	}
}

func TestCameraWithoutPTZ(t *testing.T) {
	camera := newFakeCamera(t)
	camera.noPTZ = true
	ptz := newTestPTZ(camera.config(t))
	if err := ptz.Move(context.Background(), 1, 0); !errors.Is(err, errPTZUnsupported) || ptz.Status(time.Now()).Supported {
		t.Fatalf("got %v", err)
	}
}

func TestPTZRequestsAreProtected(t *testing.T) {
	camera := newFakeCamera(t)
	app := newApp(camera.config(t))
	send := func(body string, header bool) int {
		request := httptest.NewRequest(http.MethodPost, "/api/camera/ptz", strings.NewReader(body))
		if header {
			request.Header.Set("X-Camera-Lab", "1")
		}
		recorder := httptest.NewRecorder()
		app.handlePTZ(recorder, request)
		return recorder.Code
	}
	if send(`{"action":"move","pan":1}`, false) == http.StatusOK || camera.count("ContinuousMove") != 0 {
		t.Fatal("a request from another site moved the camera")
	}
	if send(`{"action":"zoom"}`, true) == http.StatusOK {
		t.Fatal("an unknown command was accepted")
	}
	if got := send(`{"action":"move","pan":1}`, true); got != http.StatusOK {
		t.Fatalf("got HTTP %d", got)
	}
	if got := send(`{"action":"stop"}`, true); got != http.StatusOK || camera.count("Stop") != 1 {
		t.Fatalf("got HTTP %d", got)
	}
}

func TestGotoEndsARunningMoveFirst(t *testing.T) {
	camera := newFakeCamera(t)
	ptz := newTestPTZ(camera.config(t))
	ctx := context.Background()
	if err := ptz.LoadPresets(ctx); err != nil {
		t.Fatal(err)
	}
	if err := ptz.Move(ctx, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := ptz.GotoPreset(ctx, "1"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(moveRenewal + 100*time.Millisecond)
	if got := camera.count("Stop"); got != 1 {
		t.Fatalf("%d stops: the automatic one interrupted the go-to", got)
	}
}
