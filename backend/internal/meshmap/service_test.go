package meshmap

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"node-herder/utils"
)

type fakeTimer struct {
	stopped bool
}

func (f *fakeTimer) Stop() bool {
	was := !f.stopped
	f.stopped = true
	return was
}

func (f *fakeTimer) Reset(time.Duration) bool { return true }

type fakeClock struct {
	now    time.Time
	timers []*fakeTimer
	funcs  []func()
	delays []time.Duration
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time        { return c.now }
func (c *fakeClock) Sleep(d time.Duration) { c.now = c.now.Add(d) }
func (c *fakeClock) CompareWithNow(time.Time, utils.EqualityOperator) bool {
	return false
}
func (c *fakeClock) IsInRange(time.Time, time.Time) bool { return false }
func (c *fakeClock) AfterFunc(d time.Duration, f func()) utils.Timer {
	t := &fakeTimer{}
	c.timers = append(c.timers, t)
	c.funcs = append(c.funcs, f)
	c.delays = append(c.delays, d)
	return t
}

func serviceFixture(t *testing.T, sendErr error) (*Service, *fakeClock, *[]State, *[]string) {
	t.Helper()
	clock := newFakeClock()
	var broadcasts []State
	var sends []string
	service := NewService(Options{
		Clock:   clock,
		Timeout: 30 * time.Second,
		NewTransaction: func() string {
			return fmt.Sprintf("tx-%d", len(sends)+1)
		},
		Send: func(tx string) error {
			if sendErr != nil {
				return sendErr
			}
			sends = append(sends, tx)
			return nil
		},
		Broadcast: func(state State) {
			broadcasts = append(broadcasts, state)
		},
	})
	return service, clock, &broadcasts, &sends
}

func TestServiceZeroLinkMapSerializesArray(t *testing.T) {
	service, _, _, _ := serviceFixture(t, nil)
	defer func() { _ = service.Close() }()
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":0,"type":"Coordinator","friendlyName":"Coordinator"}],"links":[]}}}`)); err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(service.State())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(encoded), `"links":[]`) || strings.Contains(string(encoded), `"links":null`) {
		t.Fatalf("zero-link map serialized as %s", encoded)
	}
}

func TestServiceRequestResponseAndRetainsMapOnFailure(t *testing.T) {
	service, clock, broadcasts, sends := serviceFixture(t, nil)
	defer func() { _ = service.Close() }()

	initial := service.State()
	if initial.Status != StatusIdle || initial.Map != nil || initial.Error != "" {
		t.Fatalf("initial = %+v", initial)
	}
	requested, err := service.Request()
	if err != nil {
		t.Fatal(err)
	}
	if requested.Status != StatusRequesting || requested.RequestedAt == nil || len(*sends) != 1 {
		t.Fatalf("requesting = %+v sends=%v", requested, *sends)
	}
	if len(*broadcasts) != 1 || (*broadcasts)[0].Status != StatusRequesting {
		t.Fatalf("broadcasts = %+v", *broadcasts)
	}
	if _, err := service.Request(); !errors.Is(err, ErrRequestInProgress) {
		t.Fatalf("duplicate error = %v", err)
	}
	if len(*sends) != 1 {
		t.Fatal("duplicate request published")
	}

	success := `{"status":"ok","transaction":"tx-1","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":0,"type":"Coordinator","friendlyName":"Coordinator"},{"ieeeAddr":"0x0002","networkAddress":1,"type":"Router","friendlyName":"Router"},{"ieeeAddr":"0x0003","networkAddress":2,"type":"EndDevice","friendlyName":"Sensor"}],"links":[{"source":{"ieeeAddr":"0x0001"},"target":{"ieeeAddr":"0x0002"},"linkquality":142}]}}}`
	if err := service.HandleResponse([]byte(success)); err != nil {
		t.Fatal(err)
	}
	ready := service.State()
	if ready.Status != StatusReady || ready.Map == nil || len(ready.Map.Nodes) != 3 || ready.UpdatedAt == nil || ready.Error != "" {
		t.Fatalf("ready = %+v", ready)
	}
	if len(*broadcasts) != 2 || (*broadcasts)[1].Status != StatusReady {
		t.Fatalf("ready broadcasts = %+v", *broadcasts)
	}
	// Response copy is independent from the stored snapshot.
	ready.Map.Nodes[0].FriendlyName = "mutated"
	if service.State().Map.Nodes[0].FriendlyName == "mutated" {
		t.Fatal("state map was not copied")
	}
	clock.now = clock.now.Add(time.Second)

	// A rejected response keeps the previous map and updatedAt.
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleResponse([]byte(`{"status":"error","error":"boom","transaction":"tx-2"}`)); !errors.Is(err, ErrBridgeRejected) {
		t.Fatalf("error response err = %v", err)
	}
	failed := service.State()
	if failed.Status != StatusFailed || failed.Error != ErrorBridgeRejected || failed.Map == nil || failed.UpdatedAt == nil {
		t.Fatalf("failed = %+v", failed)
	}
	if !failed.UpdatedAt.Equal(clock.now.Add(-time.Second)) {
		t.Fatalf("failed attempt changed updatedAt: %v", failed.UpdatedAt)
	}
	if len(failed.Map.Nodes) != 3 {
		t.Fatalf("previous map lost: %+v", failed.Map)
	}
}

func TestServiceStaleTimeoutGenerationIsIgnored(t *testing.T) {
	service, clock, broadcasts, _ := serviceFixture(t, nil)
	defer func() { _ = service.Close() }()
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":0}],"links":[]}}}`)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if len(clock.funcs) != 2 {
		t.Fatalf("timers = %d", len(clock.funcs))
	}
	// A stopped first timer callback racing after the second request must not
	// expire the newer pending request.
	clock.funcs[0]()
	if state := service.State(); state.Status != StatusRequesting {
		t.Fatalf("stale timeout changed state: %+v", state)
	}
	clock.funcs[1]()
	if state := service.State(); state.Status != StatusFailed || state.Error != ErrorTimeout {
		t.Fatalf("current timeout state = %+v", state)
	}
	before := len(*broadcasts)
	clock.funcs[0]()
	clock.funcs[1]()
	if len(*broadcasts) != before {
		t.Fatalf("stale/fired timeouts rebroadcast: %d -> %d", before, len(*broadcasts))
	}
}

func TestServiceRetainsMapAcrossInvalidAndTimeout(t *testing.T) {
	service, clock, _, _ := serviceFixture(t, nil)
	defer func() { _ = service.Close() }()
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleResponse([]byte(`{"status":"ok","transaction":"tx-1","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":0,"type":"Coordinator"}],"links":[]}}}`)); err != nil {
		t.Fatal(err)
	}
	updated := *service.State().UpdatedAt
	// Second request times out.
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if len(clock.funcs) != 2 {
		t.Fatalf("timers = %d", len(clock.funcs))
	}
	clock.funcs[1]()
	state := service.State()
	if state.Status != StatusFailed || state.Error != ErrorTimeout || state.Map == nil {
		t.Fatalf("timeout state = %+v", state)
	}
	if !state.UpdatedAt.Equal(updated) {
		t.Fatal("timeout changed updatedAt")
	}
	// A later malformed response still keeps the map and reports invalid_response.
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleResponse([]byte(`{"status":"ok","data":{"type":"raw","value":{"nodes":[]}}}`)); !errors.Is(err, ErrInvalidResponse) {
		t.Fatalf("invalid response err = %v", err)
	}
	state = service.State()
	if state.Status != StatusFailed || state.Error != ErrorInvalidResponse || state.Map == nil {
		t.Fatalf("invalid state = %+v", state)
	}
}

func TestServiceTransactionMismatchDoesNotCompleteRequest(t *testing.T) {
	service, _, broadcasts, sends := serviceFixture(t, nil)
	defer func() { _ = service.Close() }()
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	sent := (*sends)[0]
	mismatched := `{"status":"ok","transaction":"other","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1}],"links":[]}}}`
	if err := service.HandleResponse([]byte(mismatched)); err != nil {
		t.Fatal(err)
	}
	if state := service.State(); state.Status != StatusRequesting || len(*broadcasts) != 1 {
		t.Fatalf("mismatched response changed state: %+v broadcasts=%d", state, len(*broadcasts))
	}
	// Matching transaction succeeds; late/unsolicited responses after completion are ignored.
	matched := `{"status":"ok","transaction":"` + sent + `","data":{"type":"raw","value":{"nodes":[{"ieeeAddr":"0x0001","networkAddress":1}],"links":[]}}}`
	if err := service.HandleResponse([]byte(matched)); err != nil {
		t.Fatal(err)
	}
	if err := service.HandleResponse([]byte(`{"status":"ok","data":{"type":"raw","value":{"nodes":[]}}}`)); err != nil {
		t.Fatal(err)
	}
	if state := service.State(); state.Status != StatusReady || len(*broadcasts) != 2 {
		t.Fatalf("late response changed state: %+v", state)
	}
}

func TestServiceSendFailureLeavesStateUnchanged(t *testing.T) {
	service, _, broadcasts, _ := serviceFixture(t, ErrMQTTUnavailable)
	defer func() { _ = service.Close() }()
	state, err := service.Request()
	if !errors.Is(err, ErrMQTTUnavailable) {
		t.Fatalf("request error = %v", err)
	}
	if state.Status != StatusIdle || len(*broadcasts) != 0 {
		t.Fatalf("send failure changed state: %+v broadcasts=%d", state, len(*broadcasts))
	}
}

func TestServiceCloseStopsTimerAndRequests(t *testing.T) {
	service, clock, broadcasts, _ := serviceFixture(t, nil)
	if _, err := service.Request(); err != nil {
		t.Fatal(err)
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
	if len(clock.timers) != 1 || !clock.timers[0].stopped {
		t.Fatalf("timer not stopped: %+v", clock.timers)
	}
	if _, err := service.Request(); !errors.Is(err, ErrServiceClosed) {
		t.Fatalf("closed request error = %v", err)
	}
	clock.funcs[0]()
	if len(*broadcasts) != 1 {
		t.Fatalf("closed timer broadcast: %d", len(*broadcasts))
	}
	if err := service.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestServiceConcurrentRequestsOnlyPublishOnce(t *testing.T) {
	service, _, _, sends := serviceFixture(t, nil)
	defer func() { _ = service.Close() }()
	const workers = 16
	done := make(chan struct{}, workers)
	for i := 0; i < workers; i++ {
		go func() {
			_, _ = service.Request()
			done <- struct{}{}
		}()
	}
	for i := 0; i < workers; i++ {
		<-done
	}
	if len(*sends) != 1 {
		t.Fatalf("published %d requests, want 1", len(*sends))
	}
}
