package ws

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/olahol/melody"
)

type failingWebSocket struct {
	WebSocket
	err error
}

func (f failingWebSocket) Broadcast(string, interface{}) error { return f.err }

func TestEmitDeviceReturnsBroadcastError(t *testing.T) {
	want := errors.New("broadcast failed")
	h := &eventHubImpl{
		server:       failingWebSocket{err: want},
		onLoadDevice: func(string) (interface{}, error) { return "fixture", nil },
	}
	if err := h.EmitDevice("fixture"); !errors.Is(err, want) {
		t.Fatalf("EmitDevice error = %v, want %v", err, want)
	}
}

// recordingResultWebSocket fails the result frame, as a frame over maxBroadcastBytes
// would, and records the follow-up frame.
type recordingResultWebSocket struct {
	WebSocket
	events []string
}

func (r *recordingResultWebSocket) Broadcast(name string, _ interface{}) error {
	r.events = append(r.events, name)
	if name == Metrics {
		return errors.New("frame exceeds the outbound limit")
	}
	return nil
}

// A rejected result still answers the pending request; LoadMetrics uses ReportError=false.
func TestExecuteReportsRejectedResult(t *testing.T) {
	server := &recordingResultWebSocket{}
	h := &eventHubImpl{server: server}
	h.execute(wsRequest{}, &eventExecutorOptions{
		Action:        func(interface{}) (interface{}, error) { return "metrics result", nil },
		SuccessEvent:  Metrics,
		ReportResult:  true,
		ReportSuccess: true,
		ReportError:   false,
	})
	if len(server.events) != 2 || server.events[0] != Metrics || server.events[1] != OperationFailed {
		t.Fatalf("broadcasts = %v, want [%s %s]", server.events, Metrics, OperationFailed)
	}
}

func TestValidRequestID(t *testing.T) {
	cases := []struct {
		name string
		id   string
		want bool
	}{
		{name: "empty", id: "", want: false},
		{name: "opaque token", id: "req-metrics-1", want: true},
		{name: "uuid", id: "00000000-0000-0000-0000-000000000001", want: true},
		{name: "max length", id: strings.Repeat("a", maxRequestIDLength), want: true},
		{name: "over max length", id: strings.Repeat("a", maxRequestIDLength+1), want: false},
		{name: "newline", id: "req\n1", want: false},
		{name: "nul", id: "req\x001", want: false},
		{name: "delete", id: "req\x7f1", want: false},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if got := validRequestID(testCase.id); got != testCase.want {
				t.Fatalf("validRequestID(%q) = %v, want %v", testCase.id, got, testCase.want)
			}
		})
	}
}

// A correlated result uses Reply, never Broadcast; a correlated state result uses
// Broadcast so every tab converges.
func TestRespondDeliveryModes(t *testing.T) {
	server := &recordingDeliveryWebSocket{}
	h := &eventHubImpl{server: server}
	session := &melody.Session{}

	if err := h.respond(wsRequest{session: session, requestID: "req-1"}, Metrics, "data", false); err != nil {
		t.Fatalf("targeted respond: %v", err)
	}
	if err := h.respond(wsRequest{session: session, requestID: "req-1"}, Automations, "state", true); err != nil {
		t.Fatalf("state respond: %v", err)
	}
	if err := h.respond(wsRequest{}, Metrics, "legacy", false); err != nil {
		t.Fatalf("legacy respond: %v", err)
	}
	want := []string{"reply:" + Metrics, "broadcast:" + Automations, "broadcast:" + Metrics}
	if !reflect.DeepEqual(server.events, want) {
		t.Fatalf("deliveries = %v, want %v", server.events, want)
	}
}

type recordingDeliveryWebSocket struct {
	WebSocket
	events []string
}

func (r *recordingDeliveryWebSocket) Broadcast(name string, _ interface{}) error {
	r.events = append(r.events, "broadcast:"+name)
	return nil
}

func (r *recordingDeliveryWebSocket) Reply(_ *melody.Session, name string, _ interface{}, _ string) error {
	r.events = append(r.events, "reply:"+name)
	return nil
}
