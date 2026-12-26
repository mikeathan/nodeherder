package main

import (
	"path/filepath"
	"testing"
	"time"
)

func TestViewIsNormalOnlyWhenProven(t *testing.T) {
	yes, no := func() bool { return true }, func() bool { return false }
	now := time.Now()
	path := filepath.Join(t.TempDir(), "view.json")
	view := newCameraView(path, yes, no)
	expect := func(want string) {
		t.Helper()
		if got := view.State(now); got != want {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	expect(viewUnknown)
	home := viewPosition{0.1, 0.2}
	if err := view.Confirm(home, now); err != nil {
		t.Fatal(err)
	}
	expect(viewNormal)

	view.MoveSent(now, maxMoveTime, nil)
	expect(viewMoving)
	if view.Confirm(home, now) == nil {
		t.Fatal("a moving view was confirmed")
	}
	now = now.Add(maxMoveTime + viewSettle)
	view.Read(home, now)
	expect(viewUnknown) // the camera reported no movement after a move
	view.Read(viewPosition{0.8, 0.2}, now)
	now = now.Add(viewSettle)
	expect(viewAway)
	view.Read(home, now)
	now = now.Add(viewSettle)
	expect(viewNormal)

	// A go-to is trusted only when the camera reports to have arrived.
	target := viewPosition{0.5, 0.5}
	view.MoveSent(now, 0, &target)
	now = now.Add(viewSettle)
	view.Read(home, now)
	expect(viewUnknown)
	view.MoveSent(now, 0, &home)
	view.Read(home, now)
	now = now.Add(viewSettle)
	expect(viewNormal)

	view = newCameraView(path, yes, no) // restart
	expect(viewUnknown)
	view.Read(home, now)
	expect(viewNormal)
	view.SceneChanged(now)
	expect(viewMoving)

	view = newCameraView(path, yes, yes) // the camera also turns by itself
	view.Read(home, now)
	expect(viewNormal)
	now = now.Add(trackingFreshness + time.Second)
	expect(viewUnknown)

	view = newCameraView("", no, no)
	expect(viewNormal)
}
