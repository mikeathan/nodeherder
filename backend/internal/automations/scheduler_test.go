package automations_test

import (
	"context"
	"errors"
	"node-herder/internal/automations"
	"node-herder/mocks"
	utils_test "node-herder/testing"
	"node-herder/utils"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type resetCountingClock struct {
	utils.Clock
	resets atomic.Int32
}

func (c *resetCountingClock) AfterFunc(d time.Duration, fn func()) utils.Timer {
	return &resetCountingTimer{Timer: c.Clock.AfterFunc(d, fn), resets: &c.resets}
}

type resetCountingTimer struct {
	utils.Timer
	resets *atomic.Int32
}

func (t *resetCountingTimer) Reset(d time.Duration) bool { t.resets.Add(1); return t.Timer.Reset(d) }

func TestSchedulerStopRestartCommittedCallback(t *testing.T) {
	mock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC) })
	clock := &resetCountingClock{Clock: mock}
	scheduler := automations.NewScheduler(clock, context.Background())
	entered, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	if err := scheduler.At("12:00:01").Every(time.Second).Do(func() error {
		if calls.Add(1) == 1 {
			close(entered)
			<-release
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Start(); err != nil {
		t.Fatal(err)
	}
	defer scheduler.Stop()
	var once sync.Once
	defer once.Do(func() { close(release) })
	go func() { defer close(done); mock.Advance(time.Second) }()
	awaitReload(t, entered)
	if err := scheduler.Stop(); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.Start(); err != nil {
		t.Fatal(err)
	}
	once.Do(func() { close(release) })
	awaitReload(t, done)
	if clock.resets.Load() != 0 {
		t.Fatal("old completion rearmed replacement timer")
	}
	mock.Advance(time.Second)
	if calls.Load() != 2 || clock.resets.Load() != 1 {
		t.Fatal("replacement run lost or duplicated")
	}
	if err := scheduler.Stop(); err != nil {
		t.Fatal(err)
	}
	mock.Advance(10 * time.Second)
	if calls.Load() != 2 {
		t.Fatal("stopped scheduler kept firing")
	}
}

func TestPreparedScheduleCanceledBeforeActivation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC) })
	handler := automations.NewAutomationScheduler(automations.WithContext(ctx), automations.WithSchedulerClock(clock), automations.WithAutomationsFuncs())
	a := reloadRecipe(false)
	a.Schedules = []*automations.TimeSchedule{{StartAt: "12:00:01", Type: "enable"}}
	change, err := handler.Prepare(a)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handler.Prepare(a); !errors.Is(err, automations.ErrAutomationUpdateInProgress) {
		t.Fatalf("overlapping schedule prepare not rejected: %v", err)
	}
	cancel()
	if err := change.Activate(); err == nil {
		t.Fatal("canceled scheduler activated")
	}
	change.Rollback()
	change.Rollback()
	if _, err := handler.Prepare(a); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled parent preparation accepted: %v", err)
	}
	clock.Advance(48 * time.Hour)
	if handler.IsRunning(a) {
		t.Fatal("failed activation retained scheduler")
	}
}

func TestSchedulerPartialStartDoesNotLeaveTimers(t *testing.T) {
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC) })
	scheduler := automations.NewScheduler(clock, context.Background())
	var calls int
	if err := scheduler.At("12:00:01").Every(time.Second).Do(func() error { calls++; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := scheduler.At("invalid").Every(time.Second).Do(func() error { calls++; return nil }); err == nil {
		t.Fatal("invalid job accepted")
	}
	if err := scheduler.Start(); err == nil {
		t.Fatal("partial start error hidden")
	}
	clock.Advance(48 * time.Hour)
	if calls != 0 || scheduler.IsRunning() {
		t.Fatal("failed start left runnable timers")
	}
}

func TestAddTimeSchedule(t *testing.T) {
	loc, err := time.LoadLocation("Europe/London")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 10, 12, 0, 0, 0, loc)
	clock := mocks.NewMockClock(func() time.Time { return now })
	schedules := utils_test.CreateTimeSchedules(now.Add(500*time.Millisecond), now.Add(2*time.Second))
	scheduler := automations.NewScheduler(clock, context.Background())
	defer scheduler.Stop()
	var order []int
	for i, schedule := range schedules {
		id := i + 1
		if err := scheduler.At(schedule.StartAt).Every(4 * time.Second).Do(func() error { order = append(order, id); return nil }); err != nil {
			t.Fatal(err)
		}
	}
	if err := scheduler.Start(); err != nil {
		t.Fatal(err)
	}
	for i, duration := range []time.Duration{500 * time.Millisecond, 1500 * time.Millisecond, 2500 * time.Millisecond, 1500 * time.Millisecond} {
		clock.Advance(duration)
		if len(order) != i+1 || order[i] != []int{1, 2, 1, 2}[i] {
			t.Fatalf("schedule execution after step %d: %v", i, order)
		}
	}
}

func TestStopTimeSchedule(t *testing.T) {
	loc, _ := time.LoadLocation("Europe/London")
	now := time.Now().In(loc)
	start := now.Add(2000 * time.Millisecond)
	end := start.Add(2000 * time.Millisecond)

	schedules := utils_test.CreateTimeSchedules(start, end)
	s := automations.NewScheduler(utils.NewRealClock(), context.Background())

	// add start job
	err := s.Name("Start job").At(schedules[0].StartAt).Every(time.Second * 1).Do(func() error {
		t.Errorf("Start job executed")

		return nil
	})

	if err != nil {
		t.Errorf("failed to add start job %s", err.Error())
	}

	// add end job
	err = s.Name("End job").At(schedules[1].StartAt).Every(time.Second * 1).Do(func() error {
		t.Errorf("End job executed")

		return nil
	})
	if err != nil {
		t.Errorf("failed to add end job %s", err.Error())
	}

	err = s.Start()
	if err != nil {
		t.Errorf("failed to start scheduler %s", err.Error())
	}

	time.Sleep(200 * time.Millisecond)

	err = s.Stop()

	if err != nil {
		t.Errorf("failed to stop scheduler %s", err.Error())
	}
}

func TestTimeScheduleContextCancellation(t *testing.T) {

	ctx, cancel := context.WithCancel(context.Background())
	loc, _ := time.LoadLocation("Europe/London")
	now := time.Now().In(loc)
	start := now.Add(2000 * time.Millisecond)
	end := start.Add(2000 * time.Millisecond)

	schedules := utils_test.CreateTimeSchedules(start, end)
	s := automations.NewScheduler(utils.NewRealClock(), ctx)

	// add start job
	err := s.Name("Start job").At(schedules[0].StartAt).Every(time.Second * 1).Do(func() error {
		t.Errorf("Start job executed")

		return nil
	})

	if err != nil {
		t.Errorf("failed to add start job %s", err.Error())
	}

	// add end job
	err = s.Name("End job").At(schedules[1].StartAt).Every(time.Second * 1).Do(func() error {
		t.Errorf("End job executed")

		return nil
	})
	if err != nil {
		t.Errorf("failed to add end job %s", err.Error())
	}

	s.Start()

	time.Sleep(100 * time.Millisecond)

	cancel()

	time.Sleep(100 * time.Millisecond)

	<-ctx.Done()

	if s.IsRunning() {
		t.Errorf("scheduler is still running")
	}
}

func TestTimeScheduleCSupportFileFormats(t *testing.T) {

	ctx := context.Background()

	testCase := []struct {
		format string
	}{
		{
			format: "15:04:05.000",
		},
		{
			format: "15:04:05",
		},
		{
			format: "15:04",
		},
	}

	for _, tc := range testCase {
		loc, _ := time.LoadLocation("Europe/London")
		now := time.Now().In(loc)
		start := now.Add(2000 * time.Millisecond)
		end := start.Add(2000 * time.Millisecond)

		schedules := utils_test.CreateTimeSchedulesWithTimeFormat(start, end, tc.format)
		s := automations.NewScheduler(utils.NewRealClock(), ctx)
		err := s.Name("Start job").At(schedules[0].StartAt).Every(time.Second * 1).Do(func() error {
			t.Errorf("Start job executed")

			return nil
		})
		if err != nil {
			t.Errorf("failed to add start job %s", err.Error())
		}

		err = s.Name("End job").At(schedules[1].StartAt).Every(time.Second * 1).Do(func() error {
			t.Errorf("End job executed")

			return nil
		})
		if err != nil {
			t.Errorf("failed to add end job %s", err.Error())
		}

		s.Stop()
	}
}

func waitTimeout(wg *sync.WaitGroup, timeout time.Duration) bool {
	c := make(chan struct{})
	go func() {
		defer close(c)
		wg.Wait()
	}()

	select {
	case <-c:
		return true
	case <-time.After(timeout):
		return false
	}
}

func TestSetScheduleTimezoneOverridesEnvironment(t *testing.T) {
	t.Cleanup(func() { automations.SetScheduleTimezone("") })
	t.Setenv("HUB_TIMEZONE", "Europe/London")
	automations.SetScheduleTimezone("America/New_York")
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC) })
	got, err := automations.ConvertStringToTimeUTC(clock, "08:30")
	if err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 7, 1, 12, 30, 0, 0, time.UTC); !got.Equal(want) {
		t.Fatalf("got %s, want %s", got, want)
	}
}

func TestConvertStringToTimeUTCUsesHubTimezone(t *testing.T) {
	// 1 July: London is UTC+1, Berlin UTC+2, New York UTC-4.
	clock := mocks.NewMockClock(func() time.Time { return time.Date(2026, 7, 1, 9, 0, 0, 0, time.UTC) })
	for _, tc := range []struct {
		zone string
		want time.Time
	}{
		{zone: "", want: time.Date(2026, 7, 1, 7, 30, 0, 0, time.UTC)},
		{zone: "Europe/Berlin", want: time.Date(2026, 7, 1, 6, 30, 0, 0, time.UTC)},
		{zone: "America/New_York", want: time.Date(2026, 7, 1, 12, 30, 0, 0, time.UTC)},
		// Spec 075 AC-23: an unknown zone keeps the previous behaviour instead of panicking.
		{zone: "Not/AZone", want: time.Date(2026, 7, 1, 7, 30, 0, 0, time.UTC)},
	} {
		t.Run(tc.zone, func(t *testing.T) {
			t.Setenv("HUB_TIMEZONE", tc.zone)
			got, err := automations.ConvertStringToTimeUTC(clock, "08:30")
			if err != nil {
				t.Fatal(err)
			}
			if !got.Equal(tc.want) {
				t.Fatalf("got %s, want %s", got, tc.want)
			}
		})
	}
}
