package notify

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"node-herder/models/settings"
	"node-herder/utils"
	"strings"
	"sync"
	"testing"
	"time"
)

// stubClock is a manually advanced utils.Clock for dedupe-window tests.
// Timers never fire on their own (watcher loop tests use Poll directly).
type stubClock struct {
	mu  sync.Mutex
	now time.Time
}

type stubTimer struct{}

func (stubTimer) Stop() bool               { return true }
func (stubTimer) Reset(time.Duration) bool { return true }
func (c *stubClock) Now() time.Time        { c.mu.Lock(); defer c.mu.Unlock(); return c.now }
func (c *stubClock) Sleep(time.Duration)   {}
func (c *stubClock) CompareWithNow(t time.Time, op utils.EqualityOperator) bool {
	fn, ok := utils.EqualityOperators[op]
	return ok && fn(c.Now(), t)
}
func (c *stubClock) IsInRange(start, end time.Time) bool {
	now := c.Now()
	return !now.Before(start) && !now.After(end)
}
func (c *stubClock) AfterFunc(time.Duration, func()) utils.Timer { return stubTimer{} }
func (c *stubClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

var _ utils.Clock = (*stubClock)(nil)

// fakeNtfy captures requests for assertions.
type fakeNtfy struct {
	mu       sync.Mutex
	requests []fakeNtfyRequest
	status   int
}

type fakeNtfyRequest struct {
	Path     string
	Title    string
	Priority string
	Body     string
}

func (f *fakeNtfy) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		f.mu.Lock()
		f.requests = append(f.requests, fakeNtfyRequest{
			Path:     r.URL.Path,
			Title:    r.Header.Get("Title"),
			Priority: r.Header.Get("Priority"),
			Body:     string(body),
		})
		f.mu.Unlock()
		status := f.status
		if status == 0 {
			status = http.StatusOK
		}
		w.WriteHeader(status)
		_, _ = fmt.Fprint(w, `{"id":"abc"}`)
	})
}

func (f *fakeNtfy) captured() []fakeNtfyRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeNtfyRequest(nil), f.requests...)
}

func newTestDispatcher(serverURL, topic string, clock *stubClock) (*Dispatcher, *settings.NotifyConfig) {
	cfg := &settings.NotifyConfig{Enabled: true, ServerURL: serverURL, Topic: topic, HealthAlerts: true}
	return NewDispatcher(func() *settings.NotifyConfig { return cfg }, clock), cfg
}

func TestDispatcherSendsToNtfy(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, _ := newTestDispatcher(server.URL, "home-alerts", clock)

	err := dispatcher.Send(context.Background(), Message{Title: "Lamp on", Body: "Hallway lamp turned on", Priority: 4})
	if err != nil {
		t.Fatal(err)
	}
	requests := fake.captured()
	if len(requests) != 1 {
		t.Fatalf("requests = %d, want 1", len(requests))
	}
	req := requests[0]
	if req.Path != "/home-alerts" {
		t.Fatalf("path = %q, want /home-alerts", req.Path)
	}
	if req.Title != "Lamp on" || req.Priority != "high" || req.Body != "Hallway lamp turned on" {
		t.Fatalf("request = %+v", req)
	}
	status := dispatcher.Status()
	if !status.Configured || status.SentCount != 1 || status.LastSentAt == nil || status.LastError != "" {
		t.Fatalf("status = %+v", status)
	}
}

func TestDispatcherDedupeWindow(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, _ := newTestDispatcher(server.URL, "home-alerts", clock)
	msg := Message{Title: "Alert", Body: "same body", Priority: 3}

	for i := 0; i < 3; i++ {
		if err := dispatcher.Send(context.Background(), msg); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(fake.captured()); got != 1 {
		t.Fatalf("requests within dedupe window = %d, want 1", got)
	}
	if status := dispatcher.Status(); status.SentCount != 1 || status.SuppressedCount != 2 {
		t.Fatalf("status = %+v, want sent 1 suppressed 2", status)
	}

	clock.Advance(DedupeWindow + time.Second)
	if err := dispatcher.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if got := len(fake.captured()); got != 2 {
		t.Fatalf("requests after window = %d, want 2", got)
	}
}

func TestDispatcherDisabledAndUnconfigured(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, cfg := newTestDispatcher(server.URL, "home-alerts", clock)
	msg := Message{Title: "t", Body: "b", Priority: 3}

	cfg.Enabled = false
	if err := dispatcher.Send(context.Background(), msg); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled send err = %v, want ErrDisabled", err)
	}
	cfg.Enabled = true
	cfg.Topic = ""
	if err := dispatcher.Send(context.Background(), msg); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("topicless send err = %v, want ErrNotConfigured", err)
	}
	if got := len(fake.captured()); got != 0 {
		t.Fatalf("requests = %d, want 0 (nothing transmitted)", got)
	}
	if dispatcher.Status().Configured {
		t.Fatal("status must report not configured without a topic")
	}
}

func TestDispatcherSendFailureIsBounded(t *testing.T) {
	fake := &fakeNtfy{status: http.StatusInternalServerError}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, _ := newTestDispatcher(server.URL, "secret-topic", clock)

	err := dispatcher.Send(context.Background(), Message{Title: "t", Body: "b", Priority: 3})
	if !errors.Is(err, ErrSendFailed) {
		t.Fatalf("err = %v, want ErrSendFailed", err)
	}
	if strings.Contains(err.Error(), "secret-topic") {
		t.Fatalf("error leaked the topic: %v", err)
	}
	status := dispatcher.Status()
	if status.LastError != ErrorCategorySendFailed || status.SentCount != 0 {
		t.Fatalf("status = %+v, want send_failed category and no sends", status)
	}
}

func TestDispatcherConcurrentDuplicatesSendOnce(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(25 * time.Millisecond) // widen the race window deterministically
		fake.handler().ServeHTTP(w, r)
	}))
	defer server.Close()
	clock := &stubClock{now: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)}
	dispatcher, _ := newTestDispatcher(server.URL, "home-alerts", clock)
	msg := Message{Title: "Alert", Body: "same", Priority: 3}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_ = dispatcher.Send(context.Background(), msg)
		}()
	}
	wg.Wait()
	if got := len(fake.captured()); got != 1 {
		t.Fatalf("concurrent duplicate requests = %d, want exactly 1 transmission", got)
	}
	status := dispatcher.Status()
	if status.SentCount != 1 || status.SuppressedCount != 7 {
		t.Fatalf("status = %+v, want sent 1 suppressed 7", status)
	}

	// SendObserved reports suppression truthfully for the test endpoint.
	sent, err := dispatcher.SendObserved(context.Background(), msg)
	if err != nil || sent {
		t.Fatalf("SendObserved duplicate = (%v, %v), want (false, nil)", sent, err)
	}
}

func TestNtfyChannelPriorityHeader(t *testing.T) {
	fake := &fakeNtfy{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	channel := &NtfyChannel{ServerURL: server.URL, Topic: "alerts"}

	if err := channel.Send(context.Background(), Message{Title: "x", Body: "y", Priority: 5}); err != nil {
		t.Fatal(err)
	}
	if err := channel.Send(context.Background(), Message{Title: "x", Body: "y", Priority: 99}); err != nil {
		t.Fatal(err)
	}
	requests := fake.captured()
	if requests[0].Priority != "max" {
		t.Fatalf("priority 5 header = %q, want max", requests[0].Priority)
	}
	if requests[1].Priority != "" {
		t.Fatalf("out-of-range priority header = %q, want omitted (default)", requests[1].Priority)
	}
}
