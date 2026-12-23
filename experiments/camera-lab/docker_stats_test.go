package main

import (
	"fmt"
	"math"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDockerStatsFromSocket(t *testing.T) {
	// Unix socket paths have a short length limit, so t.TempDir is unsuitable.
	dir, err := os.MkdirTemp("/tmp", "lab")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socket := filepath.Join(dir, "d.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC()
	oneShots := make(chan bool, 10)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "go2rtc") {
			http.NotFound(w, r)
			return
		}
		oneShot := r.URL.Query().Get("one-shot") == "true"
		oneShots <- oneShot
		at, used, before := start, 2_000_000_000, fmt.Sprintf(`,"preread":%q,"precpu_stats":{"cpu_usage":{"total_usage":1500000000}}`, start.Add(-time.Second).Format(time.RFC3339Nano))
		if oneShot {
			at, used, before = start.Add(10*time.Second), 5_000_000_000, ""
		}
		fmt.Fprintf(w, `{"read":%q,"cpu_stats":{"cpu_usage":{"total_usage":%d}}%s,"memory_stats":{"usage":314572800,"limit":1073741824,"stats":{"inactive_file":104857600}}}`,
			at.Format(time.RFC3339Nano), used, before)
	}))
	server.Listener.Close()
	server.Listener = listener
	server.Start()
	defer server.Close()

	stats := newDockerStats(socket)
	for i, want := range []float64{50, 30} {
		result, found := stats.collectFromSocket(t.Context())
		if !found {
			t.Fatal("detector not found")
		}
		if result[0].Running || result[0].Error != "not running" {
			t.Fatalf("missing container reported as %+v", result[0])
		}
		if got := result[1]; math.Abs(got.CPUPercent-want) > 0.01 || got.MemUsageMB != 200 || got.MemLimitMB != 1024 {
			t.Fatalf("reading %d: %+v, want cpu %.0f", i, got, want)
		}
		if oneShot := <-oneShots; oneShot != (i > 0) {
			t.Fatalf("reading %d: one-shot=%v", i, oneShot)
		}
	}
}

func TestCPUPercentAfterContainerRestart(t *testing.T) {
	now := time.Now()
	previous := cpuCounter{usedNanos: 9e9, at: now.Add(-time.Second)}
	if got := (cpuCounter{usedNanos: 1e9, at: now}).percentSince(previous); got != 0 {
		t.Fatalf("got %f", got)
	}
}

func TestDockerSocketPath(t *testing.T) {
	for host, want := range map[string]string{
		"":                          defaultDockerSocket,
		"unix:///run/user/1/d.sock": "/run/user/1/d.sock",
		"tcp://127.0.0.1:2375":      "",
	} {
		t.Setenv("DOCKER_HOST", host)
		if got := dockerSocketPath(); got != want {
			t.Errorf("%q: got %q want %q", host, got, want)
		}
	}
}
