package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync/atomic"
	"testing"
	"time"
)

func TestApiServerReturnsOnListenFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewHttpServer(-1, WithContext(ctx))
	done := make(chan struct{})
	go func() {
		if err := server.Listen(); err == nil {
			t.Error("listener failure was hidden")
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("failed listener retained background waiters")
	}
}

func TestApiServerJoinsShutdownHooksOnListenFailure(t *testing.T) {
	server := NewHttpServer(-1)
	want := errors.New("shutdown failure")
	called := false
	server.AddShutdownHook(func(ctx context.Context) error {
		called = true
		if _, ok := ctx.Deadline(); !ok {
			t.Error("shutdown context has no deadline")
		}
		return want
	})
	if err := server.Listen(); !called || !errors.Is(err, want) {
		t.Fatalf("called=%v error=%v", called, err)
	}
}

func TestApiServerLetsInFlightRequestsFinishBeforeHooks(t *testing.T) {
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := probe.Addr().(*net.TCPAddr).Port
	probe.Close()

	entered := make(chan struct{})
	release := make(chan struct{})
	var finished atomic.Bool
	router := NewRouter()
	router.PublicGET("/slow", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		finished.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	server := NewHttpServer(port, WithContext(ctx), WithRouter(router))
	hookSawFinished := make(chan bool, 1)
	server.AddShutdownHook(func(context.Context) error {
		hookSawFinished <- finished.Load()
		return nil
	})
	listened := make(chan error, 1)
	go func() { listened <- server.Listen() }()

	status := make(chan int, 1)
	go func() {
		url := fmt.Sprintf("http://127.0.0.1:%d/slow", port)
		var resp *http.Response
		var err error
		for i := 0; i < 100; i++ { // wait for the listener to come up
			if resp, err = http.Get(url); err == nil {
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
		if err != nil {
			status <- -1
			return
		}
		resp.Body.Close()
		status <- resp.StatusCode
	}()

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("request never reached the handler")
	}
	cancel() // shutdown starts while the request is in flight
	time.Sleep(50 * time.Millisecond)
	close(release)

	if got := <-status; got != http.StatusOK {
		t.Fatalf("in-flight request status = %d, want 200 (spec 075 AC-24)", got)
	}
	if err := <-listened; err != nil {
		t.Fatalf("Listen returned %v", err)
	}
	if !<-hookSawFinished {
		t.Fatal("shutdown hooks ran before the in-flight request finished")
	}
}
