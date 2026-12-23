package main

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	defaultDockerSocket = "/var/run/docker.sock"
	// Older counters would hide recent load behind a long average.
	maxCounterAge = time.Minute
)

// cpuCounter is the CPU time a container had used at one moment.
type cpuCounter struct {
	usedNanos uint64
	at        time.Time
}

func (c cpuCounter) percentSince(previous cpuCounter) float64 {
	elapsed := c.at.Sub(previous.at)
	// The counter restarts from zero together with the container.
	if previous.at.IsZero() || elapsed <= 0 || c.usedNanos < previous.usedNanos {
		return 0
	}
	return float64(c.usedNanos-previous.usedNanos) / float64(elapsed.Nanoseconds()) * 100
}

// dockerStats reads container usage from the Docker socket. That avoids
// starting two docker processes per reading. Callers must not run collect
// concurrently.
type dockerStats struct {
	client   *http.Client
	previous map[string]cpuCounter
}

func newDockerStats(socket string) *dockerStats {
	stats := &dockerStats{previous: map[string]cpuCounter{}}
	if socket != "" {
		stats.client = &http.Client{Transport: &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				return (&net.Dialer{}).DialContext(ctx, "unix", socket)
			},
			IdleConnTimeout: time.Minute,
		}}
	}
	return stats
}

// dockerSocketPath returns "" when Docker is not reached through a local socket.
func dockerSocketPath() string {
	if host := os.Getenv("DOCKER_HOST"); host != "" {
		path, local := strings.CutPrefix(host, "unix://")
		if !local {
			return ""
		}
		return path
	}
	return defaultDockerSocket
}

// collect returns usage per service. It falls back to the docker command when
// the socket shows no lab container, for example with another Docker context.
func (d *dockerStats) collect(ctx context.Context) []containerMetrics {
	if d.client != nil {
		if result, found := d.collectFromSocket(ctx); found {
			return result
		}
	}
	return collectContainerMetrics()
}

func (d *dockerStats) collectFromSocket(ctx context.Context) ([]containerMetrics, bool) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	result := make([]containerMetrics, len(labContainers))
	counters := make([]cpuCounter, len(labContainers))
	var wg sync.WaitGroup
	for i, target := range labContainers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			result[i], counters[i] = d.read(ctx, target.name, d.previous[target.name])
			result[i].Service, result[i].Name = target.service, target.name
		}()
	}
	wg.Wait()
	found := false
	for i, target := range labContainers {
		d.previous[target.name] = counters[i]
		found = found || result[i].Running
	}
	return result, found
}

type dockerCPU struct {
	Usage struct {
		Total uint64 `json:"total_usage"`
	} `json:"cpu_usage"`
}

type dockerStatsResponse struct {
	Read        time.Time `json:"read"`
	PreviousAt  time.Time `json:"preread"`
	CPU         dockerCPU `json:"cpu_stats"`
	PreviousCPU dockerCPU `json:"precpu_stats"`
	Memory      struct {
		Usage uint64 `json:"usage"`
		Limit uint64 `json:"limit"`
		Stats struct {
			InactiveFile      uint64 `json:"inactive_file"`       // cgroup v2
			TotalInactiveFile uint64 `json:"total_inactive_file"` // cgroup v1
		} `json:"stats"`
	} `json:"memory_stats"`
}

func (d *dockerStats) read(ctx context.Context, name string, previous cpuCounter) (containerMetrics, cpuCounter) {
	url := "http://docker/containers/" + name + "/stats?stream=false"
	recent := !previous.at.IsZero() && time.Since(previous.at) < maxCounterAge
	if recent {
		// Without one-shot Docker waits a second to take two samples itself.
		url += "&one-shot=true"
	}
	stats, err := d.fetch(ctx, url)
	if err != nil {
		return containerMetrics{Error: err.Error()}, cpuCounter{}
	}
	if stats.Read.IsZero() {
		return containerMetrics{Error: "not running"}, cpuCounter{}
	}
	current := cpuCounter{usedNanos: stats.CPU.Usage.Total, at: stats.Read}
	if !recent {
		previous = cpuCounter{usedNanos: stats.PreviousCPU.Usage.Total, at: stats.PreviousAt}
	}
	metrics := containerMetrics{Running: true, CPUPercent: current.percentSince(previous)}
	const mb = 1024 * 1024
	// Like "docker stats", leave out file cache that Linux can drop at any time.
	cache := max(stats.Memory.Stats.InactiveFile, stats.Memory.Stats.TotalInactiveFile)
	used := stats.Memory.Usage - min(cache, stats.Memory.Usage)
	metrics.MemUsageMB = float64(used) / mb
	if stats.Memory.Limit > 0 {
		metrics.MemLimitMB = float64(stats.Memory.Limit) / mb
		metrics.MemPercent = float64(used) / float64(stats.Memory.Limit) * 100
	}
	return metrics, current
}

func (d *dockerStats) fetch(ctx context.Context, url string) (dockerStatsResponse, error) {
	var stats dockerStatsResponse
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return stats, err
	}
	response, err := d.client.Do(request)
	if err != nil {
		return stats, fmt.Errorf("docker unavailable")
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return stats, fmt.Errorf("not running")
	default:
		return stats, fmt.Errorf("stats unavailable")
	}
	if err := json.NewDecoder(response.Body).Decode(&stats); err != nil {
		return stats, fmt.Errorf("stats unavailable")
	}
	return stats, nil
}
