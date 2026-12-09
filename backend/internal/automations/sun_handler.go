package automations

import (
	"context"
	"fmt"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"node-herder/utils"
	"sync"
	"sync/atomic"
	"time"
)

// SunTriggerHandler owns the timer chains for every published generation's
// sun triggers (spec 104, ADR-001). It implements the same
// Prepare/Activate/Rollback/Complete lifecycle as AutomationScheduler:
// Prepare builds a provisional registration without disturbing the active
// generation, Activate arms its timers, Complete retires the old
// generation's timers, Rollback stops the provisional one. Location and
// timezone are re-read on every (re-)arm, so an engine reload after a hub
// settings save rebases upcoming fires without a restart.
type SunTriggerHandler struct {
	clock    utils.Clock
	location func() *settings.HubLocationConfig
	lookup   func(id string) (*devices.Device, error)
	// ctx is the hub lifetime context: cancellation stops every armed
	// timer (spec 104 NFR-01, BE-03), mirroring AutomationScheduler whose
	// registrations carry child contexts of the same parent.
	ctx context.Context

	updateMu      sync.Mutex
	mutex         sync.RWMutex
	registrations map[string]*sunRegistration
	// stoppedCh closes when stopAllRegistrations first runs (hub-context
	// cancellation), giving tests/embedders a synchronization point
	// instead of polling IsRunning.
	stoppedCh chan struct{}
	stopOnce  sync.Once
}

// WithSunContext binds the hub lifetime context: when it is cancelled,
// every registration is stopped and no timer can fire again. Prepare and
// arm also refuse to run on a cancelled context.
func WithSunContext(ctx context.Context) func(*SunTriggerHandler) {
	return func(h *SunTriggerHandler) {
		h.ctx = ctx
		context.AfterFunc(ctx, h.stopAllRegistrations)
	}
}

// WithSunClock sets the timer clock (tests inject a fake clock).
func WithSunClock(clock utils.Clock) func(*SunTriggerHandler) {
	return func(h *SunTriggerHandler) {
		if clock != nil {
			h.clock = clock
		}
	}
}

// WithSunLocationProvider supplies the currently saved hub place; nil means
// "no place saved" and sun timers simply never arm.
func WithSunLocationProvider(provider func() *settings.HubLocationConfig) func(*SunTriggerHandler) {
	return func(h *SunTriggerHandler) { h.location = provider }
}

// WithSunDeviceLookup resolves the host device fresh at fire time so
// condition exposes are current. A nil lookup fires with no device exposes
// (conditions on device properties then simply do not permit execution).
func WithSunDeviceLookup(lookup func(id string) (*devices.Device, error)) func(*SunTriggerHandler) {
	return func(h *SunTriggerHandler) { h.lookup = lookup }
}

// NewSunTriggerHandler builds the handler with production defaults (real
// clock, no location provider) unless options override them.
func NewSunTriggerHandler(opts ...func(*SunTriggerHandler)) *SunTriggerHandler {
	h := &SunTriggerHandler{
		clock:         utils.NewRealClock(),
		ctx:           context.Background(),
		registrations: make(map[string]*sunRegistration),
		stoppedCh:     make(chan struct{}),
	}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Type identifies the handler in engine change errors.
func (h *SunTriggerHandler) Type() string { return "sunScheduler" }

// stopAllRegistrations halts every published registration's timers. It is
// the hub-context cancellation hook (see WithSunContext); stopping is
// idempotent and safe against concurrent Prepare/Activate cycles.
// Provisional (not-yet-activated) registrations are not in the map this
// snapshots; their arm/fire paths check the same context and stay inert.
func (h *SunTriggerHandler) stopAllRegistrations() {
	h.mutex.Lock()
	registrations := h.registrations
	h.registrations = make(map[string]*sunRegistration)
	h.mutex.Unlock()
	for _, registration := range registrations {
		registration.stop()
	}
	// Close only after stopping completes: observers waiting on stoppedCh
	// must see quiesced state, not merely an in-flight stop (spec 104 NFR-01).
	h.stopOnce.Do(func() { close(h.stoppedCh) })
}

// IsRunning reports whether a registration with at least one sun trigger is
// currently published for the automation (armed or awaiting its place).
func (h *SunTriggerHandler) IsRunning(automation Automation) bool {
	h.mutex.RLock()
	defer h.mutex.RUnlock()
	registration := h.registrations[automation.GetId()]
	return registration != nil && len(registration.chains) > 0
}

// Process is the one-shot convenience used by tests: prepare, activate,
// complete (mirrors AutomationScheduler.Process).
func (h *SunTriggerHandler) Process(automation Automation) error {
	change, err := h.Prepare(automation)
	if err != nil {
		return err
	}
	if err := change.Activate(); err != nil {
		change.Rollback()
		return err
	}
	change.Complete()
	return nil
}

// sunTriggerSpec is one validated sun trigger captured at Prepare time.
type sunTriggerSpec struct {
	index  int
	kind   SunEventKind
	offset time.Duration
}

// sunRegistration is one published (or provisional) generation's timers.
type sunRegistration struct {
	automation Automation
	chains     []*sunTimerChain
	stopped    atomic.Bool
}

// stop halts every chain; safe to call more than once and concurrently
// with a firing callback (the callback re-checks stopped before running).
func (r *sunRegistration) stop() {
	r.stopped.Store(true)
	for _, chain := range r.chains {
		chain.stop()
	}
}

// sunTimerChain is one trigger's self-re-arming timer: fire once, then arm
// the next occurrence from fresh location/timezone reads.
type sunTimerChain struct {
	handler *SunTriggerHandler
	reg     *sunRegistration
	spec    sunTriggerSpec

	mu    sync.Mutex
	timer utils.Timer
}

func (c *sunTimerChain) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
}

// arm schedules the next occurrence strictly after now. With no saved
// place it arms nothing (the next engine reload re-prepares). A trigger
// whose event cannot occur within the scan bound also arms nothing.
func (c *sunTimerChain) arm() {
	if c.reg.stopped.Load() || c.handler.ctx.Err() != nil {
		return
	}
	location := c.handler.currentLocation()
	if location == nil {
		return
	}
	now := c.handler.clock.Now()
	next, ok := nextSolarFire(location.Latitude, location.Longitude, c.spec.kind, c.spec.offset, now, ScheduleLocation())
	if !ok {
		utils.LogInfof("SunTriggerHandler: %s trigger %d has no occurrence within the scan bound at the saved place; not armed", c.spec.kind, c.spec.index)
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reg.stopped.Load() {
		return
	}
	if c.timer != nil {
		c.timer.Stop()
	}
	c.timer = c.handler.clock.AfterFunc(next.Sub(now), func() {
		c.fire()
		c.arm()
	})
}

// fire executes the prepared trigger once if the automation is enabled at
// fire time (AC-09), resolving the host device fresh for condition exposes.
func (c *sunTimerChain) fire() {
	if c.reg.stopped.Load() {
		return
	}
	automation := c.reg.automation
	if !automation.IsEnabled() {
		utils.LogDebugf("SunTriggerHandler: skipping disabled automation %s sun trigger %d", automation.GetId(), c.spec.index)
		return
	}
	runner, ok := automation.(interface {
		EvaluateScheduledTrigger(TriggerEvent, int) error
	})
	if !ok {
		utils.LogErrorf("SunTriggerHandler: automation %s cannot run scheduled triggers", automation.GetId())
		return
	}
	var device *devices.Device
	if c.handler.lookup != nil {
		resolved, err := c.handler.lookup(automation.GetId())
		if err != nil {
			utils.LogErrorf("SunTriggerHandler: sun trigger for %s skipped, device lookup failed: %v", automation.GetId(), err)
			return
		}
		device = resolved
	}
	// Re-check after the lookup: a rollback/shutdown landing mid-fire must
	// not start actions for a retired generation.
	if c.reg.stopped.Load() || c.handler.ctx.Err() != nil {
		return
	}
	if err := runner.EvaluateScheduledTrigger(NewSunScheduledEvent(device), c.spec.index); err != nil {
		utils.LogErrorf("automation %s sun trigger %d: %v", automation.GetId(), c.spec.index, err)
	}
}

// currentLocation reads the provider defensively (nil provider = unset).
func (h *SunTriggerHandler) currentLocation() *settings.HubLocationConfig {
	if h.location == nil {
		return nil
	}
	return h.location()
}

// sunChange is the provisional handler change returned by Prepare. Holding
// updateMu from Prepare until Complete/Rollback matches the scheduler
// handler's single-writer publish protocol.
type sunChange struct {
	owner     *SunTriggerHandler
	id        string
	old, next *sunRegistration
	activated bool
	finished  sync.Once
}

// Prepare validates the automation's sun triggers and builds the next
// registration without arming anything yet.
func (h *SunTriggerHandler) Prepare(automation Automation) (AutomationHandlerChange, error) {
	if err := h.ctx.Err(); err != nil {
		return nil, err
	}
	if !h.updateMu.TryLock() {
		return nil, ErrAutomationUpdateInProgress
	}
	change, err := h.prepareSun(automation)
	if err != nil {
		h.updateMu.Unlock()
	}
	return change, err
}

func (h *SunTriggerHandler) prepareSun(automation Automation) (*sunChange, error) {
	id := automation.GetId()
	h.mutex.RLock()
	old := h.registrations[id]
	h.mutex.RUnlock()
	change := &sunChange{owner: h, id: id, old: old}

	specs := make([]sunTriggerSpec, 0, len(automation.GetTriggers()))
	for index, trigger := range automation.GetTriggers() {
		sun, isSun := trigger.(*SunTrigger)
		if !isSun {
			continue
		}
		if err := ValidateSunTriggerFields(sun.Event, sun.OffsetMinutes); err != nil {
			return nil, fmt.Errorf("automation %s sun trigger %d: %w", id, index, err)
		}
		if sun.GetName() != sun.Event {
			return nil, fmt.Errorf("automation %s sun trigger %d: name %q must match event %q", id, index, sun.GetName(), sun.Event)
		}
		kind, _ := ParseSunEventKind(sun.Event)
		specs = append(specs, sunTriggerSpec{
			index:  index,
			kind:   kind,
			offset: time.Duration(sun.OffsetMinutes) * time.Minute,
		})
	}
	if len(specs) == 0 {
		return change, nil
	}
	next := &sunRegistration{automation: automation}
	for _, spec := range specs {
		next.chains = append(next.chains, &sunTimerChain{handler: h, reg: next, spec: spec})
	}
	change.next = next
	return change, nil
}

// Activate arms the next generation's timers and publishes the registration.
func (c *sunChange) Activate() error {
	if c.next != nil {
		for _, chain := range c.next.chains {
			chain.arm()
		}
	}
	c.owner.mutex.Lock()
	if err := c.owner.ctx.Err(); err != nil {
		// Shutdown landed while this generation was being armed: do not
		// publish it (it would outlive the registration sweep).
		c.owner.mutex.Unlock()
		if c.next != nil {
			c.next.stop()
		}
		return err
	}
	if c.next == nil {
		delete(c.owner.registrations, c.id)
	} else {
		c.owner.registrations[c.id] = c.next
	}
	c.owner.mutex.Unlock()
	c.activated = true
	return nil
}

// Rollback stops the provisional generation and restores the old mapping.
func (c *sunChange) Rollback() {
	c.finished.Do(func() {
		if c.activated {
			c.owner.mutex.Lock()
			if c.old == nil {
				delete(c.owner.registrations, c.id)
			} else {
				c.owner.registrations[c.id] = c.old
			}
			c.owner.mutex.Unlock()
		}
		if c.next != nil {
			c.next.stop()
		}
		c.owner.updateMu.Unlock()
	})
}

// Complete retires the old generation's timers after publication.
func (c *sunChange) Complete() {
	c.finished.Do(func() {
		if c.old != nil {
			c.old.stop()
		}
		c.owner.updateMu.Unlock()
	})
}
