package services

import (
	"context"
	"node-herder/models/automations"
	"node-herder/models/bridge"
	"node-herder/models/devices"
	"node-herder/models/settings"
	"node-herder/utils"
	"sync"
	"time"
)

// DeviceLifetimeService owns one device's state. Seed and Update for a device
// must not run concurrently: the hub runs them on that device's lane, one
// message at a time in arrival order, so the automations they trigger read the
// state written by that message (spec 005, FR-01).
type DeviceLifetimeService struct {
	ctx               context.Context
	cancel            context.CancelFunc
	monitorWorkers    sync.WaitGroup
	device            *devices.Device
	debouncerService  *settings.DeviceDebouncer
	publisher         *ObservationPublisher
	clock             utils.Clock
	stopped           bool
	events            *devices.DeviceRequestEvents
	configCache       *settings.DeviceConfigCache
	automationQueries automations.AutomationQuerier
	monitorMu         sync.Mutex
	monitor           *availabilityMonitor
	// brokerAvailability is set for this lifetime once Zigbee2MQTT reports
	// per-device availability; the bridge then owns online/offline transitions.
	brokerAvailability bool
	spatial            *spatialEmitter
}

type availabilityMonitor struct {
	ticker *time.Ticker
	ctx    context.Context
	cancel context.CancelFunc
}

func NewDeviceLifetimeService(device *devices.Device, events *devices.DeviceRequestEvents, configCache *settings.DeviceConfigCache, automationQueries automations.AutomationQuerier, clock utils.Clock, contexts ...context.Context) *DeviceLifetimeService {

	ctx := context.Background()
	if len(contexts) > 0 {
		ctx = contexts[0]
	}
	ctx, cancel := context.WithCancel(ctx)
	publisher := NewObservationPublisher(ctx, device, clock, func(expose *devices.Entity) settings.ReportingPolicy {
		return configCache.GetReportingPolicy(device.Id, expose)
	}, func(p *devices.UpdatePackage) {
		if events.OnDeviceUpdated != nil {
			events.OnDeviceUpdated(device, p)
		}
	})
	service := &DeviceLifetimeService{
		ctx: ctx, cancel: cancel,
		publisher:         publisher,
		clock:             clock,
		configCache:       configCache,
		debouncerService:  settings.NewDeviceDebouncer(device.Id, configCache, clock),
		device:            device,
		events:            events,
		stopped:           false,
		automationQueries: automationQueries,
	}
	service.spatial = newSpatialEmitter(clock, device.Id, func(frame *devices.SpatialFrame) {
		if events.OnSpatialTargets != nil {
			events.OnSpatialTargets(frame)
		}
	})
	return service
}

func (d *DeviceLifetimeService) Seed(payload map[string]interface{}) {
	if d.ctx.Err() != nil {
		return
	}

	if d.configCache.IsDeviceDisabled(d.device.Id) {
		d.monitorMu.Lock()
		d.stopped = true
		d.stopAvailabilityMonitoringLocked()
		d.monitorMu.Unlock()
		return
	}

	// Seed the firmware summary from the first state report when present; the
	// device announcement carries it like any other device field (spec 156).
	// A report carrying only the firmware object is not device liveness: merge
	// it but do not mark the device online or refresh last-seen.
	if rawUpdate, ok := payload["update"]; ok {
		d.device.MergeFirmwareReport(rawUpdate, d.clock.Now())
		if !payloadHasExposeField(d.device, payload) {
			return
		}
	}

	d.startAvailabilityMonitoring(d.events.AvailabilityTimeout, func(p *devices.UpdatePackage) {
		d.events.OnDeviceAvailabilityChanged(p)
	})

	// update device with initial data
	var hasChanges bool
	for name, value := range payload {
		expose, ok := d.device.GetExpose(name)
		if !ok {
			continue
		}

		// skip if debounced, we need that to initialise the first debouncer timer
		// so that we can debounce the next updates
		if d.debouncerService.DebounceExpose(expose) {
			continue
		}

		// Use the locked lookup's entity directly: a concurrent bridge schema
		// reconciliation (spec 102) may have dropped this expose since.
		expose.Data.SetValue(value)
		d.publisher.Prime(expose, value)
		hasChanges = true
	}

	d.device.SetLastSeen(devices.LastSeenFrom(payload))

	d.device.SetAvailability(devices.OnlineAvailability)
	utils.LogInfof("device [%s] %s is online", d.device.Id, d.device.GetFriendlyName())

	// Seed fires automation directly, no cooldown is required
	if hasChanges && d.automationQueries.IsAutomationEnabled(d.device.Id) {
		utils.LogDebugf("device %s: triggering automation for seed event", d.device.Id)
		d.events.OnDeviceAutomationTriggered(d.device, payload)
	}
	d.attemptToStoreMetrics(payload)
	d.events.OnNewDevice(d.device)
	// Emit after the device is announced so consumers never receive a frame for a device
	// they do not know yet.
	d.publishSpatialTargets()
}

func (d *DeviceLifetimeService) OnConfigUpdated(cfg *settings.DeviceConfig) {
	if d.ctx.Err() != nil {
		return
	}
	if cfg.Disabled {
		d.publisher.Clear()
		d.spatial.Discard()
	} else {
		d.publisher.Reconfigure()
		// Forget the previous frame so the next report renders the new mapping. Emission is not
		// attempted here: this callback is not serialized with device updates, so reading several
		// entity values now could build a frame that mixes two reports.
		d.spatial.Discard()
	}
	d.monitorMu.Lock()
	defer d.monitorMu.Unlock()
	if d.ctx.Err() != nil || cfg.Disabled == d.stopped {
		return
	}

	if cfg.Disabled {
		d.stopped = true
		d.stopAvailabilityMonitoringLocked()
		return
	}

	d.stopped = false
	d.startAvailabilityMonitoringLocked(d.events.AvailabilityTimeout, func(p *devices.UpdatePackage) {
		d.events.OnDeviceAvailabilityChanged(p)
	})

}

// Update accepts one report on the owning device lane. An online device reporting
// only unchanged, non-publishable values refreshes last_seen in memory and returns
// without automation, metrics, observation or spatial work. Changed values, event
// values, writable echoes and availability restoration keep the normal path.
func (d *DeviceLifetimeService) Update(payload map[string]interface{}) {
	d.monitorMu.Lock()
	stopped := d.stopped
	d.monitorMu.Unlock()
	if stopped || d.ctx.Err() != nil {
		return
	}

	// The Zigbee2MQTT "update" object is a firmware side channel, not an expose
	// report. A payload carrying only that object must not refresh last-seen or
	// restore availability; combined payloads keep the normal device path.
	var firmware *devices.FirmwareSummary
	var firmwareChanged bool
	rawUpdate, hasUpdate := payload["update"]
	if hasUpdate {
		firmware, firmwareChanged = d.device.MergeFirmwareReport(rawUpdate, d.clock.Now())
	}
	if hasUpdate && !payloadHasExposeField(d.device, payload) {
		if firmwareChanged {
			live := devices.NewUpdatePackage(d.device.Id)
			live.LastSeen = ""
			live.Firmware = firmware
			d.publisher.Publish(live)
		}
		return
	}

	live, delta, sampled := d.collectUpdate(payload)
	if firmwareChanged {
		live.Firmware = firmware
	}
	lastSeen := devices.LastSeenFrom(payload)
	d.device.SetLastSeen(lastSeen)
	// A changed expose always enters live.Data; a writable echo can enter it
	// without a delta. Only availability restoration needs the normal path when
	// there is no live output. Firmware-only changes still publish.
	if !live.HasData() && live.Firmware == nil && d.device.IsAvailable() {
		return
	}
	d.restoreAvailability(live)
	live.LastSeen = lastSeen

	// Accepted state is visible to automation before any output callback.
	if len(delta) > 0 {
		d.attemptToTriggerAutomation(delta)
	}
	if len(sampled) > 0 {
		d.attemptToStoreMetrics(sampled)
	}
	// Notify observational consumers of accepted state before presentation
	// filtering so alert policies see transitions even when live updates are
	// debounced or below display thresholds (spec 134).
	if len(delta) > 0 && d.events.OnDeviceStateAccepted != nil {
		d.events.OnDeviceStateAccepted(d.device, delta)
	}
	d.publisher.Publish(live)
	d.publishSpatialTargets()
}

// ApplyDeviceAvailability applies one validated Zigbee2MQTT availability report on the
// owning device lane. Online refreshes last_seen with the service clock (UTC RFC3339),
// marks the device online and hands timeout ownership to the bridge for this session;
// offline marks it unavailable while preserving last_seen and expose values. It returns
// true when an availability snapshot was emitted for persistence/broadcast. Disabled,
// provider-owned, closed, unknown-state and duplicate-offline calls emit nothing. It
// never mutates exposes and never triggers automation, metrics or state broadcasts.
func (d *DeviceLifetimeService) ApplyDeviceAvailability(availability devices.AvailabilityType) bool {
	if d.ctx.Err() != nil || d.device.Provider != "" || d.configCache.IsDeviceDisabled(d.device.Id) {
		return false
	}
	if availability != devices.OnlineAvailability && availability != devices.OfflineAvailability {
		return false
	}

	if availability == devices.OnlineAvailability {
		now := d.clock.Now().UTC().Format(time.RFC3339)
		d.monitorMu.Lock()
		previous := d.device.GetAvailability()
		d.brokerAvailability = true
		d.stopAvailabilityMonitoringLocked()
		d.device.SetLastSeen(now)
		d.device.SetAvailability(devices.OnlineAvailability)
		d.monitorMu.Unlock()
		if previous != devices.OnlineAvailability {
			utils.LogInfof("device [%s] %s is online (bridge availability)", d.device.Id, d.device.GetFriendlyName())
		}
		update := devices.NewUpdatePackage(d.device.Id)
		update.LastSeen = now
		update.Availability = devices.OnlineAvailability
		if d.events.OnDeviceAvailabilityChanged != nil {
			d.events.OnDeviceAvailabilityChanged(update)
		}
		// Offline clears pending spatial output; re-offer the current frame when live again.
		d.publishSpatialTargets()
		return true
	}

	d.monitorMu.Lock()
	previous := d.device.GetAvailability()
	d.brokerAvailability = true
	d.stopAvailabilityMonitoringLocked()
	if previous == devices.OfflineAvailability {
		d.monitorMu.Unlock()
		return false
	}
	d.device.SetAvailability(devices.OfflineAvailability)
	d.monitorMu.Unlock()

	d.publisher.Clear()
	d.spatial.Discard()
	utils.LogInfof("device [%s] %s is offline (bridge availability)", d.device.Id, d.device.GetFriendlyName())
	update := devices.NewUpdatePackage(d.device.Id)
	update.LastSeen = d.device.GetLastSeen()
	update.Availability = devices.OfflineAvailability
	if d.events.OnDeviceAvailabilityChanged != nil {
		d.events.OnDeviceAvailabilityChanged(update)
	}
	return true
}

// publishSpatialTargets offers one complete, synchronized frame for the saved mapping.
// Emission is change-driven and rate-limited, so an idle device stays silent: consumers
// must treat silence as "nothing changed", never as an empty room. Coordinates are read
// from accepted state, which is already current for automation at this point.
func (d *DeviceLifetimeService) publishSpatialTargets() {
	if d.events.OnSpatialTargets == nil {
		return
	}
	mappings := d.configCache.SpatialMappings(d.device.Id)
	if len(mappings) == 0 || !d.device.IsAvailable() {
		d.spatial.Discard()
		return
	}
	d.spatial.Publish(BuildSpatialTargets(mappings, d.device.GetExpose))
}

// ProviderOffline marks this provider device unavailable and cancels pending
// presentation output. Call on the same lane as Seed and Update.
func (d *DeviceLifetimeService) ProviderOffline() {
	if d.ctx.Err() != nil || d.device.GetAvailability() == devices.OfflineAvailability {
		return
	}
	d.device.SetAvailability(devices.OfflineAvailability)
	d.publisher.Clear()
	d.spatial.Discard()
	if d.events.OnDeviceAvailabilityChanged != nil {
		update := devices.NewUpdatePackage(d.device.Id)
		update.Availability = devices.OfflineAvailability
		d.events.OnDeviceAvailabilityChanged(update)
	}
}

// collectUpdate splits one report into independent consumer outputs. Raw entity state
// and the automation delta are updated first. The observation filter may hide numeric
// jitter from UI clients; the metrics sampler retains its separate history policy.
// Neither output policy can suppress a real event or stale an automation read.
func (d *DeviceLifetimeService) collectUpdate(payload map[string]interface{}) (*devices.UpdatePackage, map[string]interface{}, map[string]interface{}) {
	live := devices.NewUpdatePackage(d.device.Id)
	delta := make(map[string]interface{})
	sampled := make(map[string]interface{})
	for name, value := range payload {
		expose, ok := d.device.GetExpose(name)
		if !ok {
			continue
		}
		changed := acceptExposeReport(expose, value)
		if changed {
			delta[name] = value
			if !d.debouncerService.DebounceExpose(expose) {
				sampled[name] = value
			}
		}
		if d.shouldPublishExpose(expose, value, changed) {
			live.Data[name] = value
		}
	}
	return live, delta, sampled
}

// payloadHasExposeField reports whether a report carries at least one key that
// belongs to the device's expose schema. Reports with only an "update" object
// are firmware side-channel updates, not device liveness or measurement evidence.
func payloadHasExposeField(device *devices.Device, payload map[string]interface{}) bool {
	for name := range payload {
		if _, ok := device.GetExpose(name); ok {
			return true
		}
	}
	return false
}

// shouldPublishExpose keeps pending command evidence separate from sensor noise.
// Actuators retain their existing same-value reports. Cached configuration fields
// need an outstanding command interest to justify another identical broadcast.
// Eligible candidates then pass through the publisher’s threshold and live interval.
func (d *DeviceLifetimeService) shouldPublishExpose(expose *devices.Entity, value any, changed bool) bool {
	expected := expose.Data.ConsumeExpectedReport(d.clock.Now())
	writableEcho := isWritableExpose(expose) && (expose.Category != bridge.ConfigCategory || expected)
	if !changed && !writableEcho {
		return false
	}
	return true
}

func acceptExposeReport(expose *devices.Entity, value interface{}) bool {
	if !expose.IsEventValue(value) && utils.ComparePayloadValues(expose.Data.Value(), value) {
		return false
	}
	expose.Data.SetValue(value)
	return true
}

func isWritableExpose(expose *devices.Entity) bool {
	return expose.AccessMode == bridge.WriteAccessMode || expose.AccessMode == bridge.ReadWriteAccessMode
}

// restoreAvailability treats an accepted state report as liveness evidence for
// restored (unknown) and locally expired (offline) devices. It marks the device
// online, carries the availability transition on the normal update package so the
// broadcast/persistence path records it, and resumes local timeout monitoring.
func (d *DeviceLifetimeService) restoreAvailability(live *devices.UpdatePackage) {
	if d.device.GetAvailability() == devices.OnlineAvailability {
		return
	}
	d.device.SetAvailability(devices.OnlineAvailability)
	live.Availability = devices.OnlineAvailability
	utils.LogInfof("device [%s] %s is online", d.device.Id, d.device.GetFriendlyName())
	d.resetAvailabilityTimer()
}

// attemptToTriggerAutomation fires the automation engine if automation is
// enabled for this device. Only triggers when relevant exposes have changed.
func (d *DeviceLifetimeService) attemptToTriggerAutomation(delta map[string]interface{}) {
	if !d.shouldEvaluateAutomation(delta) {
		utils.LogTracef("device %s: automation disabled or no configured input changed, skipping", d.device.Id)
		return
	}

	if d.events.OnDeviceAutomationTriggered != nil {
		utils.LogTracef("device %s: dispatching changed exposes to automation evaluation", d.device.Id)
		d.events.OnDeviceAutomationTriggered(d.device, delta)
	}
}

// Use the configured recipe's dependency index when available. Older/custom query
// adapters retain the enabled-only fallback so unknown dependencies are never dropped.
func (d *DeviceLifetimeService) shouldEvaluateAutomation(delta map[string]interface{}) bool {
	if selector, ok := d.automationQueries.(automations.DeviceUpdateSelector); ok {
		return selector.ShouldEvaluateDevice(d.device.Id, delta)
	}
	return d.automationQueries.IsAutomationEnabled(d.device.Id)
}

// attemptToStoreMetrics sends debounced measurement data to the metrics store.
// Only measurement-category exposes are included.
func (d *DeviceLifetimeService) attemptToStoreMetrics(payload map[string]interface{}) {

	if !d.configCache.IsMetricsEnabled(d.device.Id) {
		utils.LogTracef("device %s: metrics disabled, skipping storage", d.device.Id)
		return
	}

	// filter to measurement exposes only
	data := map[string]interface{}{}
	for name, value := range payload {
		if expose, ok := d.device.GetExpose(name); ok && d.configCache.GetReportingPolicy(d.device.Id, expose).RecordMetrics {
			data[name] = normalizeMeasurementValue(expose, value)
		}
	}

	if len(data) > 0 {
		d.events.OnDeviceMeasurementsUpdated(d.device, data)
	}
}

func normalizeMeasurementValue(expose *devices.Entity, value any) any {

	if expose == nil {
		return value
	}

	if expose.Type != bridge.BinaryDataType {
		return value
	}

	switch v := value.(type) {
	case bool:
		return v
	case string:
		if boolVal, ok := utils.ConvertToBool(v); ok {
			return boolVal
		}
	case []byte:
		if boolVal, ok := utils.ConvertToBool(string(v)); ok {
			return boolVal
		}
	}

	return value
}

func (s *DeviceLifetimeService) startAvailabilityMonitoring(timeoutDuration time.Duration, onChangeCallback func(p *devices.UpdatePackage)) {
	s.monitorMu.Lock()
	defer s.monitorMu.Unlock()
	if !s.stopped {
		s.startAvailabilityMonitoringLocked(timeoutDuration, onChangeCallback)
	}
}

func (s *DeviceLifetimeService) startAvailabilityMonitoringLocked(timeoutDuration time.Duration, onChangeCallback func(p *devices.UpdatePackage)) {
	// Provider session health and Zigbee2MQTT availability own transitions for
	// their devices; unchanged entities are not heartbeats for the local timeout.
	if s.device.Provider != "" || s.brokerAvailability || s.monitor != nil || s.ctx.Err() != nil {
		return
	}

	ctx, cancel := context.WithCancel(s.ctx)
	monitor := &availabilityMonitor{ticker: time.NewTicker(time.Second), ctx: ctx, cancel: cancel}
	s.monitor = monitor
	s.monitorWorkers.Add(1)

	go func() {
		defer s.monitorWorkers.Done()
		defer func() {
			monitor.ticker.Stop()
			monitor.cancel()
			s.monitorMu.Lock()
			if s.monitor == monitor {
				s.monitor = nil
			}
			s.monitorMu.Unlock()
		}()

		for {
			select {
			case <-monitor.ctx.Done():
				utils.LogDebugf("device %s availability ticker cancelled", s.device.Id)

				return

			case <-monitor.ticker.C:

				if !s.device.IsAvailable() {
					s.monitorMu.Lock()
					if s.monitor == monitor && !s.device.IsAvailable() {
						monitor.ticker.Stop()
					}
					s.monitorMu.Unlock()
					continue // retain the worker so an online update can reset it
				}

				lastSeen, err := s.device.LastSeenTime()
				if err != nil {
					lastSeen = time.Now()
					utils.LogErrorf("device %s failed to parse time %s. fallback to now()", s.device.Id, err.Error())
				}

				now := time.Now()
				diff := now.Sub(lastSeen)
				if diff >= timeoutDuration {
					s.monitorMu.Lock()
					if s.monitor != monitor || s.stopped || monitor.ctx.Err() != nil {
						s.monitorMu.Unlock()
						return
					}
					s.device.SetAvailable(false)
					s.publisher.Clear()
					monitor.ticker.Stop()
					s.monitorMu.Unlock()
					utils.LogInfof("device %s is offine", s.device.Id)

					// todo: move it in one place
					if onChangeCallback != nil {
						p := devices.NewUpdatePackage(s.device.Id)
						p.Availability = devices.OfflineAvailability
						onChangeCallback(p)
					}

				}

			}
		}
	}()
}
func (d *DeviceLifetimeService) resetAvailabilityTimer() {
	d.monitorMu.Lock()
	defer d.monitorMu.Unlock()
	if d.stopped || d.brokerAvailability {
		return
	}
	if d.monitor != nil {
		d.monitor.ticker.Reset(time.Second)
		return
	}
	d.startAvailabilityMonitoringLocked(d.events.AvailabilityTimeout, d.events.OnDeviceAvailabilityChanged)
}

func (s *DeviceLifetimeService) stopAvailabilityMonitoringLocked() {
	if s.monitor != nil {
		s.monitor.cancel()
		s.monitor.ticker.Stop()
		s.monitor = nil
	}
}

// Close permanently retires this generation. Call outside its output/availability
// callbacks, after the owning device lane has finished its current update. Cancelling
// before taking monitorMu prevents any later configuration from starting a worker.
func (s *DeviceLifetimeService) Close() {
	s.cancel()
	s.spatial.Close()
	s.monitorMu.Lock()
	s.stopped = true
	s.stopAvailabilityMonitoringLocked()
	s.monitorMu.Unlock()
	s.publisher.Close()
	s.monitorWorkers.Wait()
}

// Retire commits storage removal behind current output, then joins this lifetime.
// A failed removal leaves it operational. Call on the owning device lane, outside
// callbacks; delayed publication is synchronized by the publisher itself.
func (s *DeviceLifetimeService) Retire(removeFromStore func() error) error {
	if err := s.publisher.closeAfter(removeFromStore); err != nil {
		return err
	}
	s.Close()
	return nil
}
