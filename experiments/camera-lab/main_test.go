package main

import (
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
