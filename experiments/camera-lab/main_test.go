package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestEventsOmittedWhenRevisionIsCurrent(t *testing.T) {
	app := newApp(Config{})
	get := func(revision string) map[string]json.RawMessage {
		t.Helper()
		recorder := httptest.NewRecorder()
		app.handleEvents(recorder, httptest.NewRequest(http.MethodGet, "/api/events?revision="+url.QueryEscape(revision), nil))
		var response map[string]json.RawMessage
		if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return response
	}
	first := get("")
	if _, ok := first["events"]; !ok {
		t.Fatal("first poll must include events")
	}
	var revision string
	if err := json.Unmarshal(first["revision"], &revision); err != nil {
		t.Fatalf("revision: %v", err)
	}
	if _, ok := get(revision)["events"]; ok {
		t.Fatal("unchanged events were sent again")
	}
	app.motion.recordEvent(nil, 0.1, time.Now(), 0, 0)
	if _, ok := get(revision)["events"]; !ok {
		t.Fatal("new event was not sent")
	}
}

type deadlineRecorder struct {
	*httptest.ResponseRecorder
	deadlines chan time.Time
}

func (d deadlineRecorder) SetWriteDeadline(at time.Time) error {
	select {
	case d.deadlines <- at:
	default:
	}
	return nil
}

// Without a deadline a viewer that stopped reading keeps the camera stream open.
func TestStreamMJPEGLimitsEachWrite(t *testing.T) {
	app := newApp(Config{MotionStreamPath: "/x", RestreamerURL: "http://127.0.0.1:1"})
	ctx, cancel := context.WithCancel(context.Background())
	writer := deadlineRecorder{httptest.NewRecorder(), make(chan time.Time, 1)}
	done := make(chan struct{})
	go func() {
		defer close(done)
		app.handleStreamMJPEG(writer, httptest.NewRequest(http.MethodGet, "/api/stream.mjpeg", nil).WithContext(ctx))
	}()
	defer func() { cancel(); <-done }()
	timeout := time.After(3 * time.Second)
	for {
		app.live.mu.Lock()
		for _, session := range app.live.sessions {
			go app.live.publish(session, []byte{1}, time.Now())
		}
		app.live.mu.Unlock()
		select {
		case at := <-writer.deadlines:
			if left := time.Until(at); left < 5*time.Second || left > 11*time.Second {
				t.Fatalf("deadline in %s", left)
			}
			return
		case <-timeout:
			t.Fatal("no write deadline")
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestSnapshotRefusedWhenMasksDoNotFit(t *testing.T) {
	app := newApp(Config{MotionStreamPath: "/x", PTZEnabled: true, IgnoreRegions: []regionRect{{X2: 0.1, Y2: 0.1}}})
	recorder := httptest.NewRecorder()
	app.handleSnapshot(recorder, httptest.NewRequest(http.MethodGet, "/api/snapshot", nil))
	if recorder.Code != http.StatusConflict {
		t.Fatalf("got HTTP %d", recorder.Code)
	}
}
