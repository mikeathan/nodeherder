package main

import (
	"testing"
	"time"
)

func TestParseMemUsage(t *testing.T) {
	used, limit := parseMemUsage("123.5MiB / 512MiB")
	if used != 123.5 || limit != 512 {
		t.Fatalf("unexpected memory parse: %v / %v", used, limit)
	}
	used, limit = parseMemUsage("1.5GiB / 2GiB")
	if used != 1536 || limit != 2048 {
		t.Fatalf("unexpected GiB parse: %v / %v", used, limit)
	}
}

func TestParsePercent(t *testing.T) {
	if got := parsePercent("12.34%"); got != 12.34 {
		t.Fatalf("unexpected percent: %v", got)
	}
}

func TestMetricsTrackerReportsItsWindow(t *testing.T) {
	tracker := newMetricsTracker()
	tracker.started = tracker.started.Add(-time.Minute)
	tracker.prevTime = tracker.prevTime.Add(-time.Minute)
	if first := tracker.sample(); first.WindowSecs < 60 || first.CPUPercent < 0 {
		t.Fatalf("first reading should cover the time since start: %+v", first)
	}
	if second := tracker.sample(); second.WindowSecs > 30 || second.UptimeSecs < 60 {
		t.Fatalf("later readings should cover only the time since the last: %+v", second)
	}
}
