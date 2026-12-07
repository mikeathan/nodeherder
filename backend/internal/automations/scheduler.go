package automations

import (
	"context"
	"errors"
	"fmt"
	"node-herder/models/settings"
	"node-herder/utils"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"go.uber.org/atomic"
)

var (
	ErrUnsupportedTimeFormat = errors.New("scheduler: the given time format is not supported")
	ErrIsRunning             = errors.New("scheduler: the scheduler is already running")
	ErrNotRunning            = errors.New("scheduler: the scheduler is not running")
	ErrNoJobsScheduled       = errors.New("scheduler: no jobs scheduled")
	ErrJobIsRunning          = errors.New("scheduler: the job is already running")

	timeWithSeconds      = regexp.MustCompile(`(?m)^\d{1,2}:\d\d:\d\d$`)
	timeWithMilliseconds = regexp.MustCompile(`^\d{2}:\d{2}:\d{2}\.\d{3}$`)
	timeWithoutSeconds   = regexp.MustCompile(`(?m)^\d{1,2}:\d\d$`)
)

type job struct {
	Name            string
	Id              uuid.UUID
	Action          func() error
	StartAtDuration time.Duration
	startAtTime     string
	RepeatEvery     time.Duration
	timer           utils.Timer
	Error           error
	lock            *sync.RWMutex
	isRunning       *atomic.Bool
	clock           utils.Clock
	runID           uint64
}

func newJob(clock utils.Clock) *job {

	id := uuid.New()
	return &job{
		Name: id.String(),
		Id:   id,
		Action: func() error {
			return nil
		},
		StartAtDuration: 0,
		RepeatEvery:     0,
		timer:           nil,
		Error:           nil,
		lock:            &sync.RWMutex{},
		isRunning:       atomic.NewBool(false),
		clock:           clock,
	}
}

func (j *job) IsRunning() bool {
	return j.isRunning.Load()
}

func (j *job) Stop() {
	defer j.lock.Unlock()

	j.lock.Lock()
	if j.timer != nil {
		j.timer.Stop()
	}

	j.isRunning.Store(false)
	j.runID++
}

func (j *job) Start() error {
	j.lock.Lock()
	defer j.lock.Unlock()

	if j.Error != nil {
		utils.LogErrorf("Job %s failed: %s", j.Name, j.Error.Error())
		return j.Error
	}

	// Recalculate the start duration to ensure we don't execute immediately if time has passed
	startDuration, err := j.getStartAtDuration()
	if err != nil {
		utils.LogErrorf("Job %s failed to calculate start duration: %s", j.Name, err.Error())
		j.Error = err
		return err
	}

	j.StartAtDuration = startDuration

	j.isRunning.Store(true)
	j.runID++
	runID := j.runID
	j.timer = j.clock.AfterFunc(j.StartAtDuration, func() {
		j.lock.RLock()
		running := j.IsRunning() && j.runID == runID
		j.lock.RUnlock()
		if !running {
			return
		}
		utils.LogInfo("Executing job ", j.Name)

		err := j.Action()
		if err != nil {
			utils.LogErrorf("Job %s failed: %s", j.Name, err.Error())
		}
		// Stop is non-joining: a committed callback may finish, but it must not
		// rearm its timer after cancellation or replacement.
		j.lock.Lock()
		defer j.lock.Unlock()
		if j.runID != runID {
			return
		}
		if err != nil {
			j.Error = errors.Join(j.Error, err)
		}

		if j.IsRunning() && j.RepeatEvery > 0 {
			nextStart, err := j.getStartAtDuration()
			if err != nil {
				j.Error = errors.Join(j.Error, err)
				return
			}
			j.timer.Reset(nextStart)
		}
	})

	return nil
}

func (j *job) getStartAtDuration() (time.Duration, error) {

	if j.startAtTime == "" {
		return 0, nil
	}

	startAtTime, err := ConvertStringToTimeUTC(j.clock, j.startAtTime)
	if err != nil {
		utils.LogError("Error parsing start time:", err)
		return 0, err
	}
	now := j.clock.Now()
	// Preserve milliseconds by using the parsed nanosecond component
	startTime := time.Date(
		now.Year(), now.Month(), now.Day(),
		startAtTime.Hour(), startAtTime.Minute(), startAtTime.Second(), startAtTime.Nanosecond(),
		now.Location(),
	)

	// If start time is still in the future → wait until then.
	if now.Before(startTime) {
		return startTime.Sub(now), nil
	}

	// If RepeatEvery is not set, don't schedule again.
	if j.RepeatEvery <= 0 {
		return 0, nil
	}

	// Calculate next valid future start.
	elapsed := now.Sub(startTime)
	skippedIntervals := int64(elapsed / j.RepeatEvery)
	nextStartTime := startTime.Add(time.Duration(skippedIntervals+1) * j.RepeatEvery)

	return nextStartTime.Sub(now), nil
}

type Scheduler struct {
	ctx             context.Context
	jobs            map[uuid.UUID]*job
	inScheduleChain *uuid.UUID
	isRunning       *atomic.Bool
	jobsLock        *sync.RWMutex
	clock           utils.Clock
	watchOnce       sync.Once
}

func NewScheduler(clock utils.Clock, ctx context.Context) *Scheduler {

	s := &Scheduler{
		ctx:             ctx,
		jobs:            map[uuid.UUID]*job{},
		inScheduleChain: nil,
		isRunning:       atomic.NewBool(false),
		jobsLock:        &sync.RWMutex{},
		clock:           clock,
	}

	return s
}

func (s *Scheduler) FindJobByStartTime(startTime string) *job {
	s.jobsLock.RLock()
	defer s.jobsLock.RUnlock()
	for _, job := range s.jobs {
		if job.startAtTime == startTime {
			return job
		}
	}
	return nil
}

func (s *Scheduler) JobByStartAt(startAt string) *job {
	return s.FindJobByStartTime(startAt)
}

func (s *Scheduler) getCurrentJob() *job {
	if s.inScheduleChain != nil {
		return s.jobs[*s.inScheduleChain]
	}

	j := newJob(s.clock)
	s.jobs[j.Id] = j
	s.inScheduleChain = &j.Id

	return j
}

func (s *Scheduler) Name(name string) *Scheduler {
	job := s.getCurrentJob()

	job.Name = name
	return s
}

func (s *Scheduler) Every(duration time.Duration) *Scheduler {
	job := s.getCurrentJob()

	job.RepeatEvery = duration
	return s
}

func (s *Scheduler) At(timeString string) *Scheduler {

	job := s.getCurrentJob()

	job.startAtTime = timeString
	startAtTime, err := job.getStartAtDuration()
	if err != nil {
		utils.LogError("Error parsing start time:", err)
		job.Error = err
		return s
	}

	job.StartAtDuration = startAtTime
	return s
}

func (s *Scheduler) Do(action func() error) error {
	job := s.getCurrentJob()

	job.Action = action

	s.inScheduleChain = nil

	if job.Error != nil {
		return fmt.Errorf("job %s failed: %s", job.Name, job.Error.Error())
	}
	return nil
}

// DefaultHubTimezone is the zone automation clock times are read in when no saved or
// environment zone is valid. It aliases the settings fallback so both owners agree.
const DefaultHubTimezone = settings.FallbackHubTimezone

var scheduleZone struct {
	sync.Mutex
	name     string
	loc      *time.Location
	override string
}

// SetScheduleTimezone applies the saved hub timezone without a restart. An empty
// value clears the override and returns to the environment/default resolution used
// before the settings field existed. The scheduler re-parses schedules separately.
func SetScheduleTimezone(name string) {
	scheduleZone.Lock()
	defer scheduleZone.Unlock()
	scheduleZone.override = strings.TrimSpace(name)
	// Drop the cached location so the next read resolves the new name.
	scheduleZone.loc = nil
}

// ScheduleLocation returns the zone automation clock times (schedules and time ranges) are
// interpreted in: the saved hub timezone, then HUB_TIMEZONE, then TZ, then
// DefaultHubTimezone. An unknown name is reported once and falls back to the default, then
// to UTC, so a typo never stops schedules (spec 075 AC-23).
func ScheduleLocation() *time.Location {
	scheduleZone.Lock()
	name := strings.TrimSpace(scheduleZone.override)
	if name == "" {
		name = strings.TrimSpace(os.Getenv("HUB_TIMEZONE"))
	}
	if name == "" {
		name = strings.TrimSpace(os.Getenv("TZ"))
	}
	if name == "" {
		name = DefaultHubTimezone
	}
	if scheduleZone.loc != nil && scheduleZone.name == name {
		loc := scheduleZone.loc
		scheduleZone.Unlock()
		return loc
	}

	loc, err := time.LoadLocation(name)
	invalid := err != nil
	if invalid {
		if fallback, fallbackErr := time.LoadLocation(DefaultHubTimezone); fallbackErr == nil {
			loc = fallback
		} else {
			loc = time.UTC
		}
	}
	scheduleZone.name, scheduleZone.loc = name, loc
	scheduleZone.Unlock()

	// Log after releasing the lock: the remote hook may broadcast, and schedule
	// parsing must not hold this mutex across that call.
	if invalid {
		utils.LogWarnf("hub timezone %q is not a known time zone; using %s", name, DefaultHubTimezone)
	}
	return loc
}

// ConvertStringToTimeUTC reads a clock time ("15:04", "15:04:05" or "15:04:05.000") as today's
// time in ScheduleLocation and returns it in UTC.
func ConvertStringToTimeUTC(clock utils.Clock, timeString string) (time.Time, error) {

	var layout string
	if timeWithMilliseconds.MatchString(timeString) {
		layout = "15:04:05.000"
	} else if timeWithSeconds.MatchString(timeString) {
		layout = "15:04:05"
	} else if timeWithoutSeconds.MatchString(timeString) {
		layout = "15:04"
	} else {
		return time.Time{}, ErrUnsupportedTimeFormat
	}

	loc := ScheduleLocation()
	t, err := time.ParseInLocation(layout, timeString, loc)
	if err != nil {
		return time.Time{}, ErrUnsupportedTimeFormat
	}

	// convert to UTC
	now := clock.Now().In(loc)
	utcTime := time.Date(now.Year(), now.Month(), now.Day(),
		t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), loc)

	return utcTime.UTC(), nil
}

func (s *Scheduler) IsRunning() bool {
	return s.isRunning.Load()
}

func (s *Scheduler) setRunning(vaue bool) {
	s.isRunning.Store(vaue)
}

func (s *Scheduler) Start() error {
	s.jobsLock.Lock()
	defer s.jobsLock.Unlock()
	if err := s.ctx.Err(); err != nil {
		return err
	}

	if s.IsRunning() {
		utils.LogInfo("Scheduler already running")
		return ErrIsRunning
	}

	if len(s.jobs) == 0 {
		utils.LogInfo("No jobs scheduled")
		return ErrNoJobsScheduled
	}

	for _, job := range s.jobs {
		err := job.Start()
		if err != nil {
			for _, started := range s.jobs {
				started.Stop()
			}
			return err
		}
	}

	s.setRunning(true)
	// Preparation owns no watcher. Only a successfully started cancellable
	// scheduler needs one; Background would otherwise leak a permanent goroutine.
	if s.ctx.Done() != nil {
		s.watchOnce.Do(func() { go func() { <-s.ctx.Done(); _ = s.Stop() }() })
	}

	utils.LogInfo("Scheduler started")
	return nil
}

func (s *Scheduler) stopJobs() {
	// Caller owns jobsLock.
	for _, job := range s.jobs {
		utils.LogDebug("Scheduler stopping job: ", job.Name)
		job.Stop()
	}
}
func (s *Scheduler) Stop() error {
	s.jobsLock.Lock()
	defer s.jobsLock.Unlock()
	wasRunning := s.IsRunning()
	s.stopJobs()
	s.setRunning(false)
	if !wasRunning {
		return ErrNotRunning
	}
	utils.LogInfo("Scheduler stopped")

	return nil
}
