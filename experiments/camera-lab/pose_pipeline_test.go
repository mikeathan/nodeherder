package main

import (
	"testing"
	"time"
)

func TestPosePaceInterval(t *testing.T) {
	insight := poseDemand{ActiveFPS: 5, QuietFPS: 2}
	exercise := poseDemand{ActiveFPS: 10, QuietFPS: 2, Always: true}
	now := time.Now()
	tests := []struct {
		name   string
		pace   posePace
		demand poseDemand
		quiet  bool
		want   time.Duration
	}{
		{"moving person", posePace{lastMovedAt: now}, insight, false, 200 * time.Millisecond},
		{"still person", posePace{lastMovedAt: now.Add(-time.Minute)}, insight, true, 500 * time.Millisecond},
		{"exercise never slows", posePace{lastMovedAt: now.Add(-time.Minute)}, exercise, true, 100 * time.Millisecond},
		{"single miss keeps rate", posePace{misses: 1}, insight, true, 200 * time.Millisecond},
		{"empty with motion", posePace{misses: 2}, insight, false, poseEmptyInterval},
		{"empty and quiet", posePace{misses: 2}, insight, true, poseEmptyQuietInterval},
		{"exercise waits for person", posePace{misses: 2}, exercise, true, 500 * time.Millisecond},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.pace.interval(test.demand, now, test.quiet); got != test.want {
				t.Fatalf("got %s want %s", got, test.want)
			}
		})
	}
}

func TestPosePaceWakeInterval(t *testing.T) {
	gestures := poseDemand{ActiveFPS: 5, QuietFPS: 2}
	exercise := poseDemand{ActiveFPS: 10, QuietFPS: 2, Always: true}
	tests := []struct {
		name   string
		pace   posePace
		demand poseDemand
		want   time.Duration
	}{
		{"still person", posePace{}, gestures, 200 * time.Millisecond},
		{"empty scene keeps its limit", posePace{misses: 2}, gestures, poseEmptyInterval},
		{"exercise waits for person", posePace{misses: 2}, exercise, 500 * time.Millisecond},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := test.pace.wakeInterval(test.demand); got != test.want {
				t.Fatalf("got %s want %s", got, test.want)
			}
		})
	}
}

func TestPosePaceAccumulatesSlowMovement(t *testing.T) {
	pace := &posePace{}
	start := time.Now()
	for i := 0; i <= 10; i++ {
		landmarks := postureLandmarks()
		for j := range landmarks {
			landmarks[j].X += 0.003 * float64(i)
		}
		pace.observe(poseResponse{PoseDetected: true, Landmarks: landmarks}, start.Add(time.Duration(i)*time.Second))
	}
	if !pace.lastMovedAt.After(start) {
		t.Fatal("slow drift was treated as standing still")
	}
}

func TestPoseGatewayMergesDemand(t *testing.T) {
	cfg := Config{MotionStreamPath: "/x", CameraHost: "127.0.0.1", RTSPPort: 1}
	gateway := newPoseGateway(cfg, newLiveManager(cfg), newSceneActivity())
	_, releaseA := gateway.subscribe(poseDemand{ActiveFPS: 2, QuietFPS: 1})
	defer releaseA()
	_, releaseB := gateway.subscribe(poseDemand{ActiveFPS: 8, QuietFPS: 8, Always: true})
	if got := gateway.demand(); got != (poseDemand{ActiveFPS: 8, QuietFPS: 8, Always: true}) {
		t.Fatalf("unexpected merged demand: %+v", got)
	}
	releaseB()
	if got := gateway.demand(); got != (poseDemand{ActiveFPS: 2, QuietFPS: 1}) {
		t.Fatalf("demand was not released: %+v", got)
	}
}
