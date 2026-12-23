package main

import (
	"testing"
	"time"
)

func TestSceneActivity(t *testing.T) {
	activity := newSceneActivity()
	start := time.Now()
	if activity.Quiet(start, 0) {
		t.Fatal("an unmonitored scene must never be quiet")
	}
	wake, release := activity.Wake()
	defer release()
	activity.Observe(start, false, 3*time.Second)
	<-wake // the first observation always wakes consumers
	if activity.Quiet(start.Add(time.Second), 2*time.Second) {
		t.Fatal("scene turned quiet before the hold elapsed")
	}
	activity.Observe(start.Add(4*time.Second), false, 3*time.Second)
	if !activity.Quiet(start.Add(5*time.Second), 2*time.Second) {
		t.Fatal("expected a quiet scene")
	}
	if activity.Quiet(start.Add(8*time.Second), 2*time.Second) {
		t.Fatal("stale observations must not keep consumers asleep")
	}
	activity.Observe(start.Add(9*time.Second), true, 3*time.Second)
	select {
	case <-wake:
	default:
		t.Fatal("motion did not wake the consumer")
	}
}
