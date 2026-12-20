package controllers

import (
	"errors"
	"node-herder/internal/meshmap"
	"node-herder/internal/services"
	"node-herder/internal/ws"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestBridgeResponsesRejectMalformedDataBeforeEffects(t *testing.T) {
	for _, tc := range []struct{ topic, payload string }{
		{"rename", `{"status":"ok","data":{"from":"old"}}`},
		{"rename", `{"status":"ok","data":{"from":"old","to":42}}`},
		{"rename", `{"status":"ok","data":{"from":"","to":"new"}}`},
		{"rename", `{"status":"ok","data":{"from":"old","to":""}}`},
		{"rename", `{"status":"ok","data":null}`},
		{"remove", `{"status":"ok","data":{}}`},
		{"remove", `{"status":"ok","data":{"id":42}}`},
		{"interview", `{"status":"ok","data":{"id":""}}`},
		{"interview", `null`},
		{"interview", `{"data":{"id":"device"}}`},
		{"permit_join", `{"status":"unknown"}`},
		{"permit_join", `{"status":"ok","transaction":42}`},
	} {
		t.Run(tc.topic+"/"+tc.payload, func(t *testing.T) {
			var calls []string
			w := &failureEventHub{calls: &calls}
			r := services.NewHubRegisterService(&failureStore{calls: &calls}, w, 0)
			var h handler
			switch tc.topic {
			case "rename":
				h = newBridgeDeviceRenameResponseHandler(w)
			case "remove":
				h = newBridgeDeviceRemoveResponseHandler(r.RemoveDevice, w)
			case "interview":
				h = newBridgeDeviceInterviewResponseHandler(w)
			case "permit_join":
				h = newBridgePermitJoinResponseHandler(w)
			}
			// Recover only to make the pre-fix panic a useful regression failure.
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("malformed response panicked: %v; effects=%v", p, calls)
				}
			}()
			topic := "bridge/response/device/" + tc.topic
			if tc.topic == "permit_join" {
				topic = "bridge/response/permit_join"
			}
			if err := h.ProcessPayload(topic, "mqtt", []byte(tc.payload)); err == nil {
				t.Error("malformed response returned no error")
			}
			if len(calls) != 0 {
				t.Fatalf("malformed response caused effects: %v", calls)
			}
		})
	}
}

func TestDeviceHandlerReturnsInvalidJSON(t *testing.T) {
	for _, payload := range []string{"", "{", "null", "[]", `"text"`} {
		t.Run(payload, func(t *testing.T) {
			h := newDeviceHandler(nil) // invalid input must never reach processing
			defer func() {
				if p := recover(); p != nil {
					t.Errorf("invalid payload reached processor: %v", p)
				}
			}()
			if err := h.ProcessPayload("fixture", "mqtt", []byte(payload)); err == nil {
				t.Error("invalid device JSON returned no error")
			} else if payload == "{" {
				if !strings.Contains(err.Error(), "device payload") {
					t.Errorf("error lacks stage: %v", err)
				}
			}
		})
	}
}

func TestBridgeResponseEffectsAndFailures(t *testing.T) {
	emitErr, removeErr := errors.New("emit failed"), errors.New("remove failed")
	t.Run("rename success and emit error", func(t *testing.T) {
		var calls []string
		h := newBridgeDeviceRenameResponseHandler(&failureEventHub{calls: &calls, err: emitErr})
		err := h.ProcessPayload("bridge/response/device/rename", "mqtt", []byte(`{"status":"ok","data":{"from":"old","to":"new"}}`))
		if !errors.Is(err, emitErr) || !reflect.DeepEqual(calls, []string{"emit:new"}) {
			t.Fatalf("error/effects = %v/%v", err, calls)
		}
	})
	t.Run("remove store failure still reports to browser", func(t *testing.T) {
		var calls []string
		w := &failureEventHub{calls: &calls, err: emitErr}
		r := services.NewHubRegisterService(&failureStore{calls: &calls, err: removeErr}, w, 0)
		h := newBridgeDeviceRemoveResponseHandler(r.RemoveDevice, w)
		err := h.ProcessPayload("bridge/response/device/remove", "mqtt", []byte(`{"status":"ok","data":{"id":"fixture"}}`))
		if !errors.Is(err, removeErr) || !errors.Is(err, emitErr) || !reflect.DeepEqual(calls, []string{"remove", "broadcast"}) {
			t.Fatalf("error/effects = %v/%v", err, calls)
		}
	})
	t.Run("interview broadcast failure", func(t *testing.T) {
		var calls []string
		h := newBridgeDeviceInterviewResponseHandler(&failureEventHub{calls: &calls, err: emitErr})
		if err := h.ProcessPayload("bridge/response/device/interview", "mqtt", []byte(`{"status":"ok","data":{"id":"fixture"}}`)); !errors.Is(err, emitErr) {
			t.Fatalf("broadcast error lost: %v", err)
		}
	})
}

func TestBridgeNetworkMapHandlerUpdatesService(t *testing.T) {
	var broadcasts []meshmap.State
	var transaction string
	service := meshmap.NewService(meshmap.Options{
		Timeout: time.Minute,
		Send: func(tx string) error {
			transaction = tx
			return nil
		},
		Broadcast: func(state meshmap.State) { broadcasts = append(broadcasts, state) },
	})
	defer func() { _ = service.Close() }()
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	h := newBridgeNetworkMapResponseHandler(service)
	if err := h.ProcessPayload("bridge/response/networkmap", "mqtt", []byte(`{"status":"ok","transaction":"`+transaction+`","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":0,"type":"Coordinator","friendlyName":"Coordinator"}],"links":[]}}}`)); err != nil {
		t.Fatal(err)
	}
	state := service.State()
	if state.Status != meshmap.StatusReady || state.Map == nil || len(state.Map.Nodes) != 1 {
		t.Fatalf("state = %+v", state)
	}
	if len(broadcasts) != 2 || broadcasts[1].Status != meshmap.StatusReady {
		t.Fatalf("broadcasts = %+v", broadcasts)
	}
	// A malformed response while pending is recorded as a bounded failure and
	// returns its sanitized error without payload text.
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	err := h.ProcessPayload("bridge/response/networkmap", "mqtt", []byte(`{"status":"ok","secret":"do-not-leak"}`))
	if !errors.Is(err, meshmap.ErrInvalidResponse) || strings.Contains(err.Error(), "do-not-leak") {
		t.Fatalf("malformed response error = %v", err)
	}
	if got := service.State(); got.Status != meshmap.StatusFailed || got.Error != meshmap.ErrorInvalidResponse || got.Map == nil {
		t.Fatalf("failed state = %+v", got)
	}
	if err := h.ProcessPayload("bridge/response/other", "mqtt", []byte(`not json`)); err != nil {
		t.Fatal(err)
	}
}

func TestBridgeResponseNotificationCompatibility(t *testing.T) {
	for _, tc := range []struct {
		name, payload, event, message string
	}{
		{"remove", `{"status":"ok","data":{"id":"fixture","extra":true},"extra":true}`, ws.OperationSuccess, "Device fixture removed"},
		{"interview", `{"status":"ok","data":{"id":"fixture"}}`, ws.OperationSuccess, "Device fixture interview successful"},
		{"remove", `{"status":"error","error":"bridge rejected","data":[1,2]}`, ws.OperationFailed, "bridge rejected"},
		{"interview", `{"status":"error","error":"bridge rejected"}`, ws.OperationFailed, "bridge rejected"},
		{"rename", `{"status":"error","error":"bridge rejected"}`, ws.OperationFailed, "error"},
		{"permit_join", `{"status":"error","error":"bridge rejected"}`, ws.OperationFailed, "bridge rejected"},
	} {
		t.Run(tc.name+"/"+tc.event, func(t *testing.T) {
			var calls []string
			w := &failureEventHub{calls: &calls}
			r := services.NewHubRegisterService(&failureStore{calls: &calls}, w, 0)
			var h handler
			topic := "bridge/response/device/" + tc.name
			switch tc.name {
			case "remove":
				h = newBridgeDeviceRemoveResponseHandler(r.RemoveDevice, w)
			case "interview":
				h = newBridgeDeviceInterviewResponseHandler(w)
			case "rename":
				h = newBridgeDeviceRenameResponseHandler(w)
			case "permit_join":
				h = newBridgePermitJoinResponseHandler(w)
				topic = "bridge/response/permit_join"
			}
			if err := h.ProcessPayload(topic, "mqtt", []byte(tc.payload)); err != nil {
				t.Fatal(err)
			}
			if w.lastEvent != tc.event || w.lastPayload != tc.message {
				t.Fatalf("notification = %q/%v, want %q/%q", w.lastEvent, w.lastPayload, tc.event, tc.message)
			}
		})
	}
}

func TestBridgeLoggingNullAndBroadcastError(t *testing.T) {
	var calls []string
	want := errors.New("broadcast failed")
	h := newBridgeLoggingHandler(&failureEventHub{calls: &calls, err: want})
	if err := h.ProcessPayload("bridge/logging", "mqtt", []byte("null")); err != nil || len(calls) != 0 {
		t.Fatalf("null logging response = %v, calls %v", err, calls)
	}
	if err := h.ProcessPayload("bridge/logging", "mqtt", []byte(`{"level":"error","message":"fixture error"}`)); !errors.Is(err, want) {
		t.Fatalf("broadcast error lost: %v", err)
	}
}

var _ ws.EventHub = (*failureEventHub)(nil)
