package main

import (
	"testing"
	"time"
)

func TestReadPauseFollowsFastestSubscriber(t *testing.T) {
	manager := newLiveManager(Config{})
	session := &liveSession{subs: map[chan []byte]*liveSubscriber{make(chan []byte): {interval: time.Second}}}
	for _, step := range []struct{ interval, want time.Duration }{
		{time.Second, 40 * time.Millisecond},
		{100 * time.Millisecond, 25 * time.Millisecond},
		{0, 0},
	} {
		session.subs[make(chan []byte)] = &liveSubscriber{interval: step.interval}
		if got := readPause(manager.fastestInterval(session)); got != step.want {
			t.Fatalf("interval %s: got %s want %s", step.interval, got, step.want)
		}
	}
}

func TestSetIntervalTakesEffectAtOnce(t *testing.T) {
	manager := newLiveManager(Config{})
	ch := make(chan []byte, 10)
	now := time.Now()
	session := &liveSession{subs: map[chan []byte]*liveSubscriber{ch: {interval: time.Second, nextAt: now.Add(time.Second)}}}
	manager.sessions["/x"] = session
	manager.setInterval("/x", ch, 100*time.Millisecond, now)
	manager.publish(session, []byte{1}, now.Add(150*time.Millisecond))
	if len(ch) != 1 {
		t.Fatal("a faster interval must not wait for the old slot")
	}
}

func TestLivePublishHonorsIntervals(t *testing.T) {
	manager := newLiveManager(Config{})
	every := make(chan []byte, 100)
	slow := make(chan []byte, 100)
	session := &liveSession{subs: map[chan []byte]*liveSubscriber{
		every: {},
		slow:  {interval: time.Second},
	}}
	source := []byte{1}
	start := time.Now()
	for i := 0; i < 150; i++ { // 10 s at 15 fps
		manager.publish(session, source, start.Add(time.Duration(i)*time.Second/15))
	}
	if len(every) != 100 || len(slow) != 10 {
		t.Fatalf("unexpected deliveries: every=%d (capped) slow=%d", len(every), len(slow))
	}
	source[0] = 2
	if frame := <-slow; frame[0] != 1 {
		t.Fatal("subscribers must not share the stream's reused buffer")
	}
}

func TestOpenTimeCountsOpenAndClosedStreams(t *testing.T) {
	manager := newLiveManager(Config{CameraHost: "127.0.0.1", RTSPPort: 1})
	_, release := manager.subscribe("/x", time.Second)
	if got := manager.openTime(time.Now().Add(time.Minute)); got < time.Minute {
		t.Fatalf("open stream not counted: %s", got)
	}
	release()
	closed := manager.openTime(time.Now())
	if closed <= 0 || manager.openTime(time.Now().Add(time.Hour)) != closed {
		t.Fatalf("closed stream still counts: %s", closed)
	}
}
