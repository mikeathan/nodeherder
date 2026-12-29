package utils_test

import (
	"errors"
	"node-herder/utils"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestNewActiveStateTimer(t *testing.T) {
	timer := utils.NewActiveStateTimer()

	assert.NotNil(t, timer, "NewActiveStateTimer should return a non-nil timer")
}

func TestStartActiveState_AlreadyActive(t *testing.T) {
	mockCallback := func(bool) error { return nil }
	timer := utils.NewActiveStateTimer()

	err := timer.Start(mockCallback, time.Second)
	assert.NoError(t, err, "First Start should not return an error")

	err = timer.Start(mockCallback, time.Second)
	assert.EqualError(t, err, "state already active", "Second Start should return an error")
}

func TestStartActiveState_CallbackError(t *testing.T) {
	mockCallback := func(bool) error { return errors.New("callback error") }
	timer := utils.NewActiveStateTimer()

	err := timer.Start(mockCallback, time.Second)

	assert.EqualError(t, err, "callback error", "Start should return the callback error")
}

func TestStartActiveState_Success(t *testing.T) {
	mockCallback := func(bool) error { return nil }
	timer := utils.NewActiveStateTimer()

	duration := 100 * time.Millisecond

	err := timer.Start(mockCallback, time.Microsecond)
	assert.NoError(t, err, "Start should not return an error")

	time.Sleep(duration + 20*time.Millisecond) // Wait for timer to expire

	err = timer.Start(mockCallback, duration) // Subsequent start should now succeed
	assert.NoError(t, err, "Subsequent Start should now succeed")
}

func TestStopActiveStateTimer_NoTimer(t *testing.T) {
	timer := utils.NewActiveStateTimer()

	err := timer.Stop(true)
	assert.NoError(t, err, "Stop should not return an error")
}

func TestStopActiveStateTimer_WithTimer(t *testing.T) {
	mockCallback := func(bool) error { return nil }
	timer := utils.NewActiveStateTimer()

	duration := 100 * time.Millisecond
	timer.Start(mockCallback, duration)

	err := timer.Stop(true)
	assert.NoError(t, err, "Stop should not return an error")

	time.Sleep(duration + 20*time.Millisecond) // Wait a bit after stop
	err = timer.Start(mockCallback, duration)  // Subsequent start should now succeed
	assert.NoError(t, err, "Subsequent Start should now succeed")
}

func TestStopActiveStateTimer_WithoutCallback(t *testing.T) {
	mockCallback := func(bool) error { return nil }
	timer := utils.NewActiveStateTimer()

	duration := 100 * time.Millisecond
	timer.Start(mockCallback, duration)

	err := timer.Stop(false)
	assert.NoError(t, err, "Stop should not return an error")

	time.Sleep(duration + 20*time.Millisecond) // Wait a bit after stop
	err = timer.Start(mockCallback, duration)  // Subsequent start should now succeed
	assert.NoError(t, err, "Subsequent Start should now succeed")
}

func TestConcurrentStartStop(t *testing.T) {
	mockCallback := func(bool) error { return nil }
	timer := utils.NewActiveStateTimer()

	var wg sync.WaitGroup
	numRoutines := 10

	for i := 0; i < numRoutines; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 5; j++ {
				timer.Start(mockCallback, 0*time.Millisecond)
				time.Sleep(5 * time.Millisecond)
				timer.Stop(false)
				time.Sleep(5 * time.Millisecond)
			}
		}()
	}
	wg.Wait()
}

func TestActiveStateTimerSync(t *testing.T) {
	timer := utils.NewActiveStateTimer()
	calls := 0
	callback := func(bool) error { calls++; return nil }
	timer.Sync(true)
	if err := timer.Start(callback, time.Minute); err == nil {
		t.Fatal("Start accepted while externally synced active")
	}
	if calls != 0 {
		t.Fatalf("Sync(true) invoked callback %d times", calls)
	}
	timer.Sync(false)
	if err := timer.Start(callback, time.Minute); err != nil {
		t.Fatalf("Start after Sync(false): %v", err)
	}
	if calls != 1 {
		t.Fatalf("Start callback calls = %d, want 1", calls)
	}
	timer.Sync(false)
	if err := timer.Start(callback, time.Minute); err != nil {
		t.Fatalf("Start after clearing active timer: %v", err)
	}
}
